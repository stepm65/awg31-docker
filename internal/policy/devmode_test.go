package policy

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"awg31/internal/store"
)

func setDevices(t *testing.T, e *Engine, st *store.Store, devs ...store.Device) {
	t.Helper()
	list, err := store.NormalizeDevices(devs)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Update(func(s *store.State) error { s.Devices = list; return nil })
	e.Refresh()
}

func TestDeviceModes(t *testing.T) {
	e, r, ft, st := env(t, "DROP 192.0.2.0/24\nPROXY 203.0.113.0/24 src=192.168.88.20\n", "direct")
	ft.tables["awg1"] = 111
	pt := &primTunnels{fakeTunnels: ft, primary: "awg0"}
	e.Tunnels = pt
	setDevices(t, e, st,
		store.Device{Name: "Laptop", Addr: "192.168.88.20", Mode: "vpn@awg1"},
		store.Device{Name: "Phone", Addr: "192.168.88.31", Mode: "vpn"},
		store.Device{Name: "Net", Addr: "192.168.88.16/28", Mode: "direct"},
		store.Device{Name: "TV", Addr: "192.168.88.45"})
	ctx := context.Background()
	if err := e.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	b := strings.Join(r.batches, "\n")
	for _, want := range []string{
		"route replace table 340 default dev awg1",
		"route replace table 341 default dev awg0",
		"route replace table 342 default via 192.168.253.1 dev eth0",
		"route replace table 340 throw 192.168.253.0/30",
		"rule add priority 160 from 192.168.88.20/32 iif eth0 lookup 340",
		"rule add priority 160 from 192.168.88.31/32 iif eth0 lookup 341",
		"rule add priority 164 from 192.168.88.16/28 iif eth0 lookup 342", // сеть — после отдельного адреса
	} {
		if !strings.Contains(b, want) {
			t.Fatalf("нет «%s»:\n%s", want, b)
		}
	}
	at := func(src, dst string) string {
		v := e.Classify(netip.MustParseAddr(src), netip.MustParseAddr(dst), "tcp", 443)
		return string(v.Action) + "@" + v.Target + " " + v.By
	}
	for _, x := range [][3]string{
		{"192.168.88.20", "8.8.8.8", "PROXY@awg1 device"},
		{"192.168.88.20", "192.0.2.1", "PROXY@awg1 device"}, // режим сильнее правил
		{"192.168.88.17", "8.8.8.8", "DIRECT@ device"},
		{"192.168.88.45", "8.8.8.8", "DIRECT@ default"},
		{"192.168.88.45", "192.0.2.1", "DROP@ cidr:192.0.2.0/24"},
	} {
		if got := at(x[0], x[1]); got != x[2] {
			t.Errorf("%s -> %s: %s, ожидалось %s", x[0], x[1], got, x[2])
		}
	}
	res, steps, exit := e.Explain("www.example.org", netip.MustParseAddr("192.168.88.20"), "tcp", 443)
	if res.By != ByDevice || steps[len(steps)-1].Kind != "device" || exit.Name != "awg1" {
		t.Fatalf("разбор: %+v %+v %+v", res, steps, exit)
	}
	if got := e.DeviceAddrs(); len(got) != 2 {
		t.Fatalf("на роутер уходят только устройства через VPN: %v", got)
	}

	// туннель опущен: kill switch не выпускает устройство мимо VPN
	delete(ft.tables, "awg1")
	r.batches = nil
	_ = e.Apply(ctx)
	if b = strings.Join(r.batches, "\n"); !strings.Contains(b, "route replace table 340 blackhole default") {
		t.Fatalf("без туннеля:\n%s", b)
	}

	// правила выключены: режимы действуют, остальное идёт в основной туннель
	_ = st.Update(func(s *store.State) error { s.Policy.Enabled = false; return nil })
	_ = e.Reload()
	r.batches = nil
	_ = e.Apply(ctx)
	b = strings.Join(r.batches, "\n")
	if !strings.Contains(b, "route del table 210 default via") || !strings.Contains(b, "route del table 210 blackhole 192.0.2.0/24") || strings.Contains(b, "rule del priority 160") {
		t.Fatalf("правила выключены:\n%s", b)
	}
	if got := at("192.168.88.17", "8.8.8.8"); got != "DIRECT@ device" {
		t.Fatalf("режим без правил: %s", got)
	}
	setDevices(t, e, st)
	r.batches = nil
	_ = e.Apply(ctx)
	if e.applied == nil || len(e.appliedScoped) != 0 {
		t.Fatal("после сброса режимов остались таблицы")
	}
}

func TestPause(t *testing.T) {
	e, r, _, st := env(t, "PROXY 203.0.113.0/24\nDROP 192.0.2.0/24\nPROXY 198.51.100.0/24 net=udp\n", "proxy")
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	e.Now = func() time.Time { return now }
	setDevices(t, e, st, store.Device{Name: "Laptop", Addr: "192.168.88.20", Mode: "vpn"})
	ctx := context.Background()
	_ = e.Apply(ctx)
	pause := func(p *store.Pause) string {
		_ = st.Update(func(s *store.State) error { s.Pause = p; return nil })
		e.Refresh()
		r.batches = nil
		if err := e.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		return strings.Join(r.batches, "\n")
	}
	b := pause(&store.Pause{Until: now.Add(15 * time.Minute)})
	for _, want := range []string{"route replace table 210 default via 192.168.253.1 dev eth0", "route del table 210 blackhole 192.0.2.0/24", "rule del priority 160 from 192.168.88.20/32", "rule del priority 200 from all"} {
		if !strings.Contains(b, want) {
			t.Fatalf("на паузе нет «%s»:\n%s", want, b)
		}
	}
	if v := e.Classify(netip.MustParseAddr("192.168.88.20"), netip.MustParseAddr("192.0.2.1"), "tcp", 443); v.Action != Direct || v.By != ByPause {
		t.Fatalf("на паузе: %+v", v)
	}
	if d := e.pauseEnd(); d != 15*time.Minute+time.Second {
		t.Fatalf("конец паузы через %v", d)
	}
	now = now.Add(15 * time.Minute)
	if on, _ := e.Paused(); on {
		t.Fatal("пауза не кончилась")
	}
	r.batches = nil
	_ = e.Apply(ctx)
	if b = strings.Join(r.batches, "\n"); !strings.Contains(b, "route del table 210 default via") || !strings.Contains(b, "rule add priority 160 from 192.168.88.20/32") {
		t.Fatalf("VPN не вернулся:\n%s", b)
	}
	// часы сбились (1970 год): конец паузы «через полвека» паузой не считается
	_ = pause(&store.Pause{Until: now.Add(50 * 365 * 24 * time.Hour)})
	if on, _ := e.Paused(); on {
		t.Fatal("пауза по сбитым часам")
	}
	_ = pause(&store.Pause{})
	if on, until := e.Paused(); !on || !until.IsZero() || e.pauseEnd() != 0 {
		t.Fatal("пауза без срока")
	}
}

func TestBlocksCount(t *testing.T) {
	of, n := Blocks("#@ A\nPROXY geosite:a\n#~ PROXY b.example\n\nDIRECT c.example\nDIRECT d.example\nDIRECT geoip:ru\n# x\nDIRECT e.example\n")
	if n != 4 || of[2] != 1 || of[3] != 1 || of[5] != 2 || of[6] != 2 || of[7] != 3 || of[9] != 4 {
		t.Fatalf("%d %v", n, of)
	}
}
