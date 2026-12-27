// Package group — группы туннелей: балансировка новых соединений между
// несколькими VPS и резерв «первый исправный по порядку» (этап 5).
//
// Каждая группа получает собственную таблицу маршрутов (tunnel.GroupTableMin…
// GroupTableMax) с default-маршрутом через исправных участников:
//
//   - balance — ECMP: «nexthop dev A weight 2 nexthop dev B weight 1». Ядро
//     выбирает ветку по хешу соединения, поэтому соединение целиком идёт через
//     один туннель. Хеш по портам (fib_multipath_hash_policy=1) включается при
//     старте; без него все соединения одной пары «клиент → адрес» идут через
//     один туннель;
//   - ordered — «default dev X», где X — первый исправный участник списка.
//
// Здоровье берётся у монитора резервирования (рукопожатие и/или TCP-проба);
// неисправный или опущенный участник из маршрута убирается, вернувшийся —
// возвращается. Если исправных участников нет, при kill switch остаётся только
// blackhole: трафик не уходит мимо VPN.
//
// IPv6 идёт через одного участника (первого исправного): надёжность ECMP-
// замены маршрутов IPv6 зависит от ядра, а проверить её в каждом ядре нельзя.
package group

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"awg31/internal/store"
	"awg31/internal/tunnel"
)

// Файлы sysctl (переменные для тестов).
var (
	HashPolicyV4 = "/proc/sys/net/ipv4/fib_multipath_hash_policy"
	HashPolicyV6 = "/proc/sys/net/ipv6/fib_multipath_hash_policy"
	// fib_multipath_hash_fields (ядро 6.0+) выбирает поля хеша при политике 3.
	HashFieldsV4 = "/proc/sys/net/ipv4/fib_multipath_hash_fields"
	HashFieldsV6 = "/proc/sys/net/ipv6/fib_multipath_hash_fields"
)

// Действующий способ деления потоков между участниками (Manager.HashMode).
const (
	HashConnection = "connection"  // хеш по портам: каждое соединение — свой туннель
	HashClient     = "client"      // хеш по адресу источника: все соединения клиента — один туннель
	HashClientPair = "client-pair" // ядро без hash_fields: хеш по паре «клиент — сервер»
)

// hashFieldSrcIP — бит «адрес источника» в fib_multipath_hash_fields.
const hashFieldSrcIP = "1"

// TunnelAPI — то, что группам нужно от tunnel.Manager.
type TunnelAPI interface {
	Table(name string) int
	Options() tunnel.Options
	Primary() string
	RefreshPrimary(ctx context.Context)
}

type nexthop struct {
	Dev    string
	Weight int
}

// MemberStatus — участник группы для UI.
type MemberStatus struct {
	Name    string `json:"name"`
	Weight  int    `json:"weight"`
	Up      bool   `json:"up"`             // туннель поднят
	Healthy bool   `json:"healthy"`        // монитор считает его исправным
	Active  bool   `json:"active"`         // участвует в маршруте сейчас
	Ping    int64  `json:"ping,omitempty"` // мс, сглаженный
}

// Status — состояние группы для UI.
type Status struct {
	Name    string         `json:"name"`
	Mode    string         `json:"mode"`
	Table   int            `json:"table"`
	Primary bool           `json:"primary"`
	Active  int            `json:"active"`
	Route   string         `json:"route,omitempty"` // действующий маршрут IPv4
	Error   string         `json:"error,omitempty"` // почему маршрут группы не лёг
	Members []MemberStatus `json:"members"`
	// Since и Switches — для fastest: с какого времени выбран нынешний и сколько переходов сегодня.
	Since    int64 `json:"since,omitempty"`
	Switches int   `json:"switches,omitempty"`
}

// Manager — группы туннелей.
type Manager struct {
	Store   *store.Store
	Tunnels TunnelAPI
	Runner  tunnel.Runner
	Logf    func(format string, args ...any)
	// IPv6Balance включает деление IPv6-трафика между участниками группы
	// (ECMP-маршрут -6). По умолчанию IPv6 идёт через одного участника: так
	// работает на любом ядре. Если ядро не примет многопутевой IPv6-маршрут,
	// менеджер сам вернётся к одному участнику (см. IPv6Mode).
	IPv6Balance bool
	Now         func() time.Time // подменяется в тестах

	v6broken      atomic.Bool // ядро отвергло IPv6-ECMP: дальше только один участник
	updMu         sync.Mutex  // одно обновление за раз
	mu            sync.RWMutex
	tables        map[string]int
	healthy       map[string]bool
	pings         map[string]float64
	fast          map[string]*fastState
	cur           map[string][]nexthop
	applied       map[string]string // "4 150" -> маршрут
	routeErr      map[int]string    // таблица -> ошибка последней укладки IPv4
	force         bool              // ядро могло потерять ветки: переложить маршруты заново
	subs          []func()
	hashErr       bool
	lastSysctlErr error
	hash          string       // действующий способ деления потоков (Hash*), "" — ещё не задан
	v6fell        bool         // IPv6-ветки балансировки откатились на одного участника (для пересчёта подписчиков)
	ruled         map[int]bool // правила fwmark → таблица уже созданы (только под updMu)
}

func (m *Manager) logf(f string, a ...any) {
	if m.Logf != nil {
		m.Logf(f, a...)
	}
}

func (m *Manager) init() {
	if m.tables == nil {
		m.tables, m.healthy, m.cur, m.applied = map[string]int{}, map[string]bool{}, map[string][]nexthop{}, map[string]string{}
	}
}

// OnChange регистрирует функцию, вызываемую при изменении состава активных
// участников какой-либо группы (например, чтобы пересчитать таблицу правил).
func (m *Manager) OnChange(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.subs = append(m.subs, fn)
}

// Has сообщает, что группа с таким именем задана.
func (m *Manager) Has(name string) bool {
	_, ok := m.Store.Snapshot().Group(name)
	return ok
}

// Members — туннели, состоящие хотя бы в одной группе (их не опускает режим
// switch монитора резервирования).
func (m *Manager) Members() map[string]bool {
	out := map[string]bool{}
	for _, g := range m.Store.Snapshot().Groups {
		for _, mem := range g.Members {
			out[mem.Name] = true
		}
	}
	return out
}

// Nexthop возвращает спецификацию следующих переходов группы для
// «ip route replace <префикс> …» (ok=false — исправных участников нет).
func (m *Manager) Nexthop(name string, v6 bool) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return spec(m.cur[name], v6 && !m.v6multi())
}

// v6multi — делится ли IPv6 между участниками: включено и ядро не отказало.
func (m *Manager) v6multi() bool { return m.IPv6Balance && !m.v6broken.Load() }

// IPv6Mode — как идёт IPv6 у групп: "single" (один участник, по умолчанию),
// "balance" (ECMP) или "fallback" (ECMP включён, но ядро его не приняло).
func (m *Manager) IPv6Mode() string {
	switch {
	case !m.IPv6Balance:
		return "single"
	case m.v6broken.Load():
		return "fallback"
	}
	return "balance"
}

// spec — следующие переходы для «ip route replace default …». single=true —
// один (первый) участник даже при нескольких исправных.
func spec(act []nexthop, single bool) (string, bool) {
	switch {
	case len(act) == 0:
		return "", false
	case len(act) == 1 || single:
		return "dev " + act[0].Dev, true
	}
	var b strings.Builder
	for i, n := range act {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "nexthop dev %s weight %d", n.Dev, n.Weight)
	}
	return b.String(), true
}

// Table возвращает таблицу группы, если в ней есть исправные участники (0 — нет
// такой группы или она сейчас пуста). Так устроены метки DNS «через группу».
func (m *Manager) Table(name string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.cur[name]) == 0 {
		return 0
	}
	return m.tables[name]
}

// SetHealth сообщает, какие туннели исправны (вызывает монитор резервирования
// после каждой проверки), и пересчитывает группы.
func (m *Manager) SetHealth(ctx context.Context, healthy map[string]bool) {
	m.mu.Lock()
	m.init()
	m.healthy = healthy
	m.mu.Unlock()
	m.Update(ctx)
}

// TunnelsChanged вызывается после подъёма или остановки туннеля: ветки
// маршрутов, привязанные к исчезнувшему интерфейсу, ядро убирает само, поэтому
// маршруты кладутся заново, даже если состав не изменился.
func (m *Manager) TunnelsChanged() {
	m.mu.Lock()
	m.force = true
	m.mu.Unlock()
	m.Update(context.Background())
}

// Update приводит таблицы групп в соответствие с настройками и здоровьем.
func (m *Manager) Update(ctx context.Context) {
	m.updMu.Lock()
	defer m.updMu.Unlock()
	o := m.Tunnels.Options()
	gateway := o.AutoRoute && o.LanIface != ""
	snap := m.Store.Snapshot()

	m.mu.Lock()
	m.init()
	healthy, force := m.healthy, m.force
	m.force = false
	m.mu.Unlock()

	newCur := map[string][]nexthop{}
	groupTables := map[string]int{}
	used := map[int]bool{}
	m.mu.RLock()
	for _, g := range snap.Groups {
		if t, ok := m.tables[g.Name]; ok {
			groupTables[g.Name] = t
			used[t] = true
		}
	}
	m.mu.RUnlock()
	for _, g := range snap.Groups {
		if _, ok := groupTables[g.Name]; !ok {
			for t := tunnel.GroupTableMin; t <= tunnel.GroupTableMax; t++ {
				if !used[t] {
					groupTables[g.Name], used[t] = t, true
					break
				}
			}
		}
		var act []nexthop
		usable := func(n string) bool { return healthy[n] && m.Tunnels.Table(n) != 0 }
		if g.Mode == store.GroupFastest {
			newCur[g.Name] = m.fastest(g, up(g, usable))
			continue
		}
		for _, mem := range g.Members {
			if usable(mem.Name) {
				act = append(act, nexthop{Dev: mem.Name, Weight: mem.W()})
				if g.Mode == store.GroupOrdered {
					break
				}
			}
		}
		newCur[g.Name] = act
	}

	m.mu.RLock()
	oldTables, oldApplied := m.tables, m.applied
	m.mu.RUnlock()

	applied := map[string]string{}
	for k, v := range oldApplied {
		applied[k] = v
	}
	if gateway {
		m.ensureHash(snap.Groups)
		fams := []string{"-4"}
		if o.IPv6 {
			fams = append(fams, "-6")
		}
		// Удалённые группы убираются ДО укладки маршрутов: новая группа (например,
		// переименованная) может занять освободившуюся таблицу, и очистка не должна
		// стереть её маршрут и правило метки.
		for name, t := range oldTables {
			if _, ok := groupTables[name]; ok {
				continue
			}
			for _, fam := range fams {
				_, _ = m.Runner.Run(ctx, "ip", fam, "route", "flush", "table", strconv.Itoa(t))
				_, _ = m.Runner.Run(ctx, "ip", fam, "rule", "del", "priority", strconv.Itoa(tunnel.ProbeRulePriority(t)))
				delete(applied, fmt.Sprintf("%s %d", fam, t))
			}
			delete(m.ruled, t)
		}
		for _, g := range snap.Groups {
			m.applyTable(ctx, fams, groupTables[g.Name], newCur[g.Name], applied, force)
		}
	}

	m.mu.Lock()
	changed := !reflect.DeepEqual(m.cur, newCur) || len(oldTables) != len(groupTables) || force || m.v6fell
	m.v6fell = false
	m.tables, m.cur, m.applied = groupTables, newCur, applied
	subs := append([]func(){}, m.subs...)
	m.mu.Unlock()

	if changed {
		m.Tunnels.RefreshPrimary(ctx)
		for _, fn := range subs {
			fn()
		}
	}
}

// up заранее узнаёт, какие участники исправны: спрашивать туннели под замком группы нельзя.
func up(g store.Group, usable func(string) bool) func(string) bool {
	ok := map[string]bool{}
	for _, mem := range g.Members {
		ok[mem.Name] = usable(mem.Name)
	}
	return func(n string) bool { return ok[n] }
}

// applyTable кладёт default-маршрут группы в её таблицу. Пустая группа
// получает blackhole: «ip route replace» заменяет прежний маршрут одной
// операцией, поэтому окна без маршрута нет.
func (m *Manager) applyTable(ctx context.Context, fams []string, table int, act []nexthop, applied map[string]string, force bool) {
	tbl := strconv.Itoa(table)
	if m.ruled == nil {
		m.ruled = map[int]bool{}
	}
	for _, fam := range fams {
		key := fmt.Sprintf("%s %d", fam, table)
		v6 := fam == "-6"
		want, ok := spec(act, v6 && !m.v6multi())
		if !ok {
			want = "-"
		}
		if applied[key] == want && !force {
			continue
		}
		if !m.ruled[table] {
			// метка пробы и DNS «через группу» ведёт в таблицу группы
			prio := strconv.Itoa(tunnel.ProbeRulePriority(table))
			_, _ = m.Runner.Run(ctx, "ip", fam, "rule", "del", "priority", prio)
			_, _ = m.Runner.Run(ctx, "ip", fam, "rule", "add", "priority", prio, "fwmark", fmt.Sprintf("0x%x", tunnel.ProbeMark(table)), "lookup", tbl)
		}
		args := []string{fam, "route", "replace", "blackhole", "default", "table", tbl}
		if ok {
			// table — до «nexthop …»: после списка выходов команда ip других слов не принимает
			args = append([]string{fam, "route", "replace", "default", "table", tbl}, strings.Fields(want)...)
		}
		_, err := m.Runner.Run(ctx, "ip", args...)
		if err != nil && v6 && ok && len(act) > 1 && m.v6multi() {
			// Многопутевой IPv6-маршрут не принят. Если один участник ложится
			// без ошибок, виновата именно балансировка: отключаем её совсем.
			single, _ := spec(act, true)
			if _, err2 := m.Runner.Run(ctx, "ip", append([]string{fam, "route", "replace", "default", "table", tbl}, strings.Fields(single)...)...); err2 == nil {
				m.v6broken.Store(true)
				m.v6fell = true
				m.logf("group (table %d): the kernel rejected an IPv6 multipath route (%v); IPv6 goes through one tunnel of a group", table, err)
				applied[key] = single
				continue
			}
		}
		if err != nil {
			if fam == "-4" {
				m.logf("group (table %d): %v", table, err)
				m.setRouteErr(table, tunnel.Redact(err.Error()))
			}
			delete(applied, key) // в следующий раз попробуем снова
			continue
		}
		applied[key] = want
		if fam == "-4" {
			m.setRouteErr(table, "")
		}
	}
	m.ruled[table] = true
}

func (m *Manager) setRouteErr(table int, msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.routeErr == nil {
		m.routeErr = map[int]string{}
	}
	m.routeErr[table] = msg
}

// ensureHash настраивает хеширование ECMP, если есть группа balance: по портам
// (каждое соединение — свой туннель) или, если у какой-нибудь группы включена
// привязка клиента, по адресу источника. sysctl один на всё пространство имён
// контейнера, поэтому привязка клиента у одной группы действует для всех.
func (m *Manager) ensureHash(groups []store.Group) {
	need, client := false, false
	for _, g := range groups {
		if g.Mode == store.GroupBalance && len(g.Members) > 1 {
			need = true
			client = client || g.Affinity == store.GroupAffinityClient
		}
	}
	if !need {
		m.setHashMode("")
		return
	}
	mode := HashConnection
	if client {
		mode = HashClient
	}
	for _, p := range [][2]string{{HashPolicyV4, HashFieldsV4}, {HashPolicyV6, HashFieldsV6}} {
		got := m.setHash(p[0], p[1], client)
		if p[0] == HashPolicyV4 {
			mode = got
		}
	}
	m.setHashMode(mode)
}

func (m *Manager) setHashMode(mode string) {
	m.mu.Lock()
	m.hash = mode
	m.mu.Unlock()
}

// setHash пишет sysctl политики хеширования для одного семейства адресов и возвращает
// способ, который получился.
func (m *Manager) setHash(policy, fields string, client bool) string {
	if !client {
		if !m.writeSysctl(policy, "1") {
			m.warnHash(policy, "could not enable per-port hashing (%s): %v; connections of one client-to-address pair will use a single tunnel; set net.ipv4.fib_multipath_hash_policy=1")
		}
		return HashConnection
	}
	// хеш только по адресу источника: политика 3 и поле «адрес источника» (ядро 6.0+)
	if m.writeSysctl(fields, hashFieldSrcIP) && m.writeSysctl(policy, "3") {
		return HashClient
	}
	// ядро старше: хеш по адресам источника и назначения (политика 0). Один клиент к одному
	// серверу идёт через один туннель, к разным серверам — через разные.
	if m.writeSysctl(policy, "0") {
		if !m.hashErr {
			m.hashErr = true
			m.logf("balancing: this kernel has no fib_multipath_hash_fields (Linux 6.0+): connections of one client to one server address stay in one tunnel, but one client may use different tunnels for different servers")
		}
		return HashClientPair
	}
	m.warnHash(policy, "could not set address hashing (%s): %v")
	return ""
}

func (m *Manager) warnHash(path, format string) {
	if m.hashErr {
		return
	}
	m.hashErr = true
	m.logf("balancing: "+format, path, m.lastSysctlErr)
}

// writeSysctl записывает значение, если оно ещё не такое; ok=false — записать не удалось.
func (m *Manager) writeSysctl(path, val string) bool {
	if cur, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(cur)) == val {
		return true
	}
	if err := os.WriteFile(path, []byte(val), 0o644); err != nil {
		m.lastSysctlErr = err
		return false
	}
	return true
}

// HashMode возвращает способ деления потоков, который включил контейнер ("" — группы balance
// нет или включить не удалось).
func (m *Manager) HashMode() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.hash
}

// HashFields возвращает fib_multipath_hash_fields для IPv4 ("" — ядро этого файла не знает).
func HashFields() string {
	raw, err := os.ReadFile(HashFieldsV4)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// HashPolicy возвращает действующее значение fib_multipath_hash_policy для IPv4
// (1 — по портам; "" — не удалось прочитать).
func HashPolicy() string {
	raw, err := os.ReadFile(HashPolicyV4)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// Status возвращает состояние всех групп.
func (m *Manager) Status() []Status {
	snap := m.Store.Snapshot()
	primary := m.Tunnels.Primary()
	// туннели опрашиваются до блокировки: tunnel.Manager держит свою блокировку,
	// когда просит у группы маршрут, и два замка в разном порядке — взаимная
	// блокировка
	up := map[string]bool{}
	for _, g := range snap.Groups {
		for _, mem := range g.Members {
			up[mem.Name] = m.Tunnels.Table(mem.Name) != 0
		}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Status, 0, len(snap.Groups))
	for _, g := range snap.Groups {
		act := m.cur[g.Name]
		inAct := map[string]bool{}
		for _, a := range act {
			inAct[a.Dev] = true
		}
		st := Status{Name: g.Name, Mode: g.Mode, Table: m.tables[g.Name], Primary: g.Name == primary, Active: len(act), Error: m.routeErr[m.tables[g.Name]]}
		st.Route, _ = spec(act, false)
		for _, mem := range g.Members {
			st.Members = append(st.Members, MemberStatus{
				Name: mem.Name, Weight: mem.W(), Up: up[mem.Name], Healthy: m.healthy[mem.Name], Active: inAct[mem.Name], Ping: int64(m.pings[mem.Name] + 0.5),
			})
		}
		if f := m.fast[g.Name]; f != nil && g.Mode == store.GroupFastest {
			st.Since = f.since.Unix()
			if f.day == m.now().Format(time.DateOnly) {
				st.Switches = f.switches
			}
		}
		out = append(out, st)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Router дополняет tunnel.Manager группами: Table(имя группы) возвращает её
// таблицу, Nexthop — маршрут. Передаётся политике и DNS-форвардеру.
type Router struct {
	*tunnel.Manager
	G *Manager
}

// Table — таблица туннеля или группы.
func (r Router) Table(name string) int {
	if t := r.G.Table(name); t != 0 {
		return t
	}
	return r.Manager.Table(name)
}

// Nexthop — маршрут группы; для имени туннеля ok=false.
func (r Router) Nexthop(name string, v6 bool) (string, bool) { return r.G.Nexthop(name, v6) }
