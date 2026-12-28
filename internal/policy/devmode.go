package policy

import (
	"fmt"
	"net/netip"
	"strings"
	"time"

	"awg31/internal/store"
)

// Режимы устройств («весь трафик ноутбука через VPN») и пауза VPN. Обе настройки сильнее правил и
// работают, даже если маршрутизация по правилам выключена.
//
// Устройства с одинаковым назначением делят таблицу DevTableBase+i, в которой только маршрут по
// умолчанию. Приоритет ip rule зависит от размера сети: правило для одного адреса раньше правила для
// сети, куда он входит, и оба раньше областей (200) и общих правил (250).
//
// На паузе в таблице 210 остаётся один маршрут — обратно на роутер, а таблицы областей и устройств
// пусты. Туннели при этом подняты, и возврат мгновенный.
const (
	DevTableBase = 340
	MaxDevTables = 40
	DevPrioBase  = 160 // 160–191
)

// maxPause — самая длинная пауза на время. Если до конца осталось больше, часы роутера сбились
// (после включения без интернета там 1970 год), и паузы нет: иначе она длилась бы годами.
const maxPause = 2 * time.Hour

type devMode struct {
	src    netip.Prefix
	action Action
	target string
}

func devModes(devs []store.Device, now time.Time) (out []devMode) {
	for _, d := range devs {
		d.Mode = d.ModeAt(now)
		p, ok := d.Prefix()
		if !ok || d.Mode == "" {
			continue
		}
		m := devMode{src: p, action: Proxy}
		if d.Mode == store.DeviceDirect {
			m.action = Direct
		} else {
			m.target = d.ModeTunnel()
		}
		out = append(out, m)
	}
	return out
}

func devPrio(p netip.Prefix) int {
	if p.Addr().Is4() {
		return DevPrioBase + 32 - p.Bits()
	}
	return DevPrioBase + (128-p.Bits())/4
}

// deviceMode — режим устройства с адресом src: у самой узкой сети (под e.mu).
func (e *Engine) deviceMode(src netip.Addr) (devMode, bool) {
	best, ok := devMode{}, false
	for _, m := range e.devs {
		if m.src.Contains(src) && (!ok || m.src.Bits() > best.src.Bits()) {
			best, ok = m, true
		}
	}
	return best, ok
}

// pausedAt — VPN на паузе (под e.mu).
func (e *Engine) pausedAt(now time.Time) bool {
	return now.Before(e.slotPause) || e.manualPause(now)
}

// manualPause — на паузу поставил человек (под e.mu).
func (e *Engine) manualPause(now time.Time) bool {
	return e.pause != nil && (e.pause.Until.IsZero() || (now.Before(e.pause.Until) && e.pause.Until.Sub(now) <= maxPause))
}

// Paused сообщает, на паузе ли VPN и до какого времени (нулевое — пока не включат).
func (e *Engine) Paused() (bool, time.Time) {
	e.init()
	e.mu.RLock()
	defer e.mu.RUnlock()
	switch now := e.Now(); {
	case e.manualPause(now):
		return true, e.pause.Until
	case now.Before(e.slotPause):
		return true, e.slotPause
	}
	return false, time.Time{}
}

// slotKey — что сейчас зависит от времени: строка расписания и временные режимы устройств.
func slotKey(st store.State, now time.Time) string {
	k := ""
	if x, end, ok := st.SlotAt(now); ok {
		k = x.What + " " + end.String()
	}
	for _, d := range st.Devices {
		if !d.Until.IsZero() {
			k += "|" + d.ID + d.ModeAt(now)
		}
	}
	return k
}

// Tick перечитывает настройки, если наступило время расписания или кончился временный режим устройства.
// Возвращает true, когда что-то поменялось.
func (e *Engine) Tick() bool {
	e.init()
	now := e.Now()
	st := e.Store.Snapshot()
	e.mu.RLock()
	key, old := slotKey(st, now), e.slot
	e.mu.RUnlock()
	if st.Settle(now) { // истёкшие сроки убираем и из справочника
		_ = e.Store.Update(func(s *store.State) error { s.Settle(now); return nil })
	}
	if key == old {
		return false
	}
	was, _, _ := strings.Cut(old, "|")
	is, _, _ := strings.Cut(key, "|")
	x, end, ok := st.SlotAt(now)
	switch {
	case was == is:
		e.logf("devices: a temporary mode is over")
	case ok:
		e.logf("schedule: %s until %s", x.What, end.Format("15:04"))
	default:
		e.logf("schedule: nothing is active, the chosen settings are in force")
	}
	if err := e.Reload(); err != nil {
		e.logf("policy: geo databases: %v", err)
	}
	if e.OnTime != nil {
		e.OnTime()
	}
	return true
}

// setTimed запоминает то, что зависит от времени (под e.mu).
func (e *Engine) setTimed(st store.State, now time.Time) {
	e.devs, e.pause, e.slot, e.slotPause = devModes(st.Devices, now), st.Pause, slotKey(st, now), time.Time{}
	if x, end, ok := st.SlotAt(now); ok && x.What == store.SlotPause {
		e.slotPause = end
	}
}

// Refresh перечитывает паузу и режимы устройств, не трогая правила и базы.
func (e *Engine) Refresh() {
	e.init()
	snap := e.Store.Snapshot()
	e.mu.Lock()
	e.setTimed(snap, e.Now())
	e.mu.Unlock()
	e.MarkDirty()
}

// pauseEnd — через сколько кончится пауза; 0 — её нет или она без срока.
func (e *Engine) pauseEnd() time.Duration {
	on, until := e.Paused()
	if !on || until.IsZero() {
		return 0
	}
	return max(until.Sub(e.Now()), 0) + time.Second
}

// planDevices строит таблицы и ip rule для режимов устройств.
func (e *Engine) planDevices(lan LAN, killSwitch, ipv6 bool) (plans []scopePlan, notes []string) {
	e.mu.RLock()
	devs := e.devs
	e.mu.RUnlock()
	primary := ""
	if p, ok := e.Tunnels.(Primarier); ok {
		primary = p.Primary()
	}
	at := map[string]int{}
	for _, m := range devs {
		fam := famOf(m.src)
		if fam == 6 && !ipv6 {
			continue
		}
		key := string(m.action) + "@" + m.target
		i, ok := at[key]
		if !ok {
			if len(plans) >= MaxDevTables {
				notes = append(notes, fmt.Sprintf("устройство %s: больше %d разных режимов, режим не применяется", m.src, MaxDevTables))
				continue
			}
			i = len(plans)
			at[key] = i
			plans = append(plans, scopePlan{table: DevTableBase + i, routes: e.devRoutes(m, primary, lan, killSwitch, ipv6), rules: map[int][]string{}})
		}
		pl := &plans[i]
		pl.rules[fam] = append(pl.rules[fam], fmt.Sprintf("priority %d from %s iif %s lookup %d", devPrio(m.src), m.src, lan.Iface, pl.table))
	}
	return plans, notes
}

func (e *Engine) devRoutes(m devMode, primary string, lan LAN, killSwitch, ipv6 bool) map[string]string {
	routes := map[string]string{}
	for _, c := range lan.Connected {
		if c.Addr().Is4() || ipv6 {
			routes[fmt.Sprintf("%d %s", famOf(c), c.Masked())] = "throw " + c.Masked().String()
		}
	}
	for _, fam := range []int{4, 6} {
		if fam == 6 && !ipv6 {
			continue
		}
		key := fmt.Sprintf("%d default", fam)
		if m.action == Direct {
			gw := lan.GW4
			if fam == 6 {
				gw = lan.GW6
			}
			if gw != "" {
				routes[key] = fmt.Sprintf("default via %s dev %s", gw, lan.Iface)
			}
			continue
		}
		t := m.target
		if t == "" {
			t = primary
		}
		nh, isGroup := "", false
		if nx, ok := e.Tunnels.(Nexthoper); ok && t != "" {
			nh, isGroup = nx.Nexthop(t, fam == 6)
		}
		switch {
		case isGroup:
			routes[key] = "default " + nh
		case t != "" && e.Tunnels.Table(t) != 0:
			routes[key] = "default dev " + t
		case killSwitch:
			routes[key] = "blackhole default"
		default:
			routes[key] = "throw default"
		}
	}
	return routes
}

// DeviceAddrs — адреса устройств, весь трафик которых должен дойти до контейнера: роутер по умолчанию
// отдаёт ему только адреса из списка.
func (e *Engine) DeviceAddrs() (out []netip.Prefix) {
	e.init()
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, m := range e.devs {
		if m.action == Proxy {
			out = append(out, m.src)
		}
	}
	return out
}

// By — особые причины решения (Verdict.By, TestResult.By).
const (
	ByDevice = "device"
	ByPause  = "pause"
)

func (m devMode) verdict() Verdict {
	return Verdict{Action: m.action, Target: m.target, By: ByDevice}
}

// override — решение, которое сильнее правил: пауза или режим устройства.
func (e *Engine) override(src netip.Addr) (Verdict, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.overrideLocked(src)
}

func (e *Engine) overrideLocked(src netip.Addr) (Verdict, bool) {
	if e.pausedAt(e.Now()) {
		return Verdict{Action: Direct, By: ByPause}, true
	}
	if m, ok := e.deviceMode(src.Unmap()); ok {
		return m.verdict(), true
	}
	return Verdict{}, false
}

// DeviceTunnels — имена туннелей из режимов (для подсказок при удалении).
func DeviceTunnels(devs []store.Device) map[string][]string {
	out := map[string][]string{}
	for _, d := range devs {
		if t := d.ModeTunnel(); t != "" {
			out[t] = append(out[t], strings.TrimSpace(d.Name))
		}
	}
	return out
}
