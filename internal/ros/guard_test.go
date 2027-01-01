package ros

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"awg31/internal/store"
)

func listOf(f *fakeROS, list string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.tables["/ip/firewall/address-list"] {
		if r["list"] == list {
			out = append(out, r["address"])
		}
	}
	slices.Sort(out)
	return out
}

func announced(m *Manager) int {
	m.bgp.mu.Lock()
	defer m.bgp.mu.Unlock()
	return len(m.bgp.desired)
}

func TestWithout(t *testing.T) {
	ex := []netip.Prefix{netip.MustParsePrefix("192.168.88.20/32"), netip.MustParsePrefix("10.1.0.0/16"), netip.MustParsePrefix("192.168.88.0/30")}
	in := func(a string) bool {
		return slices.ContainsFunc(without(ex), func(p netip.Prefix) bool { return p.Contains(netip.MustParseAddr(a)) })
	}
	for a, want := range map[string]bool{"192.168.88.20": false, "192.168.88.19": true, "192.168.88.21": true, "10.1.2.3": false, "10.2.0.1": true, "192.168.88.3": false, "192.168.88.4": true, "0.0.0.1": true, "255.255.255.255": true} {
		if in(a) != want {
			t.Errorf("%s: %v", a, !want)
		}
	}
	if n := len(without(ex)); n > 70 {
		t.Errorf("слишком много сетей: %d", n)
	}
}

// Режим BGP: копия анонсов лежит на роутере, пока там есть правило, и уходит вместе с режимом.
func TestBGPGuard(t *testing.T) {
	f := newFakeROS()
	m, st := syncEnv(t, f, "PROXY 203.0.113.0/24\nPROXY 198.51.100.7\n")
	defer m.bgp.Close()
	in := store.NewInstall("", "", "", "")
	good(f, in)
	m.Install = in
	ctx := context.Background()
	router := func(fn func(r *store.Router)) {
		_ = st.Update(func(s *store.State) error { r := s.RouterSettings(); fn(&r); s.Router = &r; return nil })
	}
	down := func(direct bool, except ...string) {
		_ = st.Update(func(s *store.State) error { s.VPNDown = &store.VPNDown{Direct: direct, Except: except}; return nil })
	}
	sync := func() {
		t.Helper()
		if _, err := m.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "d1", Name: "TV", Addr: "192.168.88.20"}, {ID: "d2", Name: "PC", Addr: "192.168.88.21"}}
		return nil
	})
	router(func(r *store.Router) { r.Mode, r.BGPPeer = store.RouterBGP, "127.0.0.1" })
	sync()
	if got := strings.Join(listOf(f, "awg31-bgp"), " "); got != "198.51.100.7 203.0.113.0/24" || len(listOf(f, "awg31")) != 0 || m.Status().Guard != 2 || !m.Status().Marks.Stop {
		t.Fatalf("копия: %q, %+v", got, m.Status())
	}
	fate := func(id string) Fate {
		d, _ := st.Snapshot().DeviceByID(id)
		p, _ := d.Prefix()
		return m.Fate(ctx, p)
	}
	// туннелей нет: при «блокировать» анонсы остаются, контейнер сам ничего не выпустит
	m.sawAlive(false)
	m.sawAlive(false)
	if announced(m) != 2 {
		t.Fatal("блокировать: анонсы должны остаться")
	}
	down(false, "d1")
	if k := fate("d1"); k.State != "wait" || !k.Direct || !k.Except {
		t.Fatalf("до синхронизации: %+v", k)
	}
	sync()
	if announced(m) != 0 || strings.Join(listOf(f, "awg31-direct"), " ") != "192.168.88.20" {
		t.Fatalf("исключение: анонсов %d, %v", announced(m), listOf(f, "awg31-direct"))
	}
	if k := fate("d1"); k.State != "ok" || k.Listed != "awg31-direct" {
		t.Fatalf("дошло: %+v", k)
	}
	if k := fate("d2"); k.State != "ok" || k.Direct || k.Except || k.Listed != "" {
		t.Fatalf("соседнее устройство: %+v", k)
	}
	m.sawAlive(true)
	if announced(m) != 2 {
		t.Fatal("туннель вернулся: анонсы нужны сразу")
	}
	// напрямую всем, кроме одного: правило смотрит только в -direct, поэтому этого адреса там быть не должно
	down(true, "d1")
	sync()
	if a, b := fate("d1"), fate("d2"); a.State != "ok" || a.Direct || b.State != "ok" || !b.Direct {
		t.Fatalf("наоборот: %+v %+v", a, b)
	}
	// правила нет: копию не держим, а анонсы при исключениях не снимаем — остановить остальных нечем
	f.mu.Lock()
	kept := f.tables[filter]
	f.tables[filter] = slices.DeleteFunc(slices.Clone(kept), func(r map[string]string) bool { return r["comment"] == "awg31_bgp_stop" })
	f.mu.Unlock()
	sync()
	m.sawAlive(false)
	m.sawAlive(false)
	if announced(m) != 2 || len(listOf(f, "awg31-bgp")) != 0 || m.Status().Marks.Stop {
		t.Fatalf("без правила: анонсов %d, копия %v", announced(m), listOf(f, "awg31-bgp"))
	}
	if k := fate("d1"); k.State != "rule" || !k.Leak {
		t.Fatalf("без правила: %+v", k)
	}
	if l, err := m.Check(ctx); err != nil || !strings.Contains(keys(l, "bad"), "ruleGone:bgp_stop") {
		t.Fatalf("проверка: %v %+v", err, l)
	}
	down(true)
	sync()
	if announced(m) != 0 {
		t.Fatal("напрямую всем: правило не нужно")
	}
	// обратно в Address-List
	f.mu.Lock()
	f.tables[filter] = kept
	f.mu.Unlock()
	sync()
	router(func(r *store.Router) { r.Mode = store.RouterAddressList })
	sync()
	if len(listOf(f, "awg31-bgp")) != 0 || len(listOf(f, "awg31")) != 2 {
		t.Fatalf("смена режима: %v %v", listOf(f, "awg31-bgp"), listOf(f, "awg31"))
	}
	router(func(r *store.Router) { r.Pass = "" })
	if k := fate("d1"); k.State != "off" || k.Leak {
		t.Fatalf("не подключена: %+v", k)
	}
	if k := m.Fate(ctx, netip.MustParsePrefix("fd00::5/128")); k.State != "v6" {
		t.Fatalf("IPv6: %+v", k)
	}
}
