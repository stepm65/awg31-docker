package policy

import (
	"net/netip"
	"strings"
)

// Step — один шаг разбора «почему соединение идёт сюда». Kind — код, текст к нему
// подбирает интерфейс:
//
//	pause    VPN на паузе
//	device   у устройства свой режим
//	off      правила выключены
//	name     имя адреса, запомненное из ответов DNS (By)
//	skipped  суженные правила, не подошедшие по устройству, порту или протоколу (N)
//	scope    суженные правила, подошедшие соединению (Scope — сужение)
//	learned  адрес запомнен из ответа DNS для доменного правила
//	general  общие правила
//	default  действие для остального трафика
type Step struct {
	Kind  string `json:"kind"`
	Hit   bool   `json:"hit"` // на этом шаге решение принято
	By    string `json:"by,omitempty"`
	Line  int    `json:"line,omitempty"`
	Scope string `json:"scope,omitempty"`
	N     int    `json:"n,omitempty"`
}

// Exit — куда соединение выйдет на самом деле: у правила PROXY это зависит ещё и от того,
// поднят ли туннель и включён ли kill switch.
//
//	direct    мимо VPN           drop   заблокировано правилом
//	tunnel    туннель Name       group  группа Name (Route — её маршрут)
//	blocked   туннеля нет, kill switch не выпускает
//	no_tunnel туннеля нет, kill switch выключен: дальше маршрут контейнера по умолчанию
type Exit struct {
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Route   string `json:"route,omitempty"`
	Primary bool   `json:"primary,omitempty"` // выбран как основной, а не назван в правиле
}

// Explain — TestFor с шагами и выходом. Трафик не отправляется, состояние не меняется.
func (e *Engine) Explain(q string, src netip.Addr, proto string, port uint16) (TestResult, []Step, Exit) {
	res := e.TestFor(q, src, proto, port)
	var steps []Step
	a, ipErr := netip.ParseAddr(strings.TrimSpace(q))
	isIP := ipErr == nil
	a, src = a.Unmap(), src.Unmap()
	host := NormalizeHost(q)
	if isIP {
		if n := e.Name(a); n != "" {
			steps = append(steps, Step{Kind: "name", By: n})
		}
	}

	if v, ok := e.override(src); ok {
		return res, append(steps, Step{Kind: v.By, Hit: true}), e.exit(v.Action, v.Target, isIP && a.Is6())
	}
	e.mu.RLock()
	enabled, scopes, rules, now := e.enabled, e.scopes, e.rules, e.Now()
	learnedAt := func(key string) (learned, bool) {
		m := e.learned
		if key != "" {
			m = e.learnedScoped[key]
		}
		l, ok := m[a]
		return l, ok && l.expires.After(now)
	}
	// find ищет решение в наборе правил так же, как ядро: выученный адрес (/32), затем
	// самый точный префикс; для имени — первое совпавшее доменное правило.
	find := func(key string, set []Rule) (Step, bool) {
		if isIP {
			if l, ok := learnedAt(key); ok {
				return Step{Kind: "learned", Hit: true, By: l.by, Line: l.line, Scope: strings.TrimSpace(key)}, true
			}
			if r, ok := e.bestPrefix(set, a); ok {
				return Step{Hit: true, By: string(r.Kind) + ":" + r.Value, Line: r.Line, Scope: strings.TrimSpace(key)}, true
			}
			return Step{}, false
		}
		for _, r := range set {
			if e.matchHost(r, host) {
				return Step{Hit: true, By: string(r.Kind) + ":" + r.Value, Line: r.Line, Scope: strings.TrimSpace(key)}, true
			}
		}
		return Step{}, false
	}
	done := false
	if !enabled {
		steps = append(steps, Step{Kind: "off", Hit: true})
		done = true
	}
	if !done {
		skipped := 0
		for _, sc := range scopes {
			if !sc.matches(src, proto, port) {
				skipped += len(sc.rules)
				continue
			}
			st, ok := find(sc.key, sc.rules)
			if !ok {
				steps = append(steps, Step{Kind: "scope", Scope: strings.TrimSpace(sc.key), N: len(sc.rules)})
				continue
			}
			if st.Kind == "" {
				st.Kind = "scope"
			}
			steps = append(steps, st)
			done = true
			break
		}
		if skipped > 0 {
			steps = append(steps, Step{Kind: "skipped", N: skipped})
		}
	}
	if !done {
		if st, ok := find("", rules); ok {
			if st.Kind == "" {
				st.Kind = "general"
			}
			steps = append(steps, st)
		} else {
			steps = append(steps, Step{Kind: "general", N: len(rules)}, Step{Kind: "default", Hit: true})
		}
	}
	e.mu.RUnlock()

	action := res.Action
	if !enabled {
		action = Proxy // без правил весь трафик клиентов идёт в основной туннель
		res.Action, res.Target, res.By, res.Line = Proxy, "", "default", 0
	}
	return res, steps, e.exit(action, res.Target, isIP && a.Is6())
}

func (e *Engine) exit(a Action, target string, v6 bool) Exit {
	switch a {
	case Direct:
		return Exit{Kind: "direct"}
	case Drop:
		return Exit{Kind: "drop"}
	}
	if e.Tunnels == nil {
		return Exit{Kind: "no_tunnel", Name: target}
	}
	x := Exit{Name: target}
	if target == "" {
		if p, ok := e.Tunnels.(Primarier); ok {
			x.Name, x.Primary = p.Primary(), true
		}
	}
	if x.Name != "" {
		if nx, ok := e.Tunnels.(Nexthoper); ok {
			if route, ok := nx.Nexthop(x.Name, v6); ok {
				x.Kind, x.Route = "group", route
				return x
			}
		}
		if e.Tunnels.Table(x.Name) != 0 {
			x.Kind = "tunnel"
			return x
		}
	}
	x.Kind = "no_tunnel"
	if e.Tunnels.Options().KillSwitch {
		x.Kind = "blocked"
	}
	return x
}
