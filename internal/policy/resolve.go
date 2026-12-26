package policy

import (
	"context"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

// Контейнер сам узнаёт адреса доменов из правил, чтобы address-list и BGP заполнялись и тогда,
// когда DNS клиентов идёт мимо него. Поддомены так не узнать (в списке googlevideo.com, а видео
// отдаёт rr3---sn-….googlevideo.com): для них нужны списки IP или DNS через контейнер.
const (
	ResolveEvery = 10 * time.Minute // как часто проходить все домены
	ResolveKeep  = 24 * time.Hour   // сколько помнить найденный адрес
	MaxNames     = 1000             // доменов за проход
	MaxSelf      = 5000             // адресов: каждый — запись в address-list роутера
	resolveJobs  = 8
	resolvePace  = 50 * time.Millisecond
	resolveFails = 24 // столько неудач подряд — DNS недоступен, проход прерывается
)

// ResolveStats — состояние для консоли.
type ResolveStats struct {
	On      bool      `json:"on"`
	Names   int       `json:"names"`   // доменов проверяется
	Skipped int       `json:"skipped"` // не вошло в предел
	Addrs   int       `json:"addrs"`   // адресов найдено
	At      time.Time `json:"at"`      // конец последнего прохода
	Error   string    `json:"error,omitempty"`
}

// Lookup узнаёт адреса имени. proxy — имя идёт через VPN.
type Lookup func(ctx context.Context, name string, proxy bool) ([]netip.Addr, error)

// Ready закрывается после первого прохода: до него список адресов ещё неполный.
func (e *Engine) Ready() <-chan struct{} {
	e.init()
	return e.ready
}

// forget убирает выученный адрес (под e.mu).
func (e *Engine) forget(a netip.Addr, l learned) {
	delete(e.learned, a)
	if l.self {
		e.selfCount--
	}
}

// dropStale забывает адреса правил, которых больше нет или которые ведут в другое место (под e.mu).
// Без этого адрес удалённого правила ходил бы через VPN до конца срока.
func (e *Engine) dropStale() {
	now := map[string]Rule{}
	for _, r := range e.rules {
		k := string(r.Kind) + ":" + r.Value
		if _, ok := now[k]; !ok {
			now[k] = r
		}
	}
	for a, l := range e.learned {
		if r, ok := now[l.by]; !ok || r.Action != l.action || r.Target != l.target {
			e.forget(a, l)
		} else if l.line != r.Line {
			l.line = r.Line
			e.learned[a] = l
		}
	}
	for _, sc := range e.scopes {
		m := e.learnedScoped[sc.key]
		for a, l := range m {
			keep := false
			for _, r := range sc.rules {
				if string(r.Kind)+":"+r.Value == l.by {
					keep = r.Action == l.action && r.Target == l.target
					break
				}
			}
			if !keep {
				delete(m, a)
			}
		}
	}
}

type nameSet struct {
	tag   string // категория geosite
	names []string
}

// hardNames — домены, у которых рабочие серверы сидят на заранее неизвестных поддоменах: адрес
// самого домена ничего не даёт.
var hardNames = []string{"googlevideo.com", "gvt1.com", "nflxvideo.net", "fbcdn.net", "cdninstagram.com", "akamaihd.net", "akamaized.net",
	"cloudfront.net", "ttvnw.net", "scdn.co", "tiktokcdn.com", "discord.media"}

// Cover — насколько контейнер может сам узнать адреса категории geosite.
type Cover struct {
	Names int  `json:"names"` // доменов в категории
	Taken int  `json:"taken"` // из них проверяется
	Hard  bool `json:"hard"`  // есть домены с неизвестными поддоменами
}

// HardNames — см. hardNames (для отдельных доменов в правилах).
func HardNames() []string { return hardNames }

// Cover возвращает охват категорий geosite из правил.
func (e *Engine) Cover() map[string]Cover {
	e.init()
	e.mu.RLock()
	rules, taken := e.all, e.taken
	e.mu.RUnlock()
	out := map[string]Cover{}
	for _, r := range rules {
		if _, ok := out[r.Value]; ok || r.Kind != KindGeoSite || e.Geo == nil {
			continue
		}
		names := e.Geo.SiteDomains(r.Value, 0)
		c := Cover{Names: len(names), Taken: taken[r.Value]}
		for _, n := range names {
			for _, h := range hardNames {
				c.Hard = c.Hard || n == h
			}
		}
		out[r.Value] = c
	}
	return out
}

// noteClient считает запросы устройств по четвертям часа (под e.mu).
func (e *Engine) noteClient() {
	if now := e.Now(); now.Sub(e.seenAt) >= 15*time.Minute {
		e.seenOld = e.seen
		if now.Sub(e.seenAt) >= 30*time.Minute {
			e.seenOld = 0
		}
		e.seen, e.seenAt = 0, now
	}
	e.seen++
}

// clientDNS — за последние полчаса запросов было столько, что это уже DNS дома, а не проба (под e.mu).
func (e *Engine) clientDNS() bool {
	d := e.Now().Sub(e.seenAt)
	return (d < 15*time.Minute && e.seen+e.seenOld >= 30) || (d < 30*time.Minute && e.seen >= 30)
}

// resolveNames — домены правил для прохода. Предел делится между правилами: огромный список не
// вытесняет правило из одного сайта. Сначала PROXY; DIRECT нужен, только если остальное идёт в VPN.
func (e *Engine) resolveNames(limit int) (names []string, skipped int) {
	e.mu.RLock()
	rules, def, on := e.all, e.def, e.enabled
	e.mu.RUnlock()
	if !on {
		return nil, 0
	}
	seen, taken := map[string]bool{}, map[string]int{}
	defer func() {
		e.mu.Lock()
		e.taken = taken
		e.mu.Unlock()
	}()
	for _, act := range []Action{Proxy, Direct} {
		if act == Direct && def != Proxy {
			break
		}
		var sets []nameSet
		for _, r := range rules {
			if r.Action != act {
				continue
			}
			switch r.Kind {
			case KindDomain, KindFull:
				sets = append(sets, nameSet{"", []string{r.Value}})
			case KindGeoSite:
				if e.Geo != nil {
					sets = append(sets, nameSet{r.Value, e.Geo.SiteDomains(r.Value, 0)})
				}
			}
		}
		sort.SliceStable(sets, func(i, j int) bool { return len(sets[i].names) < len(sets[j].names) })
		for i, set := range sets {
			share := (limit - len(names)) / (len(sets) - i)
			for _, d := range set.names {
				if seen[d] {
					taken[set.tag]++
					continue
				}
				if share <= 0 {
					skipped++
					continue
				}
				seen[d] = true
				names = append(names, d)
				taken[set.tag]++
				share--
			}
		}
	}
	return names, skipped
}

// RunResolve проходит домены правил сейчас, при смене правил и каждые ResolveEvery. on — включено ли.
func (e *Engine) RunResolve(ctx context.Context, look Lookup, on func() bool) {
	e.init()
	defer e.readyOnce.Do(func() { close(e.ready) })
	for {
		select {
		case <-e.replan: // этот проход и так возьмёт новые правила
		default:
		}
		wait := ResolveEvery
		if !on() {
			e.setResolve(ResolveStats{})
		} else if !e.resolvePass(ctx, look) {
			wait = 30 * time.Second
		}
		if ctx.Err() != nil {
			return
		}
		if wait == ResolveEvery {
			e.readyOnce.Do(func() { close(e.ready) })
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-e.replan:
			t.Stop()
		case <-t.C:
		}
	}
}

func (e *Engine) setResolve(s ResolveStats) {
	e.mu.Lock()
	e.resolve = s
	e.mu.Unlock()
}

// resolvePass — один проход; false — DNS не отвечал, стоит повторить скоро.
func (e *Engine) resolvePass(ctx context.Context, look Lookup) bool {
	names, skipped := e.resolveNames(MaxNames)
	st := ResolveStats{On: true, Names: len(names), Skipped: skipped}
	ctx, cancel := context.WithTimeout(ctx, ResolveEvery)
	defer cancel()
	gentle := false
	select {
	case <-e.ready:
		gentle = true
	default:
	}
	jobs := make(chan string)
	var wg sync.WaitGroup
	var mu sync.Mutex
	fails, last := 0, error(nil)
	for range resolveJobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range jobs {
				err := e.resolveOne(ctx, look, n)
				if ctx.Err() != nil {
					continue // проход прерван: это не ответ DNS
				}
				mu.Lock()
				if err == nil {
					fails, last = 0, nil
				} else if fails, last = fails+1, err; fails >= resolveFails {
					cancel()
				}
				mu.Unlock()
			}
		}()
	}
feed:
	for _, d := range names {
		hosts := []string{d}
		if strings.Count(d, ".") == 1 {
			hosts = append(hosts, "www."+d) // у www часто свои адреса
		}
		for _, h := range hosts {
			select {
			case jobs <- h:
			case <-ctx.Done():
				break feed
			}
			if gentle { // первый проход — быстро, следующие не нагружают слабый роутер
				time.Sleep(resolvePace)
			}
		}
	}
	close(jobs)
	wg.Wait()
	ok := fails < resolveFails && (len(names) == 0 || last == nil || fails < len(names))
	st.At = e.Now()
	if !ok && last != nil {
		st.Error = last.Error()
	}
	e.setResolve(st)
	return ok
}

func (e *Engine) resolveOne(ctx context.Context, look Lookup, name string) error {
	act, tgt, by := e.MatchDomain(name)
	proxy := act == Proxy
	if by == "default" { // имя только в правиле с устройствами
		proxy = true
	}
	if act == Drop {
		return nil
	}
	addrs, err := look(ctx, name, proxy)
	if err != nil || len(addrs) == 0 {
		return err
	}
	e.learn(act, tgt, by, addrs, ResolveKeep, true)
	e.LearnScoped(name, addrs, ResolveKeep)
	e.NoteNames(name, addrs, ResolveKeep)
	return nil
}
