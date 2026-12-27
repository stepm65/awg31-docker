package policy

import (
	"slices"
)

// Hint — подсказка по правилам: что в них лишнее или не работает.
type Hint struct {
	Kind  string `json:"kind"` // dup — повторяет Other; dead — не работает из-за Other; gone — туннеля Target нет
	Head  int    `json:"head"` // строка заголовка правила (без заголовка — его первая строка)
	Name  string `json:"name"`
	Other string `json:"other,omitempty"`
	OHead int    `json:"other_head,omitempty"`
	// Target — куда ведёт правило (имя туннеля; пусто — основной или не через VPN).
	Target string `json:"target,omitempty"`
}

// MaxHints — больше подсказок сразу не показываем.
const MaxHints = 20

type hintBlock struct {
	head  int
	name  string
	rules []Rule
}

// Hints ищет в сохранённых правилах повторы, правила, до которых очередь не доходит, и удалённые
// туннели. Сообщает, только если это верно для всего правила целиком.
func (e *Engine) Hints(text string, exists func(name string) bool) []Hint {
	rules, _ := Parse(text)
	labels := Labels(text)
	var blocks []*hintBlock
	for _, r := range rules {
		head, name := r.Line, string(r.Kind)+":"+r.Value
		if lb, ok := labels[r.Line]; ok {
			head = lb.Head
			if lb.Name != "" {
				name = lb.Name
			}
		}
		if n := len(blocks); n == 0 || blocks[n-1].head != head {
			blocks = append(blocks, &hintBlock{head: head, name: name})
		}
		b := blocks[len(blocks)-1]
		b.rules = append(b.rules, r)
	}
	out := []Hint{}
	for i, b := range blocks {
		if len(out) >= MaxHints {
			break
		}
		for _, r := range b.rules {
			if r.Target != "" && !exists(r.Target) {
				out = append(out, Hint{Kind: "gone", Head: b.head, Name: b.name, Target: r.Target})
				break
			}
		}
		for _, a := range blocks[:i] {
			if !e.blockCovered(b, a) {
				continue
			}
			h := Hint{Kind: "dup", Head: b.head, Name: b.name, Other: a.name, OHead: a.head, Target: a.rules[0].Target}
			for _, r := range b.rules {
				if r.Action != a.rules[0].Action || r.Target != a.rules[0].Target {
					h.Kind = "dead"
				}
			}
			out = append(out, h)
			break
		}
	}
	return out
}

// blockCovered — каждое условие b уже есть в правиле a, у которого одно назначение.
func (e *Engine) blockCovered(b, a *hintBlock) bool {
	for _, r := range a.rules {
		if r.Action != a.rules[0].Action || r.Target != a.rules[0].Target {
			return false
		}
	}
	for _, r := range b.rules {
		if !e.covered(r, a.rules) {
			return false
		}
	}
	return true
}

func (e *Engine) covered(r Rule, by []Rule) bool {
	// сравнивать можно только правила с одинаковым охватом (устройства, порты)
	same := slices.DeleteFunc(slices.Clone(by), func(x Rule) bool { return x.Scope() != r.Scope() })
	if slices.ContainsFunc(same, func(x Rule) bool { return x.Kind == r.Kind && x.Value == r.Value }) {
		return true
	}
	host := func(h string) bool { return slices.ContainsFunc(same, func(x Rule) bool { return e.matchHost(x, h) }) }
	switch r.Kind {
	case KindFull:
		return host(r.Value)
	case KindDomain:
		return host(r.Value) && host("any-name."+r.Value)
	case KindGeoSite:
		return e.Geo != nil && e.Geo.SiteCovered(r.Value, host)
	}
	return false // сети: побеждает самая точная, порядок правил не важен
}
