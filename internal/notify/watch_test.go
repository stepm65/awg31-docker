package notify

import (
	"testing"
	"time"

	"awg31/internal/failover"
	"awg31/internal/store"
)

func h(name, state, reason string) failover.Health {
	return failover.Health{Name: name, State: state, Reason: reason, Up: state != failover.StateDown}
}

// observed собирает события, которые Watcher поставил в очередь.
func observed(n *Notifier) []Event {
	var out []Event
	for len(n.queue) > 0 {
		out = append(out, <-n.queue)
	}
	return out
}

func newWatcher(t *testing.T) (*Watcher, *Notifier) {
	t.Helper()
	n := &Notifier{Store: newStore(t, store.Notify{Enabled: true, Kind: KindText, URL: "https://example.com/x"}),
		Burst: 1000, Refill: time.Hour, Now: time.Now}
	n.init()
	return &Watcher{N: n}, n
}

func types(evs []Event) string {
	s := ""
	for _, e := range evs {
		s += e.Type + ":" + e.Subject + ";"
	}
	return s
}

func TestWatcherTransitions(t *testing.T) {
	const (
		ok, bad, start, fail, cool, down, excl = failover.StateHealthy, failover.StateUnhealthy, failover.StateStarting,
			failover.StateFailing, failover.StateCooldown, failover.StateDown, failover.StateExcluded
	)
	steps := []struct {
		name string
		in   []failover.Health
		want string
	}{
		{"запуск: starting, затем healthy — тихо", []failover.Health{h("A", start, ""), h("B", start, "")}, ""},
		{"оба исправны", []failover.Health{h("A", ok, ""), h("B", ok, "")}, ""},
		{"снова исправны — повтора нет", []failover.Health{h("A", ok, ""), h("B", ok, "")}, ""},
		{"A: сбои ниже порога — тихо", []failover.Health{h("A", fail, "x"), h("B", ok, "")}, ""},
		{"A достиг порога", []failover.Health{h("A", bad, "нет рукопожатия"), h("B", ok, "")}, "tunnel_down:A;"},
		{"A всё ещё неисправен — повтора нет", []failover.Health{h("A", bad, "нет рукопожатия"), h("B", ok, "")}, ""},
		{"A: пауза после сбоя — состояние не меняется", []failover.Health{h("A", cool, ""), h("B", ok, "")}, ""},
		{"A вернулся", []failover.Health{h("A", ok, ""), h("B", ok, "")}, "tunnel_up:A;"},
		{"оба неисправны одновременно — одно сообщение", []failover.Health{h("A", bad, "x"), h("B", bad, "y")}, "no_tunnels:;"},
		{"оба всё ещё неисправны — тихо", []failover.Health{h("A", bad, "x"), h("B", bad, "y")}, ""},
		{"B вернулся", []failover.Health{h("A", bad, "x"), h("B", ok, "")}, "tunnel_up:B;"},
		{"B упал, A ещё неисправен — снова нет туннелей", []failover.Health{h("A", bad, "x"), h("B", bad, "y")}, "no_tunnels:;"},
		{"оба вернулись", []failover.Health{h("A", ok, ""), h("B", ok, "")}, "tunnel_up:A;tunnel_up:B;"},
		{"A опущен вручную (down) — тихо", []failover.Health{h("A", down, ""), h("B", ok, "")}, ""},
		{"A снова поднят и исправен — тихо, он не падал", []failover.Health{h("A", ok, ""), h("B", ok, "")}, ""},
		{"B исключён из резервирования — тихо", []failover.Health{h("A", ok, ""), h("B", excl, "")}, ""},
	}
	w, n := newWatcher(t)
	for _, s := range steps {
		w.Observe(s.in)
		if got := types(observed(n)); got != s.want {
			t.Errorf("%s:\n got %q\nwant %q", s.name, got, s.want)
		}
	}
}

func TestWatcherNoTunnelsListsNamesAndReasonsOnDown(t *testing.T) {
	w, n := newWatcher(t)
	w.Observe([]failover.Health{h("DE", failover.StateHealthy, ""), h("LV", failover.StateHealthy, "")})
	w.Observe([]failover.Health{h("DE", failover.StateUnhealthy, "x"), h("LV", failover.StateUnhealthy, "y")})
	ev := observed(n)
	if len(ev) != 1 || ev[0].Type != NoTunnels || ev[0].Detail != "DE, LV" {
		t.Fatalf("события: %+v", ev)
	}
	// один падает при живом втором — обычное сообщение о туннеле с причиной
	w2, n2 := newWatcher(t)
	w2.Observe([]failover.Health{h("DE", failover.StateHealthy, ""), h("LV", failover.StateHealthy, "")})
	w2.Observe([]failover.Health{h("DE", failover.StateUnhealthy, "проба 1.1.1.1:443: нет ответа"), h("LV", failover.StateHealthy, "")})
	ev = observed(n2)
	if len(ev) != 1 || ev[0].Type != TunnelDown || ev[0].Subject != "DE" || ev[0].Detail != "проба 1.1.1.1:443: нет ответа" {
		t.Fatalf("события: %+v", ev)
	}
}

func TestWatcherNoFalseAlarmWhileReplacementStarts(t *testing.T) {
	// режим switch: основной неисправен, а запасной уже поднимается (starting)
	w, n := newWatcher(t)
	w.Observe([]failover.Health{h("A", failover.StateHealthy, ""), h("B", failover.StateDown, "")})
	w.Observe([]failover.Health{h("A", failover.StateUnhealthy, "x"), h("B", failover.StateStarting, "")})
	if got := types(observed(n)); got != "tunnel_down:A;" {
		t.Fatalf("got %q, ожидалось только tunnel_down:A", got)
	}
	// запасной не поднялся — теперь туннелей нет
	w.Observe([]failover.Health{h("A", failover.StateUnhealthy, "x"), h("B", failover.StateUnhealthy, "y")})
	if got := types(observed(n)); got != "no_tunnels:;" {
		t.Fatalf("got %q, ожидалось no_tunnels", got)
	}
}

func TestWatcherForgetsRemovedTunnels(t *testing.T) {
	w, n := newWatcher(t)
	w.Observe([]failover.Health{h("A", failover.StateHealthy, ""), h("B", failover.StateHealthy, "")})
	w.Observe([]failover.Health{h("A", failover.StateHealthy, ""), h("B", failover.StateUnhealthy, "x")})
	observed(n)
	w.Observe([]failover.Health{h("A", failover.StateHealthy, "")}) // профиль B удалён
	w.Observe([]failover.Health{h("A", failover.StateHealthy, ""), h("B", failover.StateHealthy, "")})
	if got := types(observed(n)); got != "" {
		t.Fatalf("новый профиль с прежним именем не должен давать «снова работает»: %q", got)
	}
}

func TestStreakReportsOnlyTheFirstFailure(t *testing.T) {
	var s Streak
	boom := errTest("boom")
	steps := []struct {
		key  string
		err  error
		want bool
	}{
		{"geo", boom, true},
		{"geo", boom, false},
		{"extra", boom, true}, // другой источник — своя серия
		{"geo", boom, false},
		{"geo", nil, false}, // успех завершает серию
		{"geo", boom, true}, // и следующий сбой снова сообщается
		{"extra", boom, false},
	}
	for i, st := range steps {
		if got := s.Observe(st.key, st.err); got != st.want {
			t.Errorf("шаг %d (%s): got %v, want %v", i, st.key, got, st.want)
		}
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }
