package ros

import (
	"context"
	"strings"
	"testing"

	"awg31/internal/policy"
	"awg31/internal/store"
	"awg31/internal/tunnel"
)

// syncEnv — роутер в памяти, правила rules и подключённая интеграция.
func syncEnv(t *testing.T, f *fakeROS, rules string) (*Manager, *store.Store) {
	t.Helper()
	srv, pin := tlsServer(t, f)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := store.DefaultPolicy()
	p.Enabled, p.Rules = true, rules
	r := store.DefaultRouter()
	r.Mode, r.URL, r.Pass, r.PinSHA256 = store.RouterAddressList, srv.URL, "secret", pin
	_ = st.Update(func(s *store.State) error { s.Policy, s.Router = &p, &r; return nil })
	tun := rosTunnels{tunnel.Options{AutoRoute: true, LanIface: "eth0", KillSwitch: true}}
	eng := &policy.Engine{Store: st, Tunnels: fakePolTunnels{tun.o}}
	_ = eng.Reload()
	return &Manager{Store: st, Policy: eng, Tunnels: tun, Runner: rosRunner{}}, st
}

func TestSourceListsAndRules(t *testing.T) {
	f := newFakeROS()
	m, st := syncEnv(t, f, "DIRECT example.org\n")
	set := func(scenario string, devs ...store.Device) {
		t.Helper()
		_ = st.Update(func(s *store.State) error {
			s.Devices = devs
			p := s.PolicySettings()
			p.Scenario = scenario
			s.Policy = &p
			return nil
		})
		m.Policy.Refresh()
		if _, err := m.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	in := func(list string) string {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []string
		for _, r := range f.tables["/ip/firewall/address-list"] {
			if r["list"] == list {
				out = append(out, r["address"])
			}
		}
		return strings.Join(out, " ")
	}
	f.tables["/ip/firewall/address-list"] = append(f.tables["/ip/firewall/address-list"], map[string]string{".id": "*F1", "list": "awg31-dev", "address": "192.168.88.99", "comment": "mine"})
	set("", store.Device{ID: "d1", Name: "PC", Addr: "192.168.88.20", Mode: "vpn@LV"}, store.Device{ID: "d2", Name: "TV", Addr: "192.168.88.45", Mode: "direct"}, store.Device{ID: "d3", Name: "Old", Addr: "192.168.88.46"})
	if in("awg31-dev") != "192.168.88.99 192.168.88.20" || in("awg31-all") != "" {
		t.Fatalf("устройства: %q, вся сеть: %q", in("awg31-dev"), in("awg31-all"))
	}
	if k := m.Status().Marks; k == nil || k.Dev || k.All || k.Whole {
		t.Fatalf("правил на роутере ещё нет: %+v", k)
	}
	mark := func(src, dst, iface string) map[string]string {
		return map[string]string{"action": "mark-connection", "src-address-list": src, "dst-address-list": dst, "in-interface-list": iface}
	}
	f.mu.Lock()
	f.tables["/ip/firewall/mangle"] = []map[string]string{mark("", "awg31", ""), mark("awg31-dev", "!awg31-local", ""), mark("awg31-all", "!awg31-local", "LAN")}
	f.mu.Unlock()
	set("ru")
	if in("awg31-all") != "0.0.0.0/1 128.0.0.0/1" && in("awg31-all") != "128.0.0.0/1 0.0.0.0/1" {
		t.Fatalf("вся сеть: %q", in("awg31-all"))
	}
	if k := m.Status().Marks; !k.Dev || !k.All || k.Whole || k.Empty != "LAN" {
		t.Fatalf("правила: %+v", k)
	}
	f.mu.Lock()
	f.tables["/interface/list/member"] = []map[string]string{{"list": "LAN", "interface": "bridge"}}
	f.mu.Unlock()
	set("pick")
	if in("awg31-all") != "" || in("awg31-dev") != "192.168.88.99" || m.Status().Marks.Empty != "" {
		t.Fatalf("после «только выбранное»: %q %q %+v", in("awg31-all"), in("awg31-dev"), m.Status().Marks)
	}
	// интеграцию выключили: свои записи убраны, чужая осталась
	set("all")
	_ = st.Update(func(s *store.State) error {
		r := s.RouterSettings()
		r.Mode = store.RouterOff
		s.Router = &r
		return nil
	})
	if _, err := m.Sync(context.Background()); err != nil || in("awg31-all") != "" || in("awg31-dev") != "192.168.88.99" {
		t.Fatalf("выключение: %v %q %q", err, in("awg31-all"), in("awg31-dev"))
	}
}
