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
// Чужие правила только показываются. Сверяются все поля, которые задаёт установка, и лишние условия.
// Поля, которые человек мог поменять под свою сеть (списки интерфейсов, порты), сами не возвращаются.
// Проверяется только IPv4.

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

// rule — наше правило: какие поля у него должны быть.
type rule struct {
	name   string
	want   Row
	either map[string][]string // поле, у которого годится несколько значений
}

// own — поля, которые человек мог поменять под свою сеть: отличие показываем, но сами не возвращаем.
var own = []string{"in-interface-list", "out-interface-list", "connection-state", "dst-address-type", "dst-port", "distance", "blackhole"}

// matchers — условия правила: лишнее сужает его так, что по остальным полям не видно.
var matchers = []string{"src-address", "dst-address", "src-address-list", "dst-address-list", "in-interface", "out-interface", "in-interface-list", "out-interface-list",
	"protocol", "src-port", "dst-port", "port", "connection-mark", "connection-state", "connection-nat-state", "connection-type", "packet-mark", "routing-mark", "dst-address-type",
	"src-address-type", "src-mac-address", "layer7-protocol", "content", "tls-host", "limit", "dst-limit", "time", "blackhole"}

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
	mark := func(name, field, value string) rule {
		q := rule{name: name, want: Row{"chain": "prerouting", "action": "mark-connection", "connection-mark": "no-mark", "connection-state": "new",
			"dst-address-type": "!local", "passthrough": "yes", "new-connection-mark": tbl, "dst-address-list": "!" + localList}}
		q.want[field] = value
		return q
	}
	conn := mark("mark_conn", "dst-address-list", list)
	conn.either = map[string][]string{"dst-address-list": {"!" + localList}} // режим «весь трафик» из установки
	accept := func(name string, want Row) rule {
		want["chain"], want["action"] = "prerouting", "accept"
		return rule{name: name, want: want}
	}
	route := func(name string, want Row) rule {
		want["chain"], want["action"], want["passthrough"] = "prerouting", "mark-routing", "no"
		want["connection-mark"], want["new-routing-mark"] = tbl, tbl
		return rule{name: name, want: want}
	}
	out := []rule{
		accept("accept_veth", Row{"in-interface": x.vif}),
		accept("accept_container", Row{"src-address": x.ip}),
		conn, mark("mark_dev", "src-address-list", list+devSuffix), mark("mark_all", "src-address-list", list+allSuffix),
		accept("back", Row{"connection-mark": tbl, "in-interface-list": "WAN"}),
		route("hold", Row{"src-address-list": list + holdSuffix}),
		accept("direct", Row{"connection-mark": tbl, "src-address-list": list + directSuffix}),
		route("route", Row{}),
	}
	if x.vif == "" {
		out = out[1:]
	}
	return out
}

// takesIface — у правила есть поле со списком интерфейсов из установки.
func takesIface(name string) bool {
	return strings.HasPrefix(name, "mark_") || name == "hold" || name == "direct" || name == "route"
}

// value приводит значение поля к одному виду: RouterOS отвечает «true», а принимает «yes»; у признака
// вроде blackhole значения может не быть совсем.
func value(row Row, field string) string {
	v, has := row[field]
	switch {
	case v == "true" || (field == "blackhole" && has && v == ""):
		return "yes"
	case v == "false":
		if field == "blackhole" {
			return ""
		}
		return "no"
	case field == "src-address" || field == "dst-address" || field == "gateway":
		return strings.TrimSuffix(v, "/32")
	}
	return v
}

// diff — что вернуть (fix) и чем правило отличается, но сами не меняем (custom).
func (q rule) diff(path string, row Row) (fix, custom Row) {
	fix, custom = Row{}, Row{}
	for k, want := range q.want {
		if got := value(row, k); got != value(q.want, k) && !slices.Contains(q.either[k], got) {
			if slices.Contains(own, k) {
				custom[k] = want
			} else {
				fix[k] = want
			}
		}
	}
	for _, k := range matchers {
		if _, known := q.want[k]; known || value(row, k) == "" || (path == mangle && k == "in-interface-list" && takesIface(q.name)) {
			continue
		}
		custom[k] = "none"
	}
	if path == mangle && q.name == "mark_all" && row["in-interface-list"] == "" { // без него пометится и то, что пришло из интернета
		custom["in-interface-list"] = "LAN"
	}
	return fix, custom
}

// describe — «поле: было → станет» по алфавиту. was=nil — новое правило, перечисляем его поля.
func describe(was, set Row) string {
	var keys []string
	for k := range set {
		if k != "comment" && k != "place-before" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for i, k := range keys {
		if was == nil {
			keys[i] = k + "=" + set[k]
			continue
		}
		old := value(was, k)
		if old == "" {
			old = "none"
		}
		keys[i] = k + ": " + old + " → " + set[k]
	}
	return strings.Join(keys, ", ")
}

// count — сколько правил с таким названием.
func (x *inspect) count(rows []Row, name string) (n int) {
	for _, r := range rows {
		if r["comment"] == x.in.Prefix+name && r["dynamic"] != "true" {
			n++
		}
	}
	return n
}

func (x *inspect) find(rows []Row, name string) Row {
	for _, r := range rows {
		if r["comment"] == x.in.Prefix+name && r["dynamic"] != "true" {
			return r
		}
	}
	return nil
}

// rules сверяет правила одного меню. top — новое правило ставится выше остальных.
func (x *inspect) rules(path string, rows []Row, want []rule, top bool) (good bool) {
	good = true
	for i, q := range want {
		row, full := x.find(rows, q.name), x.in.Prefix+q.name
		k := Check{ID: path + " " + q.name, State: "bad", Args: map[string]any{"rule": full, "what": q.name}}
		if n := x.count(rows, q.name); n > 1 { // какое из них настоящее, решает человек
			good = false
			x.out = append(x.out, Check{ID: k.ID, State: "bad", Key: "ruleDup", Args: map[string]any{"rule": full, "n": n}, Cmd: path + "/print where comment=\"" + full + "\""})
			continue
		}
		if row == nil {
			good = false
			k.Key = "ruleGone"
			set := Row{"comment": full}
			for f, v := range q.want {
				set[f] = v
			}
			if path == mangle && takesIface(q.name) {
				if !x.iifOK { // источники трафика спросить не у кого: правило вышло бы шире прежнего
					k.Cmd = "setup"
					x.out = append(x.out, k)
					continue
				}
				if x.iif != "" {
					set["in-interface-list"] = x.iif
				} else if q.name == "mark_all" {
					set["in-interface-list"] = "LAN"
				}
			}
			if q.name == "direct" { // включает Netwatch
				set["disabled"] = "yes"
			}
			if path == mangle { // сразу на своё место: перед следующим из наших
				for _, next := range want[i+1:] {
					if r := x.find(rows, next.name); r != nil {
						set["place-before"] = r[".id"]
						break
					}
				}
			}
			k.Change = path + ", " + full + ": + " + describe(nil, set)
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
			x.out = append(x.out, k)
			continue
		}
		set, custom := q.diff(path, row)
		k.Key = "ruleWrong"
		if !on(row) && q.name != "direct" { // direct включает и выключает Netwatch
			if x.turned { // одна строка об автоотмене говорит за все
				good = false
				continue
			}
			k.Key, set["disabled"] = "ruleOff", "no"
		}
		if len(set) > 0 {
			good = false
			k.Change = path + ", " + full + ": " + describe(row, set)
			k.fix = func(ctx context.Context, c *Client) error { return c.Set(ctx, path, row[".id"], set) }
			x.out = append(x.out, k)
		}
		if len(custom) > 0 {
			good = false
			x.out = append(x.out, Check{ID: k.ID + " custom", State: "warn", Key: "ruleCustom", Args: map[string]any{"rule": full, "diff": strings.ReplaceAll(describe(row, custom), " → ", " ≠ ")}})
		}
	}
	return good
}

// order — наши правила mangle стоят по порядку; чужие выше них называем.
func (x *inspect) order(rows []Row, want []rule) bool {
	var names, now []string // в нужном порядке и как стоят сейчас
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
			names = append(names, q.name)
		}
	}
	for _, r := range rows {
		if n, ours := strings.CutPrefix(r["comment"], x.in.Prefix); ours && r["dynamic"] != "true" && slices.Contains(names, n) {
			now = append(now, n)
		}
	}
	if !sorted && len(now) == len(names) { // повторяющиеся названия сначала разбирает человек
		x.out = append(x.out, Check{ID: "order", State: "bad", Key: "order", Args: map[string]any{"p": x.in.Prefix}, Change: mangle + ": " + strings.Join(now, ", ") + " → " + strings.Join(names, ", "),
			fix: func(ctx context.Context, c *Client) error {
				rows, err := c.Print(ctx, mangle, nil, ".id", "comment", "dynamic") // вместе с теми, что добавлены только что
				if err != nil {
					return err
				}
				var ours []string
				for _, q := range want {
					if r := x.find(rows, q.name); r != nil {
						ours = append(ours, r[".id"])
					}
				}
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
	get := func(name string) ([]Row, error) {
		return x.c.Print(ctx, routes, map[string]string{"comment": x.in.Prefix + name}, ".id", "comment", "gateway", "disabled", "routing-table", "dst-address", "distance", "blackhole")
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
	if len(def) == 1 && !on(def[0]) && held {
		x.out = append(x.out, Check{ID: "route", State: "warn", Key: "routeHeld", Args: map[string]any{"rule": x.in.Prefix + "health"}})
	} else if x.rules(routes, def, []rule{{name: "default", want: Row{"gateway": x.ip, "dst-address": "0.0.0.0/0", "routing-table": x.in.Table}}}, false) {
		x.ok("route", "routeOk", map[string]any{"table": x.in.Table, "ip": x.ip, "rule": full})
	}
	x.rules(routes, bh, []rule{{name: "bh", want: Row{"dst-address": "0.0.0.0/0", "distance": "254", "routing-table": x.in.Table, "blackhole": "yes"}}}, false)
	return nil
}

// probe сверяет пробу Netwatch, которая включает правило direct. Сами её не чиним: сценарии создаёт установка.
func (x *inspect) probe(watch []Row) {
	full := x.in.Prefix + "direct"
	row := x.find(watch, "direct")
	k := Check{ID: "watch", State: "warn", Key: "watch", Args: map[string]any{"rule": full}, Cmd: "setup"}
	if row != nil {
		bad := ""
		switch {
		case x.count(watch, "direct") > 1:
			bad = "x" + fmt.Sprint(x.count(watch, "direct"))
		case !on(row):
			bad = "disabled=yes"
		case strings.TrimSuffix(row["host"], "/32") != x.ip:
			bad = "host=" + row["host"]
		case strings.ReplaceAll(row["type"], "_", "-") != "http-get":
			bad = "type=" + row["type"]
		case row["port"] != "8081":
			bad = "port=" + row["port"]
		case !strings.Contains(row["up-script"], "disable [find comment=\""+full+"\"]"):
			bad = "up-script"
		case !strings.Contains(row["down-script"], "enable [find comment=\""+full+"\"]"):
			bad = "down-script"
		}
		if bad == "" {
			return
		}
		k.Key, k.Args["diff"] = "watchWrong", bad
	}
	if !x.turned { // автоотмена выключает и пробу
		x.out = append(x.out, k)
	}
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
	nrows, err := x.c.Print(ctx, nat, nil)
	if err != nil {
		return err
	}
	frows, err := x.c.Print(ctx, filter, nil)
	if err != nil {
		return err
	}
	watch, err := x.c.Print(ctx, "/tool/netwatch", nil)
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
	x.probe(watch)

	good = x.rules(nat, nrows, []rule{{name: "nat", want: Row{"src-address": x.ip, "chain": "srcnat", "action": "masquerade", "out-interface-list": "WAN"}}}, false)
	fw := []rule{{name: "no_wan", want: Row{"dst-address": x.ip, "chain": "forward", "action": "drop", "connection-state": "new", "in-interface-list": "WAN"}}}
	if list := x.r.AddressList; x.r.Mode == store.RouterBGP {
		fw = append(fw, rule{name: "bgp_stop", want: Row{"src-address": "!" + x.ip, "chain": "forward", "action": "drop", "out-interface-list": "WAN",
			"dst-address-list": list + bgpSuffix, "src-address-list": "!" + list + directSuffix}})
	}
	if x.vif != "" {
		fw = append(fw, rule{name: "icmp", want: Row{"in-interface": x.vif, "chain": "input", "action": "accept", "protocol": "icmp"}},
			rule{name: "out", want: Row{"in-interface": x.vif, "chain": "forward", "action": "accept", "out-interface-list": "WAN"}},
			rule{name: "api", want: Row{"in-interface": x.vif, "src-address": x.ip, "chain": "input", "action": "accept", "protocol": "tcp", "dst-port": "443,179"}})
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

// Fixed — чем кончилось исправление.
type Fixed struct {
	Checks  []Check  `json:"checks"`
	Done    []string `json:"done"`             // что сделано
	Failed  string   `json:"failed,omitempty"` // на чём остановились
	Error   string   `json:"error_text,omitempty"`
	Skipped []string `json:"skipped,omitempty"` // до чего не дошло
	// Stale — роутер с прошлой проверки изменился: ничего не тронуто, нужно новое согласие.
	Stale bool `json:"stale,omitempty"`
}

// Fix исправляет то, что человек увидел и одобрил. Проверка идёт заново; если хотя бы одна строка теперь
// обещает другое, не меняется ничего. Новых изменений сверх одобренных не бывает.
func (m *Manager) Fix(ctx context.Context, agreed map[string]string) (Fixed, error) {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	out := Fixed{Done: []string{}}
	c, list, err := m.check(ctx)
	if err != nil {
		return out, err
	}
	var todo []Check
	for _, k := range list {
		if want, ok := agreed[k.ID]; ok && k.fix != nil && want == k.Change {
			todo = append(todo, k)
		}
	}
	if len(todo) != len(agreed) {
		out.Checks, out.Stale = list, true
		return out, nil
	}
	// порядок правим последним: сначала недостающие правила
	if i := slices.IndexFunc(todo, func(k Check) bool { return k.ID == "order" }); i >= 0 {
		k := todo[i]
		todo = append(slices.Delete(todo, i, i+1), k)
	}
	for i, k := range todo {
		if err := k.fix(ctx, c); err != nil {
			out.Failed, out.Error = k.Change, err.Error()
			for _, rest := range todo[i+1:] {
				out.Skipped = append(out.Skipped, rest.Change)
			}
			m.logf("RouterOS: the fix stopped: %v", err)
			break
		}
		m.logf("RouterOS: fixed from the console: %s", strings.ReplaceAll(k.Change, "→", "->"))
		out.Done = append(out.Done, k.Change)
	}
	if _, now, err := m.check(ctx); err == nil {
		list = now
	} else if out.Failed == "" {
		return out, err
	}
	out.Checks = list
	return out, nil
}
