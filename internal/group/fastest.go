package group

import (
	"time"

	"awg31/internal/store"
)

// Группа «самый быстрый»: трафик идёт через исправного участника с лучшим пингом. Переход рвёт открытые
// соединения (у другого туннеля другой внешний адрес), поэтому он делается, только если другой быстрее
// на заметную долю и с прошлого перехода прошла пауза. Пропавший участник заменяется сразу.

// minGain — разница меньше пяти миллисекунд не повод переходить, какой бы ни была доля.
const minGain = 5.0

type fastState struct {
	dev      string
	since    time.Time
	day      string
	switches int // за сегодня
}

// SetPings передаёт время ответа туннелей (мс). Замеры сглаживаются: один медленный ответ ничего не меняет.
func (m *Manager) SetPings(ms map[string]int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := map[string]float64{}
	for n, v := range ms {
		if v <= 0 {
			if old, ok := m.pings[n]; ok {
				next[n] = old // проба не ответила: исправность решает монитор, а прежний замер ещё пригодится
			}
			continue
		}
		if old, ok := m.pings[n]; ok {
			next[n] = old*0.7 + float64(v)*0.3
		} else {
			next[n] = float64(v)
		}
	}
	m.pings = next
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// fastest выбирает участника группы (под updMu).
func (m *Manager) fastest(g store.Group, usable func(string) bool) []nexthop {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fast == nil {
		m.fast = map[string]*fastState{}
	}
	best := ""
	for _, mem := range g.Members {
		if !usable(mem.Name) {
			continue
		}
		v, ok := m.pings[mem.Name]
		if best == "" {
			best = mem.Name
			continue
		}
		if b, known := m.pings[best]; ok && (!known || v < b) {
			best = mem.Name
		}
	}
	st := m.fast[g.Name]
	if best == "" {
		return nil // выбор помним: вернувшийся участник не считается переходом
	}
	now := m.now()
	if st != nil && usable(st.dev) && hasMember(g, st.dev) {
		margin, hold := g.Fastest()
		cur, okc := m.pings[st.dev]
		v, okb := m.pings[best]
		if best == st.dev || !okc || !okb || now.Sub(st.since) < hold || cur-v < minGain || v > cur*(1-float64(margin)/100) {
			return []nexthop{{Dev: st.dev, Weight: 1}}
		}
	}
	if st == nil {
		m.fast[g.Name] = &fastState{dev: best, since: now, day: now.Format(time.DateOnly)}
		m.logf("group %s: the fastest tunnel is %s", g.Name, best)
		return []nexthop{{Dev: best, Weight: 1}}
	}
	if st.dev != best {
		if d := now.Format(time.DateOnly); d != st.day {
			st.day, st.switches = d, 0
		}
		m.logf("group %s: %s -> %s (%.0f -> %.0f ms)", g.Name, st.dev, best, m.pings[st.dev], m.pings[best])
		st.dev, st.since = best, now
		st.switches++
	}
	return []nexthop{{Dev: best, Weight: 1}}
}

func hasMember(g store.Group, name string) bool {
	for _, mem := range g.Members {
		if mem.Name == name {
			return true
		}
	}
	return false
}
