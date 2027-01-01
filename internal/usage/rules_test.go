package usage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"awg31/internal/store"
)

func TestRuleReport(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open(dir)
	_ = st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "tv", Name: "TV", Addr: "192.168.1.5", Kind: "tv"}}
		return nil
	})
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.Local)
	text := "#@ Site\nPROXY a.com\n\n#@ Quiet\nPROXY b.com\n"
	var add []RuleBytes
	ok := true
	m := &Meter{Store: st, Runner: &fakeIPT{}, Dir: filepath.Join(dir, "usage"), Lan: "eth0", SysNet: dir, Now: func() time.Time { return now },
		Rules: func(context.Context) ([]RuleBytes, []string, bool) { keys, _ := RuleKeys(text); return add, keys, ok }}
	ctx := context.Background()
	at := func(d int, n uint64) {
		now = time.Date(2026, 12, d, 12, 0, 0, 0, time.Local)
		add = []RuleBytes{{"Site", "192.168.1.5/32", n}, {"Site", "", 1}}
		m.Collect(ctx)
	}
	at(20, 1000)
	at(30, 200)
	m.Save()
	at(33, 30) // 2 января: другой месяц, начало счёта помнится
	use, good := m.RuleReport(text)
	s := use[2]
	if !good || s.Today != 31 || s.Week != 232 || s.Month != 1233 || s.Days != 14 || len(s.Devices) != 2 || s.Devices[0] != (RowUse{"TV", "tv", 1230}) {
		t.Fatalf("%v %+v", good, use)
	}
	if q := use[5]; q.Month != 0 || q.Days != 14 || q.Devices == nil {
		t.Fatalf("правило без трафика: %+v", q)
	}
	// новое правило считается со дня, когда появилось
	text += "\n#@ Fresh\nPROXY c.com\n"
	now, add = now.AddDate(0, 0, 3), nil
	m.Collect(ctx)
	if use, _ = m.RuleReport(text); use[8].Days != 1 || use[2].Days != 17 {
		t.Fatalf("%+v", use)
	}
	ok = false
	m.Collect(ctx)
	if _, good = m.RuleReport(text); good {
		t.Fatal("соединений не видно, а отчёт есть")
	}
}
