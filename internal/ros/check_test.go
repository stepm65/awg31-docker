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
	mk := func(name string, kv ...string) map[string]string {
		r := map[string]string{"comment": name, "chain": "prerouting"}
		for i := 0; i < len(kv); i += 2 {
			r[kv[i]] = kv[i+1]
		}
		return r
	}
	add("/ip/firewall/mangle",
		map[string]string{"comment": "special dummy rule", "chain": "prerouting", "action": "passthrough", "dynamic": "true"},
		mk(p+"accept_veth", "action", "accept", "in-interface", "veth-x"), mk(p+"accept_container", "action", "accept", "src-address", "192.168.253.2"),
		mk(p+"mark_conn", "action", "mark-connection", "dst-address-list", l, "new-connection-mark", t),
		mk(p+"mark_dev", "action", "mark-connection", "src-address-list", l+"-dev", "new-connection-mark", t),
		mk(p+"mark_all", "action", "mark-connection", "src-address-list", l+"-all", "new-connection-mark", t, "in-interface-list", "LAN"),
		mk(p+"back", "action", "accept", "connection-mark", t, "in-interface-list", "WAN"),
		mk(p+"hold", "action", "mark-routing", "connection-mark", t, "new-routing-mark", t, "src-address-list", l+"-hold"),
		mk(p+"direct", "action", "accept", "connection-mark", t, "src-address-list", l+"-direct", "disabled", "true"),
		mk(p+"route", "action", "mark-routing", "connection-mark", t, "new-routing-mark", t),
		mk(p+"printer", "action", "accept", "disabled", "true"))
	add("/ip/firewall/nat", mk(p+"nat", "chain", "srcnat", "src-address", "192.168.253.2"))
	add("/ip/firewall/filter", mk(p+"no_wan", "dst-address", "192.168.253.2"), mk(p+"icmp", "in-interface", "veth-x"), mk(p+"out", "in-interface", "veth-x"),
		mk(p+"api", "in-interface", "veth-x", "src-address", "192.168.253.2"), mk("defconf: fasttrack", "action", "fasttrack-connection", "connection-mark", "no-mark"))
	add("/ip/route", mk(p+"default", "gateway", "192.168.253.2"), mk(p+"bh"))
	add("/tool/netwatch", mk(p+"health", "disabled", "true"), mk(p+"direct", "status", "up"))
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
		// человек видел другое изменение: строка не исправляется
		old := agreed["/ip/route default"]
		agreed["/ip/route default"] = "gateway: other"
		l, n, err := m.Fix(ctx, agreed)
		if err != nil || n != len(agreed)-1 || keys(l, "bad") != "ruleWrong:default" {
			t.Fatalf("исправлено %d из %d: %s %v", n, len(agreed), keys(l, "bad"), err)
		}
		if l, _, err = m.Fix(ctx, map[string]string{"/ip/route default": old}); err != nil || keys(l, "bad") != "" || keys(l, "warn") != "above fasttrack" {
			t.Fatalf("после исправления: %s / %s %v", keys(l, "bad"), keys(l, "warn"), err)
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
		if l, _, err = m.Fix(ctx, map[string]string{"order": l[0].Change}); err != nil || keys(l, "bad") != "" {
			t.Fatalf("порядок после исправления: %s %v", keys(l, "bad"), err)
		}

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
