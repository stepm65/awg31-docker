// Package usage считает трафик по дням: сколько прошло через каждый туннель и сколько у каждого
// устройства. Счётчики ведёт ядро (интерфейсы туннелей и цепочка iptables AWG31ACC), раз в минуту они
// складываются в память, а на диск попадают раз в час: данные лежат на флеш-памяти роутера.
//
// Файлы — по одному на месяц (/data/usage/2026-12.json), хранятся KeepMonths месяцев. После сбоя питания
// теряется не больше часа.
package usage

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"awg31/internal/store"
	"awg31/internal/tunnel"
)

const (
	KeepMonths = 13
	MaxDevices = 64 // правил iptables на устройство два; остальные попадают в «Остальные»
	chain      = "AWG31ACC"
	step       = time.Minute
	saveEvery  = time.Hour
	dayFmt     = time.DateOnly
)

// Pair — принято и отдано, байт (с точки зрения дома).
type Pair [2]uint64

func (p Pair) plus(q Pair) Pair { return Pair{p[0] + q[0], p[1] + q[1]} }

// Day — один день. Total — всё, что клиенты получили и отправили через контейнер.
type Day struct {
	Total   Pair            `json:"all"`
	Tunnels map[string]Pair `json:"tun,omitempty"`
	Devices map[string]Pair `json:"dev,omitempty"` // адрес устройства -> трафик
	// Rules — расход по правилам в обе стороны: правило -> адрес устройства -> байт.
	Rules map[string]map[string]uint64 `json:"rules,omitempty"`
}

type month struct {
	Days  map[string]*Day   `json:"days"`
	Names map[string]string `json:"names,omitempty"` // адрес -> имя: устройство могли удалить из справочника
	// Since — с какого дня считается каждое действующее правило (rules.go).
	Since map[string]string `json:"since,omitempty"`
}

// Meter — счётчик.
type Meter struct {
	Store   *store.Store
	Runner  tunnel.Runner
	Dir     string // каталог с файлами месяцев
	Lan     string // интерфейс домашней сети; пусто — не шлюз, считаются только туннели
	IPv6    bool
	Tunnels func() []string
	// Rules — сколько прошло по правилам с прошлого вызова и какие правила сейчас действуют.
	Rules  func(ctx context.Context) (add []RuleBytes, keys []string, ok bool)
	SysNet string
	Now    func() time.Time
	Logf   func(string, ...any)

	mu     sync.Mutex
	months map[string]*month
	dirty  map[string]bool
	prev   map[string]uint64 // счётчик -> прошлое значение
	rules  []netip.Prefix    // для каких устройств стоят правила
	ready  bool              // цепочка на месте
	failed bool              // ядро не дало считать по устройствам
	saved  time.Time
	byRule bool // соединения видны, расход по правилам считается
}

func (m *Meter) init() {
	if m.months == nil {
		m.months, m.dirty, m.prev = map[string]*month{}, map[string]bool{}, map[string]uint64{}
	}
	if m.SysNet == "" {
		m.SysNet = "/sys/class/net"
	}
	if m.Now == nil {
		m.Now = time.Now
	}
	if m.Logf == nil {
		m.Logf = func(string, ...any) {}
	}
}

// Run считает до отмены ctx и напоследок сохраняет.
func (m *Meter) Run(ctx context.Context) {
	t := time.NewTicker(step)
	defer t.Stop()
	m.Collect(ctx)
	for {
		select {
		case <-ctx.Done():
			m.Save()
			return
		case <-t.C:
			m.Collect(ctx)
		}
	}
}

func (m *Meter) fams() []string {
	if m.IPv6 {
		return []string{"iptables", "ip6tables"}
	}
	return []string{"iptables"}
}

// devices — чей трафик считать: сначала узкие сети, чтобы адрес внутри чужой сети считался у себя.
func (m *Meter) devices() (out []netip.Prefix, names map[string]string) {
	names = map[string]string{}
	for _, d := range m.Store.Snapshot().Devices {
		if p, ok := d.Prefix(); ok {
			names[p.String()] = d.Name
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b netip.Prefix) int { return cmp.Compare(b.Bits(), a.Bits()) })
	return out[:min(len(out), MaxDevices)], names
}

// setup ставит цепочку заново. Первые два правила считают всё, дальше по два на устройство.
func (m *Meter) setup(ctx context.Context, devs []netip.Prefix) error {
	for _, bin := range m.fams() {
		run := func(a ...string) error {
			_, err := m.Runner.Run(ctx, bin, append([]string{"-w", "-t", "mangle"}, a...)...)
			return err
		}
		_ = run("-N", chain)
		if err := run("-F", chain); err != nil {
			return err
		}
		dir := func(d string) []string { return []string{"-m", "conntrack", "--ctdir", d} }
		list := [][]string{append([]string{"-i", m.Lan}, dir("ORIGINAL")...), append([]string{"-o", m.Lan}, dir("REPLY")...)}
		for _, p := range devs {
			if p.Addr().Is4() == (bin == "iptables") {
				list = append(list, append(append([]string{"-i", m.Lan, "-s", p.String()}, dir("ORIGINAL")...), "-j", "RETURN"),
					append(append([]string{"-o", m.Lan, "-d", p.String()}, dir("REPLY")...), "-j", "RETURN"))
			}
		}
		for _, r := range list {
			if err := run(append([]string{"-A", chain}, r...)...); err != nil {
				return err
			}
		}
		if run("-C", "FORWARD", "-j", chain) != nil {
			if err := run("-I", "FORWARD", "1", "-j", chain); err != nil {
				return err
			}
		}
	}
	return nil
}

// read читает счётчики цепочки: ключ -> байты. Порядок правил известен, их текст разбирать не нужно.
func (m *Meter) read(ctx context.Context, devs []netip.Prefix) (map[string]uint64, error) {
	out := map[string]uint64{}
	for _, bin := range m.fams() {
		raw, err := m.Runner.Run(ctx, bin, "-w", "-t", "mangle", "-nvxL", chain)
		if err != nil {
			return nil, err
		}
		keys := []string{"all|1", "all|0"}
		for _, p := range devs {
			if p.Addr().Is4() == (bin == "iptables") {
				keys = append(keys, "d:"+p.String()+"|1", "d:"+p.String()+"|0")
			}
		}
		n := 0
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) < 3 {
				continue
			}
			bytes, err := strconv.ParseUint(f[1], 10, 64)
			if err != nil {
				continue // заголовок
			}
			if n < len(keys) {
				out[bin+" "+keys[n]] = bytes
			}
			n++
		}
		if n != len(keys) {
			return nil, fmt.Errorf("в цепочке %s правил %d, а должно быть %d", chain, n, len(keys))
		}
	}
	return out, nil
}

func (m *Meter) iface(name string) (rx, tx uint64, ok bool) {
	get := func(f string) (uint64, bool) {
		b, err := os.ReadFile(filepath.Join(m.SysNet, name, "statistics", f))
		if err != nil {
			return 0, false
		}
		v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		return v, err == nil
	}
	rx, a := get("rx_bytes")
	tx, b := get("tx_bytes")
	return rx, tx, a && b
}

// Collect снимает счётчики и прибавляет разницу к сегодняшнему дню.
func (m *Meter) Collect(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	cur := map[string]uint64{}
	if m.Tunnels != nil {
		for _, n := range m.Tunnels() {
			if rx, tx, ok := m.iface(n); ok {
				cur["t:"+n+"|0"], cur["t:"+n+"|1"] = rx, tx
			}
		}
	}
	devs, names := m.devices()
	if m.Lan != "" {
		if m.ready { // до перестановки правил забираем то, что они насчитали
			got, err := m.read(ctx, m.rules)
			if err != nil {
				m.ready = false
			}
			maps.Copy(cur, got)
		}
		m.add(cur, names)
		cur = map[string]uint64{}
		if !m.ready || !slices.Equal(devs, m.rules) {
			if err := m.setup(ctx, devs); err != nil {
				if !m.failed {
					m.Logf("traffic by device is not counted: %v", err)
				}
				m.failed, m.ready = true, false
			} else {
				m.failed, m.ready, m.rules = false, true, devs
			}
			for k := range m.prev { // счётчики цепочки начались с нуля
				if !strings.HasPrefix(k, "t:") {
					delete(m.prev, k)
				}
			}
		}
	} else {
		m.add(cur, names)
	}
	if m.Rules != nil && m.Lan != "" {
		list, keys, ok := m.Rules(ctx)
		if m.byRule = ok; ok {
			m.collectRules(list, keys)
			for _, x := range list {
				if n := names[x.Device]; n != "" {
					m.load(m.Now().Format("2006-01")).Names[x.Device] = n
				}
			}
		}
	}
	if m.saved.IsZero() {
		m.saved = m.Now()
	} else if m.Now().Sub(m.saved) >= saveEvery {
		m.save()
	}
}

// add прибавляет разницу со прошлым замером (под mu).
func (m *Meter) add(cur map[string]uint64, names map[string]string) {
	now := m.Now()
	if now.Year() < 2026 { // часы роутера ещё не пошли: запоминаем счётчики, а день неизвестен
		maps.Copy(m.prev, cur)
		return
	}
	var day *Day
	for k, v := range cur {
		old, seen := m.prev[k]
		m.prev[k] = v
		// интерфейс туннеля появился до нас: что было раньше, не наше. Правила же ставим мы сами, с нуля.
		if !seen && strings.HasPrefix(k, "t:") {
			continue
		}
		if v < old {
			old = 0 // туннель перезапустили
		}
		if v == old {
			continue
		}
		if day == nil {
			day = m.today(now)
			m.dirty[now.Format("2006-01")] = true
		}
		_, key, ok := strings.Cut(k, " ")
		if !ok {
			key = k
		}
		name, dir, _ := strings.Cut(key, "|")
		var p Pair
		p[int(dir[0]-'0')] = v - old
		switch {
		case name == "all":
			day.Total = day.Total.plus(p)
		case strings.HasPrefix(name, "t:"):
			day.Tunnels[name[2:]] = day.Tunnels[name[2:]].plus(p)
		default:
			a := name[2:]
			day.Devices[a] = day.Devices[a].plus(p)
			if n := names[a]; n != "" {
				m.load(now.Format("2006-01")).Names[a] = n
			}
		}
	}
	for k := range m.prev { // туннель опущен: при следующем подъёме счётчик начнётся с нуля
		if _, ok := cur[k]; !ok && strings.HasPrefix(k, "t:") {
			m.prev[k] = 0
		}
	}
}

func (m *Meter) today(now time.Time) *Day {
	mo := m.load(now.Format("2006-01"))
	k := now.Format(dayFmt)
	d := mo.Days[k]
	if d == nil {
		d = &Day{}
		mo.Days[k] = d
	}
	if d.Tunnels == nil {
		d.Tunnels = map[string]Pair{}
	}
	if d.Devices == nil {
		d.Devices = map[string]Pair{}
	}
	return d
}

func (m *Meter) path(k string) string { return filepath.Join(m.Dir, k+".json") }

func (m *Meter) load(k string) *month {
	if x := m.months[k]; x != nil {
		return x
	}
	x := &month{}
	if raw, err := os.ReadFile(m.path(k)); err == nil {
		if err := json.Unmarshal(raw, x); err != nil {
			m.Logf("traffic history %s is damaged and starts again: %v", k, err)
			x = &month{}
		}
	}
	if x.Days == nil {
		x.Days = map[string]*Day{}
	}
	if x.Names == nil {
		x.Names = map[string]string{}
	}
	m.months[k] = x
	return x
}

// Save записывает накопленное.
func (m *Meter) Save() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	m.save()
}

func (m *Meter) save() {
	m.saved = m.Now()
	if len(m.dirty) == 0 {
		return
	}
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		m.Logf("traffic history not saved: %v", err)
		return
	}
	cur := m.Now().Format("2006-01")
	for k := range m.dirty {
		raw, err := json.Marshal(m.months[k])
		if err == nil {
			tmp := m.path(k) + ".tmp"
			if err = os.WriteFile(tmp, raw, 0o600); err == nil {
				err = os.Rename(tmp, m.path(k))
			}
		}
		if err != nil {
			m.Logf("traffic history not saved: %v", err)
			continue
		}
		delete(m.dirty, k)
	}
	for k := range m.months { // в памяти нужен только текущий месяц
		if k != cur && !m.dirty[k] {
			delete(m.months, k)
		}
	}
	old := m.Now().AddDate(0, -KeepMonths, 0).Format("2006-01")
	entries, _ := os.ReadDir(m.Dir)
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".json"); ok && len(n) == 7 && n < old {
			_ = os.Remove(filepath.Join(m.Dir, e.Name()))
		}
	}
}

// ---------- отчёт ----------

// Bar — день на графике.
type Bar struct {
	Day  string `json:"d"`
	Down uint64 `json:"down"`
	Up   uint64 `json:"up"`
}

// Row — строка таблицы.
type Row struct {
	Name string `json:"name"`
	Addr string `json:"addr,omitempty"`
	Kind string `json:"kind,omitempty"`
	Down uint64 `json:"down"`
	Up   uint64 `json:"up"`
}

// Report — расход за период.
type Report struct {
	Days      []Bar `json:"days"`
	Tunnels   []Row `json:"tunnels"`
	Devices   []Row `json:"devices"`
	Rest      Row   `json:"rest"`       // клиенты, которых нет в справочнике
	ByDevice  bool  `json:"by_device"`  // ядро считает по устройствам
	KeepMonth int   `json:"keep_month"` // сколько месяцев хранится
}

// Report собирает расход с дня from по сегодня.
func (m *Meter) Report(from time.Time) Report {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	out := Report{Days: []Bar{}, Tunnels: []Row{}, Devices: []Row{}, ByDevice: m.ready, KeepMonth: KeepMonths}
	tun, dev, names := map[string]Pair{}, map[string]Pair{}, map[string]string{}
	var total Pair
	now := m.Now()
	y, mo, d := from.Date()
	for day := time.Date(y, mo, d, 12, 0, 0, 0, now.Location()); day.Format(dayFmt) <= now.Format(dayFmt); day = day.AddDate(0, 0, 1) {
		x := m.load(day.Format("2006-01"))
		b := Bar{Day: day.Format(dayFmt)}
		if v := x.Days[b.Day]; v != nil {
			t := v.Total
			var sum Pair
			for n, p := range v.Tunnels {
				tun[n] = tun[n].plus(p)
				sum = sum.plus(p)
			}
			if t == (Pair{}) { // по устройствам в этот день не считалось: на графике туннели
				t = sum
			} else {
				total = total.plus(t)
			}
			b.Down, b.Up = t[0], t[1]
			for a, p := range v.Devices {
				dev[a] = dev[a].plus(p)
			}
		}
		maps.Copy(names, x.Names)
		out.Days = append(out.Days, b)
	}
	kinds := map[string]store.Device{}
	for _, x := range m.Store.Snapshot().Devices {
		if p, ok := x.Prefix(); ok {
			kinds[p.String()] = x
		}
	}
	var known Pair
	for a, p := range dev {
		r := Row{Name: cmp.Or(kinds[a].Name, names[a], a), Addr: strings.TrimSuffix(strings.TrimSuffix(a, "/32"), "/128"), Kind: kinds[a].Kind, Down: p[0], Up: p[1]}
		out.Devices = append(out.Devices, r)
		known = known.plus(p)
	}
	for n, p := range tun {
		out.Tunnels = append(out.Tunnels, Row{Name: n, Down: p[0], Up: p[1]})
	}
	m.forget(now)
	for i := range known {
		if total[i] < known[i] {
			total[i] = known[i]
		}
	}
	out.Rest = Row{Down: total[0] - known[0], Up: total[1] - known[1]}
	for _, l := range [][]Row{out.Devices, out.Tunnels} {
		slices.SortFunc(l, func(a, b Row) int {
			return cmp.Or(cmp.Compare(b.Down+b.Up, a.Down+a.Up), cmp.Compare(a.Name, b.Name))
		})
	}
	return out
}
