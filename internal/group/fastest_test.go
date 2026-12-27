package group

import (
	"context"
	"testing"
	"time"

	"awg31/internal/store"
)

func TestFastestSwitchesOnlyForARealGain(t *testing.T) {
	m, r, tm := setup(t, pool(store.GroupFastest, mem("a", 0), mem("b", 0), mem("c", 0)))
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	m.Now = func() time.Time { return now }
	all := map[string]bool{"a": true, "b": true, "c": true}
	step := func(want string, ok map[string]bool, a, b, c int64, times int) {
		t.Helper()
		for range times {
			now = now.Add(15 * time.Second)
			m.SetPings(map[string]int64{"a": a, "b": b, "c": c})
			m.SetHealth(context.Background(), ok)
		}
		if got, _ := m.Nexthop("pool", false); got != want {
			t.Fatalf("выбран %q вместо %q", got, want)
		}
	}
	step("dev b", all, 60, 42, 70, 1)
	step("dev b", all, 35, 42, 70, 100) // быстрее, но меньше чем на 30 %
	step("dev b", all, 20, 42, 70, 0)
	now = now.Add(-time.Hour) // пауза ещё не прошла
	m.fast["pool"].since = now
	step("dev b", all, 20, 42, 70, 20)
	now = now.Add(10 * time.Minute)
	step("dev a", all, 20, 42, 70, 1)
	step("dev a", all, 900, 42, 70, 1)                                 // один медленный ответ
	step("dev b", map[string]bool{"b": true, "c": true}, 0, 42, 70, 1) // пропал: сразу
	step("dev b", all, 20, 42, 70, 30)                                 // пауза после перехода
	r.take()
	delete(tm.tables, "b")
	step("dev a", all, 20, 0, 70, 1)
	if !has(r.take(), "route replace default table 150 dev a") {
		t.Fatal("маршрут не переложен")
	}
	st := m.Status()[0]
	if st.Active != 1 || st.Switches != 3 || st.Members[0].Ping == 0 || !st.Members[0].Active {
		t.Fatalf("%+v", st)
	}
	now = now.AddDate(0, 0, 1)
	if m.Status()[0].Switches != 0 {
		t.Fatal("вчерашние переходы в сегодняшнем счёте")
	}
	step("", map[string]bool{}, 0, 0, 0, 1)
	if _, ok := m.Nexthop("pool", false); ok {
		t.Fatal("маршрут без исправных участников")
	}
}

func TestFastestIgnoresTinyDifferences(t *testing.T) {
	m, _, _ := setup(t, pool(store.GroupFastest, mem("a", 0), mem("b", 0)))
	now := time.Now()
	m.Now = func() time.Time { return now }
	for _, p := range [][2]int64{{5, 6}, {5, 2}, {5, 2}, {5, 2}} {
		m.SetPings(map[string]int64{"a": p[0], "b": p[1]})
		m.SetHealth(context.Background(), map[string]bool{"a": true, "b": true})
		now = now.Add(time.Hour)
	}
	if got, _ := m.Nexthop("pool", false); got != "dev a" {
		t.Fatal(got)
	}
}
