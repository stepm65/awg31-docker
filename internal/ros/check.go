package ros

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"awg31/internal/store"
)

// Проверка роутера из консоли: правила, которые ставит router-setup.rsc, на месте, включены и стоят по
// порядку. Исправляются только наши правила. Наше — это начало комментария из установки плюс известное
// окончание, целиком: правило пользователя «office_printer» при начале «office_» нашим не считается.
// Чужие правила только показываются.

// Check — одна строка проверки. Текст по коду Key собирает интерфейс.
type Check struct {
	ID     string         `json:"id"`
	State  string         `json:"state"` // ok | warn | bad
	Key    string         `json:"key"`
	Args   map[string]any `json:"args,omitempty"`
	Change string         `json:"change,omitempty"` // что изменит исправление; пусто — сами не исправляем
	Cmd    string         `json:"cmd,omitempty"`    // команда, которую человек выполняет на роутере сам

	fix func(ctx context.Context, c *Client) error
}

const (
	mangle = "/ip/firewall/mangle"
	nat    = "/ip/firewall/nat"
	filter = "/ip/firewall/filter"
	routes = "/ip/route"

	localList = "awg31-local"
)

var privateNets = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16", "224.0.0.0/4", "127.0.0.0/8"}

// rule — наше правило: must сверяется и исправляется, add — остальное, нужное новому правилу.
type rule struct {
	name      string
	must, add Row
	either    map[string][]string // поле, у которого годится несколько значений
}

// inspect — разбор одного роутера.
type inspect struct {
	c   *Client
	r   store.Router
	in  store.Install
	ip  string // адрес контейнера
	vif string // его veth
	out []Check

	iif    string // список интерфейсов, которым ограничены правила mangle
	iifOK  bool   // он известен: есть хотя бы одно из правил, где он записан
	turned bool   // правила выключила автоотмена
}

func on(row Row) bool { return row["disabled"] != "true" && row["disabled"] != "yes" }

func (x *inspect) ok(id, key string, args map[string]any) {
	x.out = append(x.out, Check{ID: id, State: "ok", Key: key, Args: args})
}

func (x *inspect) mangleRules() []rule {
	tbl, list := x.in.Table, x.r.AddressList
	mark := func(name string, must Row) rule {
		r := rule{name: name, must: must, add: Row{"chain": "prerouting", "action": "mark-connection", "connection-mark": "no-mark", "connection-state": "new",
			"dst-address-type": "!local", "passthrough": "yes"}}
		must["new-connection-mark"] = tbl
		return r
	}
	dev, all := mark("mark_dev", Row{"src-address-list": list + devSuffix}), mark("mark_all", Row{"src-address-list": list + allSuffix})
	dev.add["dst-address-list"], all.add["dst-address-list"] = "!"+localList, "!"+localList
	conn := mark("mark_conn", Row{"dst-address-list": list})
	conn.either = map[string][]string{"dst-address-list": {"!" + localList}} // режим «весь трафик» из установки
	route := func(name string, must Row) rule {
		must["connection-mark"], must["new-routing-mark"] = tbl, tbl
		return rule{name: name, must: must, add: Row{"chain": "prerouting", "action": "mark-routing", "passthrough": "no"}}
	}
	out := []rule{
		{name: "accept_veth", must: Row{"in-interface": x.vif}, add: Row{"chain": "prerouting", "action": "accept"}},
		{name: "accept_container", must: Row{"src-address": x.ip}, add: Row{"chain": "prerouting", "action": "accept"}},
		conn, dev, all,
		{name: "back", must: Row{"connection-mark": tbl, "in-interface-list": "WAN"}, add: Row{"chain": "prerouting", "action": "accept"}},
		route("hold", Row{"src-address-list": list + holdSuffix}),
		{name: "direct", must: Row{"connection-mark": tbl, "src-address-list": list + directSuffix}, add: Row{"chain": "prerouting", "action": "accept", "disabled": "yes"}},
		route("route", Row{}),
	}
	if x.vif == "" {
		out = out[1:]
	}
	return out
}

// has — у правила есть поле со списком интерфейсов из установки.
func takesIface(name string) bool { return !strings.HasPrefix(name, "accept_") && name != "back" }

func same(field, got, want string) bool {
	if field == "src-address" || field == "dst-address" || field == "to-addresses" || field == "gateway" {
		got, want = strings.TrimSuffix(got, "/32"), strings.TrimSuffix(want, "/32")
	}
	return got == want
}

// diff — какие поля надо вернуть.
func (q rule) diff(row Row) Row {
	out := Row{}
	for k, want := range q.must {
		if !same(k, row[k], want) && !slices.Contains(q.either[k], row[k]) {
			out[k] = want
		}
	}
	return out
}

func describe(was, set Row) string {
	var keys []string
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for i, k := range keys {
		old := was[k]
		if old == "" {
			old = "none"
		}
		keys[i] = k + ": " + old + " → " + set[k]
	}
	return strings.Join(keys, ", ")
}

func (x *inspect) find(rows []Row, name string) Row {
	for _, r := range rows {
		if r["comment"] == x.in.Prefix+name && r["dynamic"] != "true" {
			return r
		}
	}
	return nil
}

// rules сверяет правила одного меню. why — код пояснения, чем грозит отсутствие.
func (x *inspect) rules(path string, rows []Row, want []rule, top bool) (good bool) {
	good = true
	for _, q := range want {
		row, full := x.find(rows, q.name), x.in.Prefix+q.name
		k := Check{ID: path + " " + q.name, State: "bad", Args: map[string]any{"rule": full, "what": q.name}}
		switch {
		case row == nil:
			k.Key = "ruleGone"
			set := Row{"comment": full}
			for _, m := range []Row{q.add, q.must} {
				for f, v := range m {
					set[f] = v
				}
			}
			if path == mangle && takesIface(q.name) {
				if !x.iifOK { // источники трафика спросить не у кого: правило вышло бы шире прежнего
					k.Cmd = "setup"
					break
				}
				if x.iif != "" {
					set["in-interface-list"] = x.iif
				} else if q.name == "mark_all" {
					set["in-interface-list"] = "LAN"
				}
			}
			k.Change = path + ", " + full + ": +"
			k.fix = func(ctx context.Context, c *Client) error {
				if top { // наши разрешения стоят выше запретов
					if all, err := c.Print(ctx, path, nil, ".id", "dynamic"); err != nil {
						return err
					} else if i := slices.IndexFunc(all, func(r Row) bool { return r["dynamic"] != "true" }); i >= 0 {
						set["place-before"] = all[i][".id"]
					}
				}
				_, err := c.Add(ctx, path, set)
				return err
			}
		case !on(row) && q.name != "direct": // direct включает и выключает Netwatch
			k.Key = "ruleOff"
			set := q.diff(row)
			set["disabled"] = "no"
			k.Change = path + ", " + full + ", " + describe(Row{"disabled": "yes"}, Row{"disabled": "no"})
			k.fix = func(ctx context.Context, c *Client) error { return c.Set(ctx, path, row[".id"], set) }
			if x.turned {
				k.Change, k.fix = "", nil // одна строка об автоотмене говорит за все
				good = false
				continue
			}
		default:
			set := q.diff(row)
			if len(set) == 0 {
				continue
			}
			k.Key = "ruleWrong"
			k.Change = path + ", " + full + ", " + describe(row, set)
			k.fix = func(ctx context.Context, c *Client) error { return c.Set(ctx, path, row[".id"], set) }
		}
		good = false
		x.out = append(x.out, k)
	}
	return good
}

// order — наши правила mangle стоят по порядку; чужие выше них называем.
func (x *inspect) order(rows []Row, want []rule) bool {
	var ours []string // .id в нужном порядке
	at := map[string]int{}
	n := 0
	for _, r := range rows {
		if r["dynamic"] != "true" {
			at[r[".id"]] = n
			n++
		}
	}
	last, sorted, first := -1, true, n
	for _, q := range want {
		if r := x.find(rows, q.name); r != nil {
			p := at[r[".id"]]
			sorted, last, first = sorted && p > last, p, min(first, p)
			ours = append(ours, r[".id"])
		}
	}
	if !sorted {
		x.out = append(x.out, Check{ID: "order", State: "bad", Key: "order", Args: map[string]any{"p": x.in.Prefix}, Change: mangle + ", " + x.in.Prefix + "…: move",
			fix: func(ctx context.Context, c *Client) error {
				// каждое ставим перед последним (route): порядок собирается сам
				end := ours[len(ours)-1]
				for _, id := range ours[:len(ours)-1] {
					if err := c.Move(ctx, mangle, id, end); err != nil {
						return err
					}
				}
				return nil
			}})
	}
	var above []string
	for _, r := range rows {
		if r["dynamic"] == "true" || !on(r) || r["chain"] != "prerouting" || at[r[".id"]] >= first || r["action"] == "passthrough" || r["action"] == "log" {
			continue
		}
		name := r["comment"]
		if name == "" {
			name = r["action"] + " " + r["chain"]
		}
		above = append(above, name)
	}
	if len(above) > 0 {
		x.out = append(x.out, Check{ID: "above", State: "warn", Key: "above", Args: map[string]any{"rules": above[:min(3, len(above))], "n": len(above)}})
	}
	return sorted
}

func (x *inspect) routes(ctx context.Context, watch []Row) error {
	get := func(name string) (Row, error) {
		rows, err := x.c.Print(ctx, routes, map[string]string{"comment": x.in.Prefix + name}, ".id", "comment", "gateway", "disabled", "routing-table")
		if err != nil || len(rows) == 0 {
			return nil, err
		}
		return rows[0], nil
	}
	def, err := get("default")
	if err != nil {
		return err
	}
	bh, err := get("bh")
	if err != nil {
		return err
	}
	// проба health, если человек её включил, сама выключает маршрут, пока нет туннеля
	h := x.find(watch, "health")
	held := h != nil && on(h) && h["status"] != "up"
	full := x.in.Prefix + "default"
	if def != nil && !on(def) && held {
		x.out = append(x.out, Check{ID: "route", State: "warn", Key: "routeHeld", Args: map[string]any{"rule": x.in.Prefix + "health"}})
	} else if x.rules(routes, rowsOf(def), []rule{{name: "default", must: Row{"gateway": x.ip}, add: Row{"dst-address": "0.0.0.0/0", "routing-table": x.in.Table}}}, false) {
		x.ok("route", "routeOk", map[string]any{"table": x.in.Table, "ip": x.ip, "rule": full})
	}
	x.rules(routes, rowsOf(bh), []rule{{name: "bh", add: Row{"dst-address": "0.0.0.0/0", "distance": "254", "routing-table": x.in.Table, "blackhole": "yes"}}}, false)
	return nil
}

func rowsOf(r Row) []Row {
	if r == nil {
		return nil
	}
	return []Row{r}
}

func (x *inspect) lists(ctx context.Context) error {
	rows, err := x.c.Print(ctx, ListPath(false), map[string]string{"list": localList}, "address", "disabled")
	if err != nil {
		return err
	}
	var miss []string
	for _, n := range privateNets {
		if !slices.ContainsFunc(rows, func(r Row) bool { return r["address"] == n && on(r) }) {
			miss = append(miss, n)
		}
	}
	if len(miss) > 0 {
		x.out = append(x.out, Check{ID: "local", State: "bad", Key: "local", Args: map[string]any{"list": localList, "nets": miss}, Change: ListPath(false) + ", " + localList + ": + " + strings.Join(miss, ", "),
			fix: func(ctx context.Context, c *Client) error {
				for _, n := range miss {
					if _, err := c.Add(ctx, ListPath(false), map[string]string{"list": localList, "address": n, "comment": "awg31: do not send to container"}); err != nil && !alreadyThere(err) {
						return err
					}
				}
				return nil
			}})
	}
	mem, err := x.c.Print(ctx, "/interface/list/member", nil, "list", "interface", "disabled")
	if err != nil {
		return err
	}
	count := map[string]int{}
	for _, r := range mem {
		if !on(r) {
			continue
		}
		count[r["list"]]++
		if (r["list"] == "WAN" || r["list"] == "LAN") && x.vif != "" && r["interface"] == x.vif {
			x.out = append(x.out, Check{ID: "veth " + r["list"], State: "bad", Key: "vethList", Args: map[string]any{"veth": x.vif, "list": r["list"]},
				Cmd: fmt.Sprintf("/interface/list/member/remove [find list=%s interface=%q]", r["list"], x.vif)})
		}
	}
	for _, l := range []struct{ name, state string }{{"WAN", "bad"}, {"LAN", "warn"}} {
		if count[l.name] == 0 {
			x.out = append(x.out, Check{ID: "iface " + l.name, State: l.state, Key: "empty" + l.name, Cmd: "/interface/list/member/add list=" + l.name + " interface=ether1"})
		}
	}
	return nil
}

func (x *inspect) run(ctx context.Context) error {
	veths, err := x.c.Print(ctx, "/interface/veth", nil, "name", "address")
	if err != nil {
		return err
	}
	for _, v := range veths {
		if strings.Contains(","+v["address"], ","+x.ip+"/") {
			x.vif = v["name"]
		}
	}
	mrows, err := x.c.Print(ctx, mangle, nil)
	if err != nil {
		return err
	}
	nrows, err := x.c.Print(ctx, nat, nil, ".id", "comment", "disabled", "dynamic", "src-address")
	if err != nil {
		return err
	}
	frows, err := x.c.Print(ctx, filter, nil)
	if err != nil {
		return err
	}
	watch, err := x.c.Print(ctx, "/tool/netwatch", nil, "comment", "disabled", "status")
	if err != nil {
		return err
	}
	want := x.mangleRules()
	found := 0
	for _, q := range want {
		if r := x.find(mrows, q.name); r != nil {
			found++
			if takesIface(q.name) && (q.name != "mark_all" || r["in-interface-list"] != "LAN") {
				x.iif, x.iifOK = r["in-interface-list"], true
			}
		}
	}
	for _, n := range []string{"nat", "out", "no_wan"} {
		if x.find(append(slices.Clone(nrows), frows...), n) != nil {
			found++
		}
	}
	if found == 0 { // чужие имена или скрипт не запускали: чинить — значит поставить второй набор рядом
		x.out = append(x.out, Check{ID: "none", State: "bad", Key: "none", Args: map[string]any{"p": x.in.Prefix}})
		return nil
	}
	// автоотмена после установки выключила все правила сразу и оставила скрипт, который их вернёт
	if s, err := x.c.Print(ctx, "/system/script", map[string]string{"name": "awg31-rules-on"}, "name"); err == nil && len(s) > 0 {
		if m := x.find(mrows, "mark_conn"); m != nil && !on(m) {
			x.turned = true
			x.out = append(x.out, Check{ID: "undone", State: "bad", Key: "undone", Cmd: "/system/script/run awg31-rules-on"})
		}
	}

	good := x.rules(mangle, mrows, want, false)
	if x.order(mrows, want) && good {
		x.ok("mangle", "mangleOk", map[string]any{"n": len(want)})
	}
	if err := x.routes(ctx, watch); err != nil {
		return err
	}
	if x.find(watch, "direct") == nil {
		x.out = append(x.out, Check{ID: "watch", State: "warn", Key: "watch", Args: map[string]any{"rule": x.in.Prefix + "direct"}, Cmd: "setup"})
	}

	good = x.rules(nat, nrows, []rule{{name: "nat", must: Row{"src-address": x.ip}, add: Row{"chain": "srcnat", "action": "masquerade", "out-interface-list": "WAN"}}}, false)
	fw := []rule{{name: "no_wan", must: Row{"dst-address": x.ip}, add: Row{"chain": "forward", "action": "drop", "connection-state": "new", "in-interface-list": "WAN"}}}
	if x.vif != "" {
		veth := Row{"in-interface": x.vif}
		fw = append(fw, rule{name: "icmp", must: veth, add: Row{"chain": "input", "action": "accept", "protocol": "icmp"}},
			rule{name: "out", must: veth, add: Row{"chain": "forward", "action": "accept", "out-interface-list": "WAN"}},
			rule{name: "api", must: Row{"in-interface": x.vif, "src-address": x.ip}, add: Row{"chain": "input", "action": "accept", "protocol": "tcp", "dst-port": "443,179"}})
	}
	if x.rules(filter, frows, fw, true) && good {
		x.ok("firewall", "firewallOk", nil)
	}
	fast := false
	for _, r := range frows {
		if r["action"] == "fasttrack-connection" && r["dynamic"] != "true" && on(r) && r["connection-mark"] != "no-mark" {
			if name := r["comment"]; !fast {
				x.out = append(x.out, Check{ID: "fasttrack", State: "warn", Key: "fasttrack", Args: map[string]any{"rule": name}, Cmd: "/ip/firewall/filter/set [find where action=fasttrack-connection] connection-mark=no-mark"})
			}
			fast = true
		}
	}
	n := len(x.out)
	if err := x.lists(ctx); err != nil {
		return err
	}
	if len(x.out) == n {
		x.ok("lists", "listsOk", nil)
	}
	return nil
}

// Move ставит запись id перед записью before.
func (c *Client) Move(ctx context.Context, path, id, before string) error {
	if !reID.MatchString(id) || !reID.MatchString(before) {
		return fmt.Errorf("RouterOS: неожиданный .id %q", id)
	}
	_, err := c.do(ctx, http.MethodPost, path+"/move", map[string]string{"numbers": id, "destination": before})
	return err
}

// Check сверяет правила роутера с тем, что ставит установка.
func (m *Manager) Check(ctx context.Context) ([]Check, error) {
	_, out, err := m.check(ctx)
	return out, err
}

func (m *Manager) check(ctx context.Context) (*Client, []Check, error) {
	m.init()
	r := m.Store.Snapshot().RouterSettings()
	if r.Pass == "" {
		return nil, nil, errors.New("консоль не подключена к роутеру: укажите пользователя и пароль в разделе «Подключение»")
	}
	c, err := m.NewClient(connOf(r))
	if err != nil {
		return nil, nil, err
	}
	ip, err := m.containerIP(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	in := m.Install
	if in == (store.Install{}) {
		in = store.NewInstall("", "", "", "")
	}
	x := &inspect{c: c, r: r, in: in, ip: ip.String()}
	if _, err := netip.ParseAddr(x.ip); err != nil {
		return nil, nil, err
	}
	err = x.run(ctx)
	rank := map[string]int{"bad": 0, "warn": 1, "ok": 2}
	slices.SortStableFunc(x.out, func(a, b Check) int { return rank[a.State] - rank[b.State] })
	return c, x.out, err
}

// Fix исправляет то, что человек увидел и одобрил: проверка идёт заново, и меняется только строка, у
// которой совпали и код, и обещанное изменение. Возвращает новую проверку.
func (m *Manager) Fix(ctx context.Context, agreed map[string]string) ([]Check, int, error) {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	c, list, err := m.check(ctx)
	if err != nil {
		return nil, 0, err
	}
	done := 0
	order := func(k Check) int { // порядок правим последним: сначала недостающие правила
		if k.ID == "order" {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b Check) int { return order(a) - order(b) })
	for _, k := range list {
		if want, ok := agreed[k.ID]; !ok || k.fix == nil || want != k.Change {
			continue
		}
		if err := k.fix(ctx, c); err != nil {
			return nil, done, fmt.Errorf("%s: %w", k.Change, err)
		}
		m.logf("RouterOS: fixed from the console: %s", strings.NewReplacer("→", "->", "…", "...").Replace(k.Change))
		done++
	}
	_, list, err = m.check(ctx)
	if err == nil && done > 0 { // недостающее правило встало в конец: порядок — это часть исправления
		for _, k := range list {
			if k.ID == "order" {
				if err := k.fix(ctx, c); err != nil {
					return nil, done, fmt.Errorf("%s: %w", k.Change, err)
				}
				_, list, err = m.check(ctx)
				break
			}
		}
	}
	return list, done, err
}
