package monitor

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"awg31/internal/policy"
	"awg31/internal/usage"
)

// flowKey — одно соединение conntrack.
type flowKey struct {
	proto        string
	src, dst     netip.Addr
	sport, dport uint16
}

type flowSeen struct {
	bytes uint64
	rule  int // номер правила в ruleBytes.keys плюс один; 0 — ни одно
	rev   int // при каких правилах определено
}

// ruleBytes помнит, сколько прошло по каждому соединению к прошлому замеру.
type ruleBytes struct {
	flows map[flowKey]flowSeen
	text  string
	rev   int
	keys  []string    // названия правил
	of    map[int]int // строка правила -> номер в keys
	first bool
}

const maxFlowsSeen = 50000

// RuleBytes прибавляет к расходу правил то, что прошло по соединениям с прошлого замера. Ядро трафик по
// правилам не считает: берём счётчики соединений и то же решение, что показывает схема. Закрытое соединение
// ядро держит ещё около двух минут, поэтому замер раз в минуту его застаёт; короткие обмены UDP могут пройти
// между замерами.
func (m *Monitor) RuleBytes(ctx context.Context) ([]usage.RuleBytes, []string, bool) {
	m.init()
	flows, source := m.flows(ctx)
	if source == "none" || m.Policy == nil {
		return nil, nil, false
	}
	return m.ruleBytes(flows, ownAddrs())
}

func (m *Monitor) ruleBytes(flows []Flow, own map[netip.Addr]bool) ([]usage.RuleBytes, []string, bool) {
	st := m.Store.Snapshot()
	text, saved := st.PolicyAt(time.Now()).Rules, st.PolicySettings().Rules // по расписанию могут действовать другие правила
	r := &m.rules
	if r.flows == nil || r.text != text {
		r.text, r.rev = text, r.rev+1
		r.keys, r.of = usage.RuleKeys(text)
	}
	r.first = r.flows == nil
	next := make(map[flowKey]flowSeen, min(len(flows), maxFlowsSeen))
	sum := map[[2]string]uint64{}
	var devs []netip.Prefix
	for _, d := range st.Devices {
		if p, ok := d.Prefix(); ok {
			devs = append(devs, p)
		}
	}
	slices.SortStableFunc(devs, func(a, b netip.Prefix) int { return b.Bits() - a.Bits() })
	for _, f := range flows {
		if own[f.Src] || own[f.Dst] || f.Dst.IsMulticast() || len(next) >= maxFlowsSeen {
			continue
		}
		k := flowKey{f.Proto, f.Src, f.Dst, f.Sport, f.Dport}
		was, seen := r.flows[k]
		now := flowSeen{f.Bytes, was.rule, was.rev}
		add := f.Bytes
		if seen && f.Bytes >= was.bytes {
			add = f.Bytes - was.bytes
		}
		if r.first { // что прошло до нашего запуска, уже могло быть посчитано
			add = 0
		}
		if add > 0 {
			if now.rev != r.rev {
				now.rev, now.rule = r.rev, 0
				if v := m.Policy.Classify(f.Src, f.Dst, f.Proto, f.Dport); v.Line > 0 && v.Action != policy.Drop {
					now.rule = r.of[v.Line]
				}
			}
			if now.rule > 0 {
				dev := ""
				for _, p := range devs {
					if p.Contains(f.Src) {
						dev = p.String()
						break
					}
				}
				sum[[2]string{r.keys[now.rule-1], dev}] += add
			}
		}
		next[k] = now
	}
	r.flows = next
	out := make([]usage.RuleBytes, 0, len(sum))
	for k, n := range sum {
		out = append(out, usage.RuleBytes{Rule: k[0], Device: k[1], Bytes: n})
	}
	slices.SortFunc(out, func(a, b usage.RuleBytes) int { return strings.Compare(a.Rule+"\x00"+a.Device, b.Rule+"\x00"+b.Device) })
	if saved == text {
		return out, r.keys, true
	}
	keys, _ := usage.RuleKeys(saved)
	return out, keys, true
}
