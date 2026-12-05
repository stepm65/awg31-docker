package notify

import (
	"sort"
	"strings"
	"sync"

	"awg31/internal/failover"
)

// Watcher превращает состояния туннелей после каждой проверки резервирования в
// события: «туннель не работает» и «снова работает» (по одному на смену
// состояния, а не на каждую проверку) и «нет исправных туннелей».
//
// Исправным считается туннель в состоянии healthy, неисправным — unhealthy
// (порог неудач достигнут). Остальные состояния (starting, failing, cooldown,
// down) состояние не меняют: так запуск контейнера, ручная остановка туннеля и
// режим switch, где резервные туннели опущены, ложных тревог не дают.
type Watcher struct {
	N *Notifier

	mu     sync.Mutex
	bad    map[string]bool // true — последнее известное состояние «неисправен»
	allBad bool
}

// Observe принимает список состояний из failover.Monitor.Status().Tunnels.
func (w *Watcher) Observe(list []failover.Health) {
	if w == nil || w.N == nil {
		return
	}
	w.mu.Lock()
	if w.bad == nil {
		w.bad = map[string]bool{}
	}
	present := map[string]bool{}
	var downs, ups []Event
	anyGood, anyBad, anyAlive := false, false, false
	var badNames []string
	for _, h := range list {
		if h.State == failover.StateExcluded {
			continue
		}
		present[h.Name] = true
		switch h.State {
		case failover.StateHealthy:
			anyGood = true
			if w.bad[h.Name] {
				ups = append(ups, Event{Type: TunnelUp, Subject: h.Name})
			}
			w.bad[h.Name] = false
		case failover.StateUnhealthy:
			anyBad = true
			badNames = append(badNames, h.Name)
			if !w.bad[h.Name] {
				downs = append(downs, Event{Type: TunnelDown, Subject: h.Name, Detail: h.Reason})
			}
			w.bad[h.Name] = true
		case failover.StateStarting, failover.StateFailing:
			anyAlive = true // ещё может заработать: тревогу «нет туннелей» не поднимаем
		}
	}
	for name := range w.bad {
		if !present[name] {
			delete(w.bad, name) // профиль удалён или исключён из резервирования
		}
	}
	allBad := anyBad && !anyGood && !anyAlive
	var out []Event
	switch {
	case allBad && !w.allBad:
		// одно сообщение вместо «упал туннель» для каждого из них
		sort.Strings(badNames)
		out = append(out, Event{Type: NoTunnels, Detail: strings.Join(badNames, ", ")})
	case allBad:
		// уже сообщали
	default:
		out = append(out, downs...)
	}
	out = append(out, ups...)
	w.allBad = allBad
	w.mu.Unlock()
	for _, ev := range out {
		w.N.Notify(ev)
	}
}

// Streak превращает серию повторяющихся сбоев одного источника в одно событие:
// например, базы geo не скачиваются каждый час, а сообщить об этом достаточно один раз.
type Streak struct {
	mu     sync.Mutex
	failed map[string]bool
}

// Observe учитывает результат операции key. Возвращает true, если это первый сбой
// после успеха (или первый вообще); успех завершает серию.
func (s *Streak) Observe(key string, err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		delete(s.failed, key)
		return false
	}
	if s.failed == nil {
		s.failed = map[string]bool{}
	}
	first := !s.failed[key]
	s.failed[key] = true
	return first
}
