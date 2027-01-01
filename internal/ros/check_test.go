package ros

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"awg31/internal/store"
)

// good — роутер, каким его оставляет router-setup.rsc с именами in.
func good(f *fakeROS, in store.Install) {
	p, t, l := in.Prefix, in.Table, in.List
	n := 0
	add := func(path string, rows ...map[string]string) {
		for _, r := range rows {
			n++
			r[".id"] = "*A" + strings.Repeat("0", 2-len(itoa(n))) + itoa(n)
			f.tables[path] = append(f.tables[path], r)
		}
	}
	mk := func(name, chain, action string, kv ...string) map[string]string {
		r := map[string]string{"comment": name, "chain": chain, "action": action, "disabled": "false", "log": "false"}
		for i := 0; i < len(kv); i += 2 {
			r[kv[i]] = kv[i+1]
		}
		return r
	}
	conn := func(name string, kv ...string) map[string]string {
		return mk(name, "prerouting", "mark-connection", append([]string{"connection-mark", "no-mark", "connection-state", "new", "dst-address-type", "!local", "dst-address-list", "!" + localList, "new-connection-mark", t, "passthrough", "true"}, kv...)...)
	}
	route := func(name string, kv ...string) map[string]string {
		return mk(name, "prerouting", "mark-routing", append([]string{"connection-mark", t, "new-routing-mark", t, "passthrough", "false"}, kv...)...)
	}
	add(mangle,
		map[string]string{"comment": "special dummy rule", "chain": "prerouting", "action": "passthrough", "dynamic": "true"},
		mk(p+"accept_veth", "prerouting", "accept", "in-interface", "veth-x"), mk(p+"accept_container", "prerouting", "accept", "src-address", "192.168.253.2"),
		conn(p+"mark_conn", "dst-address-list", l), conn(p+"mark_dev", "src-address-list", l+"-dev"), conn(p+"mark_all", "src-address-list", l+"-all", "in-interface-list", "LAN"),
		mk(p+"back", "prerouting", "accept", "connection-mark", t, "in-interface-list", "WAN"),
		route(p+"hold", "src-address-list", l+"-hold"),
		mk(p+"direct", "prerouting", "accept", "connection-mark", t, "src-address-list", l+"-direct", "disabled", "true"),
		route(p+"route"),
		mk(p+"printer", "prerouting", "accept", "disabled", "true"))
	add(nat, mk(p+"nat", "srcnat", "masquerade", "src-address", "192.168.253.2", "out-interface-list", "WAN"))
	add(filter, mk(p+"no_wan", "forward", "drop", "dst-address", "192.168.253.2", "connection-state", "new", "in-interface-list", "WAN"),
		mk(p+"bgp_stop", "forward", "drop", "src-address", "!192.168.253.2", "out-interface-list", "WAN", "dst-address-list", l+"-bgp", "src-address-list", "!"+l+"-direct"),
		mk(p+"icmp", "input", "accept", "in-interface", "veth-x", "protocol", "icmp"), mk(p+"out", "forward", "accept", "in-interface", "veth-x", "out-interface-list", "WAN"),
		mk(p+"api", "input", "accept", "in-interface", "veth-x", "src-address", "192.168.253.2", "protocol", "tcp", "dst-port", "443,179"),
		mk("defconf: fasttrack", "forward", "fasttrack-connection", "connection-mark", "no-mark"))
	add(routes, map[string]string{"comment": p + "default", "gateway": "192.168.253.2", "dst-address": "0.0.0.0/0", "routing-table": t, "distance": "1"},
		map[string]string{"comment": p + "bh", "dst-address": "0.0.0.0/0", "routing-table": t, "distance": "254", "blackhole": ""})
	add("/tool/netwatch", map[string]string{"comment": p + "health", "disabled": "true"},
		map[string]string{"comment": p + "direct", "status": "up", "type": "http-get", "host": "192.168.253.2", "port": "8081",
			"up-script": `/ip/firewall/mangle/disable [find comment="` + p + `direct"]`, "down-script": `/ip/firewall/mangle/enable [find comment="` + p + `direct"]`})
	add("/interface/veth", map[string]string{"name": "veth-x", "address": "192.168.253.2/30"})
	add("/interface/list/member", map[string]string{"list": "WAN", "interface": "ether1"}, map[string]string{"list": "LAN", "interface": "bridge"})
	for _, a := range privateNets {
		add("/ip/firewall/address-list", map[string]string{"list": localList, "address": a})
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + itoa(n%10)
}

func keys(list []Check, state string) string {
	var out []string
	for _, k := range list {
		if k.State == state {
			what, _ := k.Args["what"].(string)
			out = append(out, strings.TrimSuffix(k.Key+":"+what, ":"))
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func TestCheckAndFix(t *testing.T) {
	for _, in := range []store.Install{{Name: "awg31", List: "awg31", Prefix: "awg31_", Table: "awg31"}, {Name: "vpn", List: "vpn-sites", Prefix: "office: ", Table: "tunnel"}} {
		f := newFakeROS()
		m, st := syncEnv(t, f, "DIRECT example.org\n")
		_ = st.Update(func(s *store.State) error {
			r := s.RouterSettings()
			r.AddressList = in.List
			s.Router = &r
			return nil
		})
		m.Install = in
		good(f, in)
		ctx := context.Background()
		check := func() []Check {
			t.Helper()
			l, err := m.Check(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return l
		}
		if l := check(); keys(l, "bad")+keys(l, "warn") != "" {
			t.Fatalf("%s: исправный роутер: %+v", in.Prefix, l)
		}
		row := func(path, name string) map[string]string {
			f.mu.Lock()
			defer f.mu.Unlock()
			for _, r := range f.tables[path] {
				if r["comment"] == name {
					return r
				}
			}
			return nil
		}
		drop := func(path, name string) {
			f.tables[path] = slices.DeleteFunc(f.tables[path], func(r map[string]string) bool { return r["comment"] == name })
		}
		p := in.Prefix
		printer := maps.Clone(row(mangle, p+"printer"))

		// ломаем всё сразу
		row(mangle, p+"mark_conn")["disabled"] = "true"
		row(mangle, p+"accept_veth")["in-interface"] = "veth-old"
		drop(mangle, p+"mark_dev")
		drop(routes, p+"bh")
		row(routes, p+"default")["gateway"] = "192.168.253.9"
		drop(nat, p+"nat")
		drop(filter, p+"out")
		f.tables[mangle] = append([]map[string]string{{".id": "*F1", "comment": "office-vpn", "chain": "prerouting", "action": "accept"}}, f.tables[mangle]...)
		row(filter, "defconf: fasttrack")["connection-mark"] = ""
		f.tables["/ip/firewall/address-list"] = f.tables["/ip/firewall/address-list"][1:]
		l := check()
		if got := keys(l, "bad"); got != "local ruleGone:bh ruleGone:mark_dev ruleGone:nat ruleGone:out ruleOff:mark_conn ruleWrong:accept_veth ruleWrong:default" {
			t.Fatalf("ошибки: %s", got)
		}
		if got := keys(l, "warn"); got != "above fasttrack" {
			t.Fatalf("замечания: %s", got)
		}
		agreed := map[string]string{}
		for _, k := range l {
			if k.State == "warn" && (k.Change != "" || k.fix != nil) {
				t.Fatalf("чужое правило само не меняется: %+v", k)
			}
			if k.Change != "" {
				agreed[k.ID] = k.Change
			}
		}
		// выключенное правило, у которого поменяли ещё и действие: видны оба изменения
		if c := agreed[mangle+" mark_conn"]; !strings.HasSuffix(c, "mark_conn: disabled: yes → no") {
			t.Fatalf("изменение: %q", c)
		}
		// роутер изменился после проверки: не тронуто ничего
		before := f.dump()
		row(mangle, p+"mark_conn")["action"] = "accept"
		x, err := m.Fix(ctx, agreed)
		if err != nil || !x.Stale || len(x.Done) != 0 {
			t.Fatalf("план устарел: %+v %v", x, err)
		}
		row(mangle, p+"mark_conn")["action"] = "mark-connection"
		if f.dump() != before {
			t.Fatal("роутер изменился без согласия")
		}
		// сбой посередине: видно, что сделано и до чего не дошло
		f.refuse = nat
		if x, err = m.Fix(ctx, agreed); err != nil || x.Failed != agreed[nat+" nat"] || x.Error == "" || len(x.Done) == 0 || len(x.Skipped) == 0 || len(x.Done)+len(x.Skipped)+1 != len(agreed) || x.Checks == nil {
			t.Fatalf("частичный отказ: %+v %v", x, err)
		}
		f.refuse = ""
		for _, c := range x.Done {
			maps.DeleteFunc(agreed, func(_, v string) bool { return v == c })
		}
		if x, err = m.Fix(ctx, agreed); err != nil || x.Stale || len(x.Done) != len(agreed) || keys(x.Checks, "bad") != "" || keys(x.Checks, "warn") != "above fasttrack" {
			t.Fatalf("после исправления: %+v %v", x, err)
		}
		if !maps.Equal(row(mangle, p+"printer"), printer) || row(filter, "defconf: fasttrack")["connection-mark"] != "" || row(mangle, "office-vpn")["disabled"] != "" {
			t.Fatal("чужое правило изменилось")
		}
		if r := row(mangle, p+"mark_dev"); r["src-address-list"] != in.List+"-dev" || r["new-connection-mark"] != in.Table || r["dst-address-list"] != "!awg31-local" {
			t.Fatalf("новое правило: %v", r)
		}
		if f.tables[filter][0]["comment"] != p+"out" {
			t.Fatalf("разрешение должно стоять выше запретов: %v", f.tables[filter][0])
		}

		// порядок
		if err := (func() error {
			c, _ := m.NewClient(connOf(st.Snapshot().RouterSettings()))
			return c.Move(ctx, mangle, row(mangle, p+"route")[".id"], row(mangle, p+"mark_conn")[".id"])
		})(); err != nil {
			t.Fatal(err)
		}
		l = check()
		if keys(l, "bad") != "order" {
			t.Fatalf("порядок: %s", keys(l, "bad"))
		}
		if want := "accept_veth, accept_container, route, mark_conn, mark_dev, mark_all, back, hold, direct → accept_veth, accept_container, mark_conn, mark_dev, mark_all, back, hold, direct, route"; !strings.HasSuffix(l[0].Change, want) {
			t.Fatalf("порядок в плане: %s", l[0].Change)
		}
		if x, err = m.Fix(ctx, map[string]string{"order": l[0].Change}); err != nil || keys(x.Checks, "bad") != "" {
			t.Fatalf("порядок после исправления: %+v %v", x, err)
		}

		// каждое значимое поле: отличие видно, а исправляется только то, что не мог поменять человек
		for _, c := range []struct{ path, name, field, value, bad, warn string }{
			{filter, "no_wan", "action", "accept", "ruleWrong:no_wan", ""},
			{filter, "no_wan", "chain", "input", "ruleWrong:no_wan", ""},
			{filter, "no_wan", "in-interface-list", "LAN", "", "ruleCustom"},
			{filter, "no_wan", "src-address", "1.2.3.4", "", "ruleCustom"},
			{filter, "api", "dst-port", "443", "", "ruleCustom"},
			{mangle, "mark_conn", "action", "accept", "ruleWrong:mark_conn", ""},
			{mangle, "mark_conn", "chain", "forward", "ruleWrong:mark_conn", ""},
			{mangle, "mark_conn", "in-interface-list", "my", "", ""},
			{mangle, "mark_all", "in-interface-list", "", "", "ruleCustom"},
			{mangle, "route", "passthrough", "true", "ruleWrong:route", ""},
			{mangle, "back", "in-interface-list", "ISP", "", "ruleCustom"},
			{mangle, "direct", "src-address-list", "x", "ruleWrong:direct", ""},
			{nat, "nat", "action", "accept", "ruleWrong:nat", ""},
			{nat, "nat", "out-interface-list", "ISP", "", "ruleCustom"},
			{routes, "default", "routing-table", "main", "ruleWrong:default", ""},
			{routes, "default", "dst-address", "10.0.0.0/8", "ruleWrong:default", ""},
			{routes, "bh", "routing-table", "main", "ruleWrong:bh", ""},
			{routes, "bh", "blackhole", "false", "", "ruleCustom"},
			{routes, "bh", "distance", "1", "", "ruleCustom"},
			{"/tool/netwatch", "direct", "disabled", "true", "", "watchWrong"},
			{"/tool/netwatch", "direct", "host", "10.0.0.1", "", "watchWrong"},
			{"/tool/netwatch", "direct", "down-script", "", "", "watchWrong"},
		} {
			rw := row(c.path, p+c.name)
			old, had := rw[c.field]
			rw[c.field] = c.value
			l = check()
			bad, warn := keys(l, "bad"), strings.Trim(strings.ReplaceAll(keys(l, "warn"), "above fasttrack", ""), " ")
			if bad != c.bad || warn != c.warn {
				t.Errorf("%s %s %s=%s: ошибки %q, замечания %q", c.path, c.name, c.field, c.value, bad, warn)
			}
			for _, k := range l {
				if k.State == "warn" && k.fix != nil {
					t.Errorf("%s: чужая правка исправилась бы сама", k.ID)
				}
			}
			if rw[c.field] = old; !had {
				delete(rw, c.field)
			}
		}
		// два правила с одним названием: выбирает человек
		twin := maps.Clone(row(mangle, p+"mark_conn"))
		twin[".id"], twin["action"] = "*FE", "accept"
		f.tables[mangle] = append(f.tables[mangle], twin)
		if l = check(); keys(l, "bad") != "ruleDup" || l[0].fix != nil || l[0].Cmd == "" {
			t.Fatalf("повтор: %+v", l)
		}
		f.tables[mangle] = f.tables[mangle][:len(f.tables[mangle])-1]

		// проба health сама выключила маршрут: это не поломка
		row("/tool/netwatch", p+"health")["disabled"], row("/tool/netwatch", p+"health")["status"] = "", "down"
		row(routes, p+"default")["disabled"] = "true"
		if l = check(); keys(l, "bad") != "" || !strings.Contains(keys(l, "warn"), "routeHeld") {
			t.Fatalf("маршрут выключен пробой: %s / %s", keys(l, "bad"), keys(l, "warn"))
		}
		row("/tool/netwatch", p+"health")["disabled"], row(routes, p+"default")["disabled"] = "true", ""

		// автоотмена: одна строка с командой, включать правила по одному не предлагаем
		f.tables["/system/script"] = []map[string]string{{"name": "awg31-rules-on"}}
		for _, r := range f.tables[mangle] {
			r["disabled"] = "true"
		}
		if l = check(); keys(l, "bad") != "undone" || slices.ContainsFunc(l, func(k Check) bool { return k.fix != nil }) {
			t.Fatalf("автоотмена: %+v", l)
		}

		// все правила меток пропали: чем ограничены источники, спросить не у кого
		f.tables["/system/script"] = nil
		f.tables[mangle] = slices.DeleteFunc(f.tables[mangle], func(r map[string]string) bool {
			return strings.HasPrefix(r["comment"], p) && !strings.Contains(r["comment"], "accept")
		})
		for _, k := range check() {
			if k.Key == "ruleGone" && k.Args["what"] != "back" && (k.fix != nil || k.Cmd != "setup") {
				t.Fatalf("правило вышло бы шире прежнего: %+v", k)
			}
		}

		// другое начало названий: наших правил не видно, чинить нечего
		m.Install.Prefix = "other_"
		if l = check(); len(l) != 1 || l[0].Key != "none" || l[0].fix != nil || l[0].Args["p"] != "other_" {
			t.Fatalf("имена неизвестны: %+v", l)
		}
	}
}

func TestDownLists(t *testing.T) {
	f := newFakeROS()
	m, st := syncEnv(t, f, "DIRECT example.org\n")
	in := func(list string) string {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []string
		for _, r := range f.tables["/ip/firewall/address-list"] {
			if r["list"] == list {
				out = append(out, r["address"])
			}
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	set := func(d *store.VPNDown) {
		t.Helper()
		_ = st.Update(func(s *store.State) error {
			s.Devices = []store.Device{{ID: "tv", Name: "TV", Addr: "192.168.88.20"}, {ID: "pc", Name: "PC", Addr: "192.168.88.30"}}
			s.VPNDown = d
			return nil
		})
		if _, err := m.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []struct {
		d            *store.VPNDown
		direct, hold string
	}{
		{nil, "", ""},
		{&store.VPNDown{Except: []string{"tv", "gone"}}, "192.168.88.20", ""},
		{&store.VPNDown{Direct: true}, "0.0.0.0/1 128.0.0.0/1", ""},
		{&store.VPNDown{Direct: true, Except: []string{"pc"}}, "0.0.0.0/1 128.0.0.0/1", "192.168.88.30"},
		{&store.VPNDown{}, "", ""},
	} {
		if set(x.d); in("awg31-direct") != x.direct || in("awg31-hold") != x.hold {
			t.Fatalf("%+v: напрямую %q, блокировать %q", x.d, in("awg31-direct"), in("awg31-hold"))
		}
	}
	if m.Status().Marks.Down {
		t.Fatal("правил на роутере нет")
	}
	good(f, store.NewInstall("", "", "", ""))
	if set(nil); !m.Status().Marks.Down {
		t.Fatalf("правила есть: %+v", m.Status().Marks)
	}
}
