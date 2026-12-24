package policy

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"awg31/internal/store"
)

func TestExplain(t *testing.T) {
	e, r, ft, st := env(t, "DIRECT 203.0.113.0/24 src=@pc port=443\nPROXY video.example src=@pc\nPROXY@awg0 203.0.113.0/24\nPROXY@gone 192.0.2.0/24\nDROP ads.example\n", "direct")
	pt := &primTunnels{fakeTunnels: ft, primary: "awg0"}
	e.Tunnels = pt
	_ = st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "pc", Name: "PC", Addr: "192.168.51.150"}}
		return nil
	})
	if err := e.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := e.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	pc, tv := netip.MustParseAddr("192.168.51.150"), netip.MustParseAddr("192.168.51.10")
	learnt := netip.MustParseAddr("9.9.9.9")
	e.LearnScoped("www.video.example", []netip.Addr{learnt}, time.Hour)
	before := len(r.batches)
	last := func(s []Step) Step { return s[len(s)-1] }
	hit := func(s []Step) Step {
		for _, x := range s {
			if x.Hit {
				return x
			}
		}
		return Step{}
	}
	for _, c := range []struct {
		q          string
		src        netip.Addr
		port       uint16
		kind, exit string
		name       string
		line       int
	}{
		{"203.0.113.7", pc, 443, "scope", "direct", "", 1},
		{"203.0.113.7", pc, 80, "general", "tunnel", "awg0", 3},
		{"203.0.113.7", tv, 443, "general", "tunnel", "awg0", 3},
		{"www.video.example", pc, 443, "scope", "tunnel", "awg0", 2},
		{"9.9.9.9", pc, 443, "learned", "tunnel", "awg0", 2},
		{"9.9.9.9", tv, 443, "default", "direct", "", 0},
		{"x.ads.example", tv, 443, "general", "drop", "", 5},
		{"192.0.2.1", tv, 443, "general", "blocked", "gone", 4},
		{"other.example", netip.Addr{}, 443, "default", "direct", "", 0},
	} {
		res, steps, x := e.Explain(c.q, c.src, "tcp", c.port)
		h := hit(steps)
		if h.Kind != c.kind || h.Line != c.line || x.Kind != c.exit || x.Name != c.name {
			t.Errorf("%s от %v:%d: шаги %+v, выход %+v", c.q, c.src, c.port, steps, x)
		}
		// разбор обязан совпадать с тем, что отвечает «Проверка» и считает мониторинг
		if want := e.TestFor(c.q, c.src, "tcp", c.port); res != want || h.Line != want.Line || (h.By != want.By && want.By != "default") {
			t.Errorf("%s: разбор %+v / %+v расходится с TestFor %+v", c.q, res, h, want)
		}
	}
	if len(r.batches) != before {
		t.Fatal("разбор не должен трогать маршруты")
	}
	// основного туннеля нет: PROXY без имени не выпускает kill switch
	pt.primary = ""
	if _, _, x := e.Explain("video.example", pc, "tcp", 443); x.Kind != "blocked" || !x.Primary {
		t.Fatalf("%+v", x)
	}
	// правила выключены: всё идёт в основной туннель
	pt.primary = "awg0"
	p := st.Snapshot().PolicySettings()
	p.Enabled = false
	_ = st.Update(func(s *store.State) error { s.Policy = &p; return nil })
	_ = e.Reload()
	if res, steps, x := e.Explain("other.example", pc, "tcp", 443); last(steps).Kind != "off" || x.Kind != "tunnel" || x.Name != "awg0" || res.Action != Proxy {
		t.Fatalf("%+v %+v %+v", res, steps, x)
	}
}
