package usage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"awg31/internal/store"
)

// fakeIPT — цепочка iptables: правила и их счётчики.
type fakeIPT struct {
	rules []string
	bytes []uint64
	jump  bool
	fail  bool
}

func (f *fakeIPT) Run(_ context.Context, bin string, a ...string) ([]byte, error) {
	if f.fail || bin != "iptables" {
		return nil, errors.New("нет модуля")
	}
	s := strings.Join(a, " ")
	switch {
	case strings.Contains(s, "-F "):
		f.rules, f.bytes = nil, nil
	case strings.Contains(s, "-A "+chain):
		_, r, _ := strings.Cut(s, chain+" ")
		f.rules, f.bytes = append(f.rules, r), append(f.bytes, 0)
	case strings.Contains(s, "-C FORWARD"):
		if !f.jump {
			return nil, errors.New("no rule")
		}
	case strings.Contains(s, "-I FORWARD"):
		f.jump = true
	case strings.Contains(s, "-nvxL"):
		out := "Chain AWG31ACC (1 references)\n    pkts      bytes target     prot opt in     out     source               destination\n"
		for i := range f.rules {
			out += fmt.Sprintf("       1 %10d            all  --  eth0   *       0.0.0.0/0            0.0.0.0/0            ctdir ORIGINAL\n", f.bytes[i])
		}
		return []byte(out), nil
	}
	return nil, nil
}

func TestMeter(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open(dir)
	_ = st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "d1", Name: "Дом", Addr: "192.168.1.0/28", Kind: "pc"}, {ID: "d2", Name: "TV", Addr: "192.168.1.5", Kind: "tv"}}
		return nil
	})
	sys := filepath.Join(dir, "sys")
	iface := func(rx, tx int) {
		p := filepath.Join(sys, "LV", "statistics")
		_ = os.MkdirAll(p, 0o700)
		_ = os.WriteFile(filepath.Join(p, "rx_bytes"), []byte(fmt.Sprint(rx)), 0o600)
		_ = os.WriteFile(filepath.Join(p, "tx_bytes"), []byte(fmt.Sprint(tx)), 0o600)
	}
	now := time.Date(1970, 1, 1, 0, 0, 0, 0, time.Local)
	f := &fakeIPT{}
	mk := func() *Meter {
		return &Meter{Store: st, Runner: f, Dir: filepath.Join(dir, "usage"), Lan: "eth0", SysNet: sys, Now: func() time.Time { return now }, Tunnels: func() []string { return []string{"LV"} }}
	}
	m, ctx := mk(), context.Background()
	iface(1000, 100)
	m.Collect(ctx)
	if len(f.rules) != 6 || !strings.Contains(f.rules[2], "-s 192.168.1.5/32") || !strings.HasSuffix(f.rules[5], "-d 192.168.1.0/28 -m conntrack --ctdir REPLY -j RETURN") {
		t.Fatalf("правила: %q", f.rules)
	}
	copy(f.bytes, []uint64{50, 500, 10, 100, 20, 200})
	iface(1600, 160)
	m.Collect(ctx) // часы ещё не верны: день неизвестен
	now = time.Date(2026, 12, 27, 23, 58, 0, 0, time.Local)
	copy(f.bytes, []uint64{150, 1500, 40, 400, 80, 800})
	iface(2600, 260)
	m.Collect(ctx)
	now = now.Add(10 * time.Minute) // уже 28-е
	iface(40, 4)                    // туннель перезапустили
	_ = st.Update(func(s *store.State) error { s.Devices = s.Devices[1:]; return nil })
	copy(f.bytes, []uint64{160, 1600, 50, 500, 80, 800})
	m.Collect(ctx)
	if len(f.rules) != 4 {
		t.Fatalf("после удаления устройства: %q", f.rules)
	}
	copy(f.bytes, []uint64{7, 70, 7, 70})
	m.Collect(ctx)
	check := func(m *Meter) {
		t.Helper()
		r := m.Report(now.AddDate(0, 0, -6))
		if len(r.Days) != 7 || r.Days[5] != (Bar{"2026-12-27", 1000, 100}) || r.Days[6] != (Bar{"2026-12-28", 170, 17}) {
			t.Fatalf("дни: %+v", r.Days)
		}
		if len(r.Tunnels) != 1 || r.Tunnels[0] != (Row{Name: "LV", Down: 1040, Up: 104}) {
			t.Fatalf("туннели: %+v", r.Tunnels)
		}
		if len(r.Devices) != 2 || r.Devices[0] != (Row{Name: "Дом", Addr: "192.168.1.0/28", Down: 600, Up: 60}) || r.Devices[1] != (Row{Name: "TV", Addr: "192.168.1.5", Kind: "tv", Down: 470, Up: 47}) {
			t.Fatalf("устройства: %+v", r.Devices)
		}
		if r.Rest.Down != 100 || r.Rest.Up != 10 {
			t.Fatalf("остальные: %+v", r.Rest)
		}
	}
	check(m)
	_ = os.WriteFile(filepath.Join(dir, "usage-old"), nil, 0o600)
	m.Save()
	_ = os.WriteFile(filepath.Join(dir, "usage", "2025-10.json"), []byte("{}"), 0o600)
	check(mk()) // с диска, после перезапуска
	m.Collect(ctx)
	now = now.Add(2 * time.Hour)
	copy(f.bytes, []uint64{7, 71, 7, 71})
	m.Collect(ctx)
	if _, err := os.Stat(filepath.Join(dir, "usage", "2025-10.json")); err == nil {
		t.Fatal("старый месяц не удалён")
	}
	// ядро не считает по устройствам: остаются туннели
	f.fail = true
	b := mk()
	b.Dir = t.TempDir()
	iface(100, 10)
	b.Collect(ctx)
	iface(300, 30)
	b.Collect(ctx)
	if r := b.Report(now); r.ByDevice || r.Days[0].Down != 200 || len(r.Devices) != 0 || r.Tunnels[0].Down != 200 || r.Rest.Down != 0 {
		t.Fatalf("%+v", r)
	}
	// повреждённый файл не мешает считать дальше
	_ = os.WriteFile(filepath.Join(b.Dir, "2026-12.json"), []byte("{"), 0o600)
	if r := (&Meter{Store: st, Runner: f, Dir: b.Dir, Now: b.Now}).Report(now); len(r.Days) != 1 {
		t.Fatal("отчёт по повреждённому файлу")
	}
}
