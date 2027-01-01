package ros

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"awg31/internal/policy"
	"awg31/internal/store"
	"awg31/internal/tunnel"
)

// Validate проверяет настройки интеграции (пароль может быть пустым: тогда
// сохраняется прежний).
func Validate(r store.Router) []string {
	var errs []string
	switch r.Mode {
	case store.RouterOff, store.RouterAddressList, store.RouterBGP:
	default:
		errs = append(errs, "режим: off, address_list или bgp")
	}
	if r.Mode == store.RouterOff || len(errs) > 0 {
		return errs
	}
	if !bgpOnly(r) { // анонсы идут сами, REST для них не нужен
		if _, err := ValidateURL(r.URL); err != nil {
			errs = append(errs, err.Error())
		}
		if !reName.MatchString(r.User) {
			errs = append(errs, "пользователь RouterOS: латиница, цифры, _ . -")
		}
	}
	if !reName.MatchString(r.AddressList) {
		errs = append(errs, "имя address-list: латиница, цифры, _ . -")
	}
	if r.ForwardTo != "" {
		if a, err := netip.ParseAddr(r.ForwardTo); err != nil || !a.Is4() {
			errs = append(errs, "IP контейнера: IPv4-адрес")
		}
	}
	if r.StaticLimit < 0 || r.StaticLimit > 50000 {
		errs = append(errs, "предел сетей: 0–50000")
	}
	if r.DynamicMin < 5 || r.DynamicMin > 1440 {
		errs = append(errs, "срок выученных адресов: 5–1440 минут")
	}
	if r.DomainLimit < 0 || r.DomainLimit > 5000 {
		errs = append(errs, "предел доменов: 0–5000")
	}
	if r.Mode == store.RouterBGP {
		if r.BGPLocalAS == 0 || r.BGPRemoteAS == 0 {
			errs = append(errs, "BGP: укажите оба номера AS")
		}
		if r.BGPPeer != "" {
			if a, err := netip.ParseAddr(r.BGPPeer); err != nil || !a.Is4() {
				errs = append(errs, "BGP: адрес роутера — IPv4")
			}
		}
	}
	return errs
}

const readyWait = 75 * time.Second

var reName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// bgpOnly — режим BGP без входа в роутер: пароль не задан.
func bgpOnly(r store.Router) bool { return r.Mode == store.RouterBGP && r.Pass == "" }

// Status — состояние интеграции для UI.
type Status struct {
	Mode       string    `json:"mode"`
	Router     string    `json:"router,omitempty"` // имя и версия
	LastSync   time.Time `json:"last_sync,omitempty"`
	LastError  string    `json:"last_error,omitempty"`
	Static     int       `json:"static"`
	Dynamic    int       `json:"dynamic"`
	Domains    int       `json:"domains"`
	Dropped    int       `json:"dropped,omitempty"`
	Limit      int       `json:"limit,omitempty"` // предел сетей, при котором посчитан Dropped
	Fill       *Fill     `json:"fill,omitempty"`  // идёт загрузка большого списка
	Added      int       `json:"added"`
	Removed    int       `json:"removed"`
	ForwardTo  string    `json:"forward_to,omitempty"`
	BGP        BGPStatus `json:"bgp"`
	ContainerV string    `json:"container_ip,omitempty"`
	Guard      int       `json:"guard,omitempty"` // режим BGP: адресов в копии списка
	Marks      *Marks    `json:"marks,omitempty"` // nil — в роутер ещё не заходили
}

// Fill — ход загрузки списка на роутер.
type Fill struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

const (
	sliceTime = 40 * time.Second // порция загрузки; ответ консоли ограничен 90 секундами
	fillMin   = 200              // меньше стольких новых записей ход загрузки не показываем
	fillStep  = 50               // как часто обновлять ход загрузки, записей
)

// Manager — синхронизация с роутером.
type Manager struct {
	Store   *store.Store
	Policy  *policy.Engine
	Tunnels interface{ Options() tunnel.Options }
	Runner  tunnel.Runner
	Logf    func(format string, args ...any)
	Name    string        // имя контейнера на роутере
	Install store.Install // имена правил, таблицы и списка из установки
	// Alive — есть хотя бы один живой туннель; nil — считать, что есть.
	Alive func(ctx context.Context) bool
	// NewClient — подменяется в тестах.
	NewClient func(Conn) (*Client, error)

	// Ready закрывается, когда список адресов заполнен после старта. До этого (но не дольше
	// readyWait) роутер не трогаем: неполный список убрал бы из address-list рабочие адреса.
	Ready <-chan struct{}

	bgp      Speaker
	annMu    sync.Mutex
	ann      []netip.Prefix // что анонсировать, пока VPN работает
	open     bool           // без VPN кого-то пускаем напрямую, и роутер к этому готов
	dead     int            // столько проверок подряд живых туннелей нет
	slice    time.Duration  // срок порции (в тестах короче)
	mu       sync.Mutex
	syncMu   sync.Mutex
	status   Status
	prevMode string
	prevList string
	prevConn Conn
	wake     chan struct{}
	once     sync.Once
	hostMu   sync.Mutex
	host     Host
	hostBusy bool
	hostConn Conn
}

func (m *Manager) init() {
	m.once.Do(func() {
		m.wake = make(chan struct{}, 1)
		m.bgp.Logf = m.Logf
		if m.slice == 0 {
			m.slice = sliceTime
		}
		if m.NewClient == nil {
			m.NewClient = NewClient
		}
	})
}

func (m *Manager) logf(f string, a ...any) {
	if m.Logf != nil {
		m.Logf(f, a...)
	}
}

// Wake просит синхронизировать при ближайшей возможности.
func (m *Manager) Wake() {
	m.init()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Status возвращает состояние.
func (m *Manager) Status() Status {
	m.init()
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.status
	st.BGP = m.bgp.Status()
	return st
}

func connOf(r store.Router) Conn {
	return Conn{URL: r.URL, User: r.User, Pass: r.Pass, PinSHA256: r.PinSHA256, Insecure: r.Insecure}
}

// Test проверяет подключение к роутеру.
func (m *Manager) Test(ctx context.Context, r store.Router) (string, error) {
	m.init()
	c, err := m.NewClient(connOf(r))
	if err != nil {
		return "", err
	}
	name, ver, err := c.Identity(ctx)
	if err != nil {
		return "", err
	}
	// права на запись проверятся при первой синхронизации; чтение списка — сейчас
	if _, err := c.Print(ctx, ListPath(false), map[string]string{"list": r.AddressList}); err != nil {
		return "", err
	}
	return strings.TrimSpace(name + " · RouterOS " + ver), nil
}

// containerIP — IPv4 контейнера на LAN-интерфейсе.
func (m *Manager) containerIP(ctx context.Context, r store.Router) (netip.Addr, error) {
	if r.ForwardTo != "" {
		return netip.ParseAddr(r.ForwardTo)
	}
	lan := m.Tunnels.Options().LanIface
	if lan == "" || m.Runner == nil {
		return netip.Addr{}, errors.New("LAN-интерфейс не найден: укажите IP контейнера")
	}
	out, err := m.Runner.Run(ctx, "ip", "-o", "-4", "addr", "show", "dev", lan)
	if err != nil {
		return netip.Addr{}, err
	}
	f := strings.Fields(string(out))
	for i := 0; i+1 < len(f); i++ {
		if f[i] == "inet" {
			if p, err := netip.ParsePrefix(f[i+1]); err == nil {
				return p.Addr(), nil
			}
		}
	}
	return netip.Addr{}, fmt.Errorf("нет IPv4 на %s: укажите IP контейнера", lan)
}

// RouterIP — адрес роутера: шлюз сети контейнера.
func (m *Manager) RouterIP(ctx context.Context) netip.Addr { return m.gatewayIP(ctx) }

func (m *Manager) gatewayIP(ctx context.Context) netip.Addr {
	lan := m.Tunnels.Options().LanIface
	if lan == "" || m.Runner == nil {
		return netip.Addr{}
	}
	out, err := m.Runner.Run(ctx, "ip", "-o", "-4", "route", "show", "default", "dev", lan)
	if err != nil {
		return netip.Addr{}
	}
	f := strings.Fields(string(out))
	for i := 0; i+1 < len(f); i++ {
		if f[i] == "via" {
			a, _ := netip.ParseAddr(f[i+1])
			return a
		}
	}
	return netip.Addr{}
}

// SyncNow — синхронизация по кнопке. Если список уже загружается, второй проход не нужен.
func (m *Manager) SyncNow(ctx context.Context) error {
	if m.Status().Fill != nil {
		return nil
	}
	more, err := m.Sync(ctx)
	if more {
		m.Wake()
	}
	return err
}

// Sync выполняет один проход синхронизации с роутером. more — список загружен не весь,
// остальное добавит следующий проход.
func (m *Manager) Sync(ctx context.Context) (more bool, err error) {
	m.init()
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	r := m.Store.Snapshot().RouterSettings()
	st := Status{Mode: r.Mode}
	more, err = m.sync(ctx, r, &st)
	st.LastSync = time.Now()
	if err != nil {
		st.LastError = tunnel.Redact(err.Error())
		m.logf("RouterOS: %v", err)
	}
	if !more {
		st.Fill = nil
	} else if st.Fill != nil {
		m.logf("RouterOS: loading the address list: %d of %d", st.Fill.Done, st.Fill.Total)
	}
	m.mu.Lock()
	if st.Router == "" {
		st.Router = m.status.Router
	}
	m.status = st
	m.mu.Unlock()
	return more, err
}

// Replaces — список сменила установка: наши записи из прежнего list надо убрать. Вызывать до Run.
func (m *Manager) Replaces(list string) {
	if r := m.Store.Snapshot().RouterSettings(); r.Mode != store.RouterOff && r.Pass != "" {
		m.prevMode, m.prevList, m.prevConn = r.Mode, list, connOf(r)
	}
}

func (m *Manager) sync(ctx context.Context, r store.Router, st *Status) (more bool, err error) {
	prevMode, prevList, prevConn := m.prevMode, m.prevList, m.prevConn
	// смена режима или списка: убрать записи прежнего режима
	if prevMode == store.RouterAddressList && (r.Mode != store.RouterAddressList || r.AddressList != prevList) {
		if c, err := m.NewClient(prevConn); err == nil {
			n, left, err := Cleanup(ctx, c, prevList, Batch{Slice: m.slice})
			m.logf("RouterOS: previous mode switched off, entries removed: %d", n)
			if err != nil {
				return false, fmt.Errorf("очистка прежних записей: %w", err)
			}
			if left {
				return true, nil // прежний режим помним: следующий проход доубирает
			}
		}
	}
	if prevMode == store.RouterBGP && r.Mode != store.RouterBGP {
		m.setOpen(false)
		m.bgp.Close()
	}
	if prevMode == store.RouterBGP && prevConn.Pass != "" && (r.Mode != store.RouterBGP || r.AddressList != prevList) {
		if c, err := m.NewClient(prevConn); err == nil { // копия анонсов: её может быть много
			res, err := SyncAddressList(ctx, c, false, prevList+bgpSuffix, nil, Batch{Slice: m.slice})
			if err != nil {
				return false, fmt.Errorf("очистка прежних записей: %w", err)
			}
			if res.More {
				return true, nil
			}
		}
	}
	if prevMode == store.RouterBGP && prevConn.Pass != "" && (r.Mode != store.RouterBGP || r.AddressList != prevList) {
		if c, err := m.NewClient(prevConn); err == nil {
			if err := syncSources(ctx, c, prevList, sources{}); err != nil {
				return false, fmt.Errorf("очистка прежних записей: %w", err)
			}
		}
	}
	if r.Mode == store.RouterOff {
		if prevMode == store.RouterBGP || r.SyncDNS {
			// записи DNS FWD при выключении тоже убираются
			if c, err := m.NewClient(connOf(r)); err == nil && r.URL != "" && r.User != "" {
				_, _ = SyncDNSForward(ctx, c, "", nil)
			}
		}
		m.prevMode, m.prevList = r.Mode, r.AddressList
		return false, nil
	}
	o := m.Tunnels.Options()
	if !o.AutoRoute || o.LanIface == "" {
		return false, errors.New("интеграция работает только в режиме шлюза")
	}
	ex := m.Policy.Export(r.StaticLimit, r.DomainLimit)
	st.Static, st.Dropped, st.Limit = len(ex.Prefixes), ex.Dropped, r.StaticLimit
	cip, cerr := m.containerIP(ctx, r)
	if cerr == nil {
		st.ContainerV = cip.String()
	}

	if r.Mode == store.RouterBGP { // сначала анонсы: ошибка входа в роутер им не мешает
		if err := m.announce(ctx, r, ex, cip, cerr, st); err != nil {
			return false, err
		}
	}
	if bgpOnly(r) {
		m.setOpen(false)
		m.prevMode, m.prevList, m.prevConn = r.Mode, r.AddressList, connOf(r)
		return false, nil
	}
	c, err := m.NewClient(connOf(r))
	if err != nil {
		return false, err
	}
	if name, ver, err := c.Identity(ctx); err == nil {
		st.Router = strings.TrimSpace(name + " · RouterOS " + ver)
	} else {
		return false, err
	}

	if err := m.sources(ctx, c, r, st); err != nil {
		return false, err
	}
	list := r.AddressList
	if r.Mode == store.RouterBGP {
		list += bgpSuffix
		if st.Marks == nil || !st.Marks.Stop { // без правила копия ни к чему
			ex.Prefixes, ex.Learned = nil, nil
		}
	}
	switch r.Mode {
	case store.RouterAddressList, store.RouterBGP:
		dyn := time.Duration(r.DynamicMin) * time.Minute
		desired := map[bool]map[string]Entry{false: {}, true: {}}
		for _, p := range ex.Prefixes {
			if r.Mode == store.RouterAddressList || p.Addr().Is4() { // по BGP анонсируется только IPv4
				desired[p.Addr().Is6()][AddrKey(p)] = Entry{Comment: Marker + " static"}
			}
		}
		now := time.Now()
		for _, l := range ex.Learned {
			if r.Mode == store.RouterBGP && !l.Addr.Is4() {
				continue
			}
			p := netip.PrefixFrom(l.Addr, l.Addr.BitLen())
			key := AddrKey(p)
			if _, static := desired[l.Addr.Is6()][key]; static {
				continue
			}
			ttl := min(l.Expires.Sub(now), dyn)
			if ttl < time.Minute {
				continue
			}
			desired[l.Addr.Is6()][key] = Entry{Comment: Marker + " dns " + l.By, Timeout: ttl}
			if r.Mode == store.RouterAddressList { // анонсы уже посчитаны
				st.Dynamic++
			}
		}
		before, total := 0, len(desired[false])+len(desired[true])
		for _, v6 := range []bool{false, true} {
			if v6 && r.Mode == store.RouterBGP {
				break
			}
			from := -1
			progress := func(done, _ int) {
				done += before
				if from < 0 {
					from = done - 1
				}
				if total-from >= fillMin && (done == from+1 || done%fillStep == 0 || done == total) {
					m.showFill(st, done, total)
				}
			}
			res, err := SyncAddressList(ctx, c, v6, list, desired[v6], Batch{m.slice, progress})
			st.Added += res.Added
			st.Removed += res.Removed
			if err != nil {
				if v6 && strings.Contains(err.Error(), "404") {
					continue // пакет ipv6 выключен на роутере
				}
				return false, err
			}
			if res.More {
				more = true
				break // имена для DNS роутера обновляются и в неполном проходе
			}
			before += len(desired[v6])
		}
		if r.Mode == store.RouterBGP {
			if st.Marks != nil && st.Marks.Stop {
				st.Guard = total
			}
			d := m.Store.Snapshot().VPNDown
			all := d != nil && d.Direct && len(d.Except) == 0
			some := d != nil && (d.Direct || len(d.Except) > 0)
			// пускать только часть устройств можно, когда остальных есть чем остановить
			m.setOpen(all || (some && st.Marks != nil && st.Marks.Stop && !more))
		}
	}

	if r.SyncDNS {
		if cerr != nil {
			return false, cerr
		}
		st.ForwardTo = cip.String()
		res, err := SyncDNSForward(ctx, c, cip.String(), ex.Domains)
		st.Domains = res.Added + res.Kept + res.Refreshed
		st.Added += res.Added
		st.Removed += res.Removed
		if err != nil {
			return false, err
		}
	} else if prevMode != "" {
		if _, err := SyncDNSForward(ctx, c, "", nil); err != nil {
			return false, err
		}
	}
	m.prevMode, m.prevList, m.prevConn = r.Mode, r.AddressList, connOf(r)
	return more, nil
}

// showFill показывает ход загрузки, не дожидаясь конца прохода.
func (m *Manager) showFill(st *Status, done, total int) {
	st.Fill = &Fill{done, total}
	cur := *st
	m.mu.Lock()
	cur.LastSync = m.status.LastSync
	m.status = cur
	m.mu.Unlock()
}

// announce отдаёт роутеру сети по BGP.
func (m *Manager) announce(ctx context.Context, r store.Router, ex policy.Export, cip netip.Addr, cerr error, st *Status) error {
	if cerr != nil {
		return cerr
	}
	peer := m.gatewayIP(ctx)
	if r.BGPPeer != "" {
		peer, _ = netip.ParseAddr(r.BGPPeer)
	}
	if !peer.IsValid() {
		return errors.New("BGP: не найден адрес роутера, укажите его")
	}
	var list []netip.Prefix
	list = append(list, ex.Prefixes...)
	for _, l := range ex.Learned {
		list = append(list, netip.PrefixFrom(l.Addr, l.Addr.BitLen()))
		st.Dynamic++
	}
	if err := m.bgp.Configure(&BGPConfig{Peer: netip.AddrPortFrom(peer, 179), LocalAS: r.BGPLocalAS, RemoteAS: r.BGPRemoteAS,
		RouterID: cip, NextHop: cip}); err != nil {
		return err
	}
	m.annMu.Lock()
	m.ann = list
	m.publish()
	m.annMu.Unlock()
	return nil
}

// publish отдаёт анонсы. Пока живых туннелей нет, а без VPN кому-то можно напрямую, анонсов нет: роутер
// отправит сайты в WAN сам, и правило bgp_stop остановит тех, кому нельзя. Вызывать с annMu.
func (m *Manager) publish() {
	if m.open && m.dead >= deadAfter {
		m.bgp.SetPrefixes(nil)
		return
	}
	m.bgp.SetPrefixes(m.ann)
}

func (m *Manager) setOpen(open bool) {
	m.annMu.Lock()
	defer m.annMu.Unlock()
	if m.open != open {
		m.open = open
		m.publish()
	}
}

const (
	aliveEvery = 5 * time.Second
	deadAfter  = 2 // столько проверок подряд, чтобы не дёргать маршруты при переподключении
)

// watchAlive следит, есть ли живые туннели: от этого зависят анонсы в режиме BGP.
func (m *Manager) watchAlive(ctx context.Context) {
	tick := time.NewTicker(aliveEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if m.Store.Snapshot().RouterSettings().Mode == store.RouterBGP {
			m.sawAlive(m.Alive(ctx))
		}
	}
}

func (m *Manager) sawAlive(ok bool) {
	m.annMu.Lock()
	defer m.annMu.Unlock()
	was := m.dead >= deadAfter
	if m.dead++; ok {
		m.dead = 0
	}
	if now := m.dead >= deadAfter; now != was {
		if m.open {
			m.logf("BGP: a tunnel works: %v, routes are announced: %v", !now, !now)
		}
		m.publish()
	}
}

// Run синхронизирует при изменениях политики (не чаще раза в 10 секунд) и
// каждые 5 минут.
func (m *Manager) Run(ctx context.Context) {
	m.init()
	if m.Policy != nil {
		m.Policy.OnChange(m.Wake)
	}
	defer m.bgp.Close()
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	if m.Ready != nil {
		select {
		case <-ctx.Done():
			return
		case <-m.Ready:
		case <-time.After(readyWait):
		}
	}
	if m.Alive != nil {
		go m.watchAlive(ctx)
	}
	first := time.After(15 * time.Second)
	last := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-tick.C:
		case <-m.wake:
			if wait := 10*time.Second - time.Since(last); wait > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		}
		if m.Store.Snapshot().RouterSettings().Mode == store.RouterOff && m.prevMode == "" {
			continue
		}
		// большой список идёт порциями подряд, без пауз и без общего срока
		for more := true; more && ctx.Err() == nil; {
			last = time.Now()
			sctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
			more, _ = m.Sync(sctx)
			cancel()
		}
	}
}

// Lease — аренда DHCP роутера (для справочника устройств).
type Lease struct {
	Addr     string `json:"addr"`
	MAC      string `json:"mac,omitempty"`
	HostName string `json:"host_name,omitempty"`
	Comment  string `json:"comment,omitempty"`
	Dynamic  bool   `json:"dynamic"`
}

// Leases читает аренды DHCP-сервера роутера (/ip/dhcp-server/lease). Нужны права
// на чтение; интеграция при этом может быть выключена, важно лишь подключение.
func (m *Manager) Leases(ctx context.Context, r store.Router) ([]Lease, error) {
	m.init()
	c, err := m.NewClient(connOf(r))
	if err != nil {
		return nil, err
	}
	rows, err := c.Print(ctx, "/ip/dhcp-server/lease", nil)
	if err != nil {
		return nil, err
	}
	out := make([]Lease, 0, len(rows))
	for _, row := range rows {
		a, err := netip.ParseAddr(row["address"])
		if err != nil {
			continue
		}
		out = append(out, Lease{Addr: a.String(), MAC: row["mac-address"], HostName: row["host-name"], Comment: row["comment"], Dynamic: row["dynamic"] == "true"})
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := netip.ParseAddr(out[i].Addr)
		b, _ := netip.ParseAddr(out[j].Addr)
		return a.Less(b)
	})
	return out, nil
}

// Host — сведения о роутере для строки «Система» на «Обзоре».
type Host struct {
	Model    string `json:"model,omitempty"`     // board-name: «hAP ax^3», «CHR …»
	Arch     string `json:"arch,omitempty"`      // architecture-name
	Version  string `json:"version,omitempty"`   // версия RouterOS
	CPULoad  int    `json:"cpu_load"`            // % по данным RouterOS
	MemFree  uint64 `json:"mem_free,omitempty"`  // байт
	MemTotal uint64 `json:"mem_total,omitempty"` // байт
	CtMem    uint64 `json:"ct_mem,omitempty"`    // memory-current этого контейнера, если RouterOS его отдал
	CtSize   uint64 `json:"ct_size,omitempty"`   // размер распакованного контейнера, если RouterOS его отдал
	At       int64  `json:"at"`
	Error    string `json:"error,omitempty"`
}

// hostTTL — как долго держать сведения о роутере: строка «Система» меняется редко,
// а лишние запросы REST нагружают роутер.
const hostTTL = 60 * time.Second

// Host возвращает последние сведения о роутере и, если они старше минуты, обновляет
// их в фоне (запрос к странице не ждёт REST). ok=false — подключение не настроено.
// После смены настроек подключения прежние сведения сбрасываются.
func (m *Manager) Host() (Host, bool) {
	m.init()
	// адрес и пользователь заданы по умолчанию у всех, подключение настроено, когда есть пароль
	r := m.Store.Snapshot().RouterSettings()
	if r.URL == "" || r.User == "" || r.Pass == "" {
		return Host{}, false
	}
	m.hostMu.Lock()
	defer m.hostMu.Unlock()
	if conn := connOf(r); conn != m.hostConn {
		m.host, m.hostConn = Host{}, conn // другой роутер или пароль: старые сведения не показываем
	}
	if !m.hostBusy && (m.host.At == 0 || time.Since(time.Unix(m.host.At, 0)) >= hostTTL) {
		m.hostBusy = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			h := m.fetchHost(ctx, r)
			m.hostMu.Lock()
			if connOf(r) == m.hostConn {
				m.host = h
			}
			m.hostBusy = false
			m.hostMu.Unlock()
		}()
	}
	return m.host, true
}

func (m *Manager) fetchHost(ctx context.Context, r store.Router) Host {
	h := Host{At: time.Now().Unix()}
	c, err := m.NewClient(connOf(r))
	if err == nil {
		var data []byte
		if data, err = c.do(ctx, http.MethodGet, "/system/resource", nil); err == nil {
			var res map[string]string
			if err = json.Unmarshal(data, &res); err == nil {
				h.Model, h.Arch, h.Version = res["board-name"], res["architecture-name"], res["version"]
				h.CPULoad, _ = strconv.Atoi(res["cpu-load"])
				h.MemFree, _ = strconv.ParseUint(res["free-memory"], 10, 64)
				h.MemTotal, _ = strconv.ParseUint(res["total-memory"], 10, 64)
			}
		}
		// свой контейнер: по имени или по каталогу; нет прав или поля — просто без этих чисел
		if rows, e := c.Print(ctx, "/container", nil); e == nil {
			for _, row := range rows {
				if ContainerRowIsOurs(row, m.Name) {
					h.CtMem = parseSize(row["memory-current"])
					h.CtSize = parseSize(row["container-size"])
					break
				}
			}
		}
	}
	if err != nil {
		h.Error = err.Error()
	}
	return h
}

// ContainerRowIsOurs — строка /container этого приложения: имя из установки, awg31 (install-container.rsc)
// или app-awg31 (/app), либо каталог с awg31 в пути.
func ContainerRowIsOurs(row Row, name string) bool {
	n := row["name"]
	if n == "awg31" || (name != "" && n == name) || strings.HasSuffix(n, "awg31") {
		return true
	}
	return strings.Contains(row["root-dir"], "/awg31/") || strings.HasSuffix(row["root-dir"], "/awg31")
}

// parseSize читает размер из ответа RouterOS: «17998848», «17.2MiB», «8.7MiB», «512KiB».
func parseSize(v string) uint64 {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	mul := float64(1)
	for _, u := range []struct {
		s string
		m float64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(v, u.s) {
			v, mul = strings.TrimSuffix(v, u.s), u.m
			break
		}
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || f < 0 {
		return 0
	}
	return uint64(f * mul)
}
