package usage

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"awg31/internal/policy"
)

// RuleBytes — прибавка к расходу правила от одного устройства (Device — его сеть; пусто — не из справочника).
type RuleBytes struct {
	Rule   string
	Device string
	Bytes  uint64
}

// RuleKeys — под какими названиями хранится расход правил: у блока с заголовком это его имя, у правила без
// заголовка — первое условие. Переименованное правило считается заново. of — строка правила -> номер
// названия, начиная с единицы.
func RuleKeys(text string) (keys []string, of map[int]int) {
	blocks, _ := policy.Blocks(text)
	labels := policy.Labels(text)
	rules, _ := policy.Parse(text)
	of = map[int]int{}
	byBlock, byName := map[int]int{}, map[string]int{}
	for _, r := range rules {
		b := blocks[r.Line]
		n := byBlock[b]
		if n == 0 {
			key := labels[r.Line].Name
			if key == "" {
				key = string(r.Kind) + ":" + r.Value
			}
			if n = byName[key]; n == 0 {
				keys = append(keys, key)
				n = len(keys)
				byName[key] = n
			}
			byBlock[b] = n
		}
		of[r.Line] = n
	}
	return keys, of
}

// RuleUse — расход одного правила, байт.
type RuleUse struct {
	Today   uint64   `json:"today"`
	Week    uint64   `json:"week"`
	Month   uint64   `json:"month"`
	Days    int      `json:"days"` // сколько дней правило считается (вместе с сегодняшним)
	Devices []RowUse `json:"devices"`
}

// RowUse — расход устройства по правилу за 30 дней.
type RowUse struct {
	Name  string `json:"name"`
	Kind  string `json:"kind,omitempty"`
	Bytes uint64 `json:"bytes"`
}

// collectRules прибавляет расход правил к сегодняшнему дню (под mu).
func (m *Meter) collectRules(list []RuleBytes, keys []string) {
	now := m.Now()
	if now.Year() < 2026 {
		return
	}
	mk := now.Format("2006-01")
	if len(list) > 0 {
		day := m.today(now)
		if day.Rules == nil {
			day.Rules = map[string]map[string]uint64{}
		}
		for _, x := range list {
			if day.Rules[x.Rule] == nil {
				day.Rules[x.Rule] = map[string]uint64{}
			}
			day.Rules[x.Rule][x.Device] += x.Bytes
		}
		m.dirty[mk] = true
	}
	// с какого дня правило известно: «нет трафика» говорим только о том, что давно считается
	mo := m.load(mk)
	if prev := m.seen(now); mo.Since == nil || !slices.Equal(slices.Sorted(maps.Keys(mo.Since)), slices.Sorted(slices.Values(keys))) {
		since := map[string]string{}
		for _, k := range keys {
			since[k] = cmp.Or(prev[k], now.Format(dayFmt))
		}
		mo.Since = since
		m.dirty[mk] = true
	}
}

// seen — с какого дня считаются правила: из этого месяца, а в его начале — из прошлого (под mu).
func (m *Meter) seen(now time.Time) map[string]string {
	if s := m.load(now.Format("2006-01")).Since; s != nil {
		return s
	}
	return m.load(time.Date(now.Year(), now.Month(), 0, 12, 0, 0, 0, now.Location()).Format("2006-01")).Since
}

// RuleReport — расход действующих правил: номер первой строки правила -> расход. ok=false — ядро не даёт
// считать соединения.
func (m *Meter) RuleReport(text string) (out map[int]RuleUse, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	out = map[int]RuleUse{}
	if !m.byRule {
		return out, false
	}
	keys, of := RuleKeys(text)
	now := m.Now()
	use := make([]RuleUse, len(keys))
	dev := make([]map[string]uint64, len(keys))
	num := map[string]int{}
	for i, k := range keys {
		num[k], dev[i] = i, map[string]uint64{}
	}
	names := map[string]string{}
	for back := range 30 {
		d := now.AddDate(0, 0, -back)
		mo := m.load(d.Format("2006-01"))
		maps.Copy(names, mo.Names)
		day := mo.Days[d.Format(dayFmt)]
		if day == nil {
			continue
		}
		for k, by := range day.Rules {
			i, known := num[k]
			if !known {
				continue
			}
			for a, n := range by {
				use[i].Month += n
				if back < 7 {
					use[i].Week += n
				}
				if back == 0 {
					use[i].Today += n
				}
				dev[i][a] += n
			}
		}
	}
	since := m.seen(now)
	known := map[string][2]string{}
	for _, d := range m.Store.Snapshot().Devices {
		if p, ok := d.Prefix(); ok {
			known[p.String()] = [2]string{d.Name, d.Kind}
		}
	}
	for i, k := range keys {
		if t, err := time.ParseInLocation(dayFmt, since[k], now.Location()); err == nil {
			y, mo, d := now.Date()
			use[i].Days = int(time.Date(y, mo, d, 12, 0, 0, 0, now.Location()).Sub(t).Hours()/24) + 1
		}
		use[i].Devices = []RowUse{}
		for a, n := range dev[i] {
			name := cmp.Or(known[a][0], names[a], strings.TrimSuffix(strings.TrimSuffix(a, "/32"), "/128"))
			use[i].Devices = append(use[i].Devices, RowUse{Name: name, Kind: known[a][1], Bytes: n})
		}
		slices.SortFunc(use[i].Devices, func(a, b RowUse) int { return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Name, b.Name)) })
	}
	first := map[int]int{} // номер названия -> первая строка каждого блока с ним
	blocks, _ := policy.Blocks(text)
	lines := slices.Sorted(maps.Keys(of))
	for _, l := range lines {
		if _, done := first[blocks[l]]; !done {
			first[blocks[l]] = l
			out[l] = use[of[l]-1]
		}
	}
	m.forget(now)
	return out, true
}

// forget отпускает прочитанные ради отчёта месяцы (под mu).
func (m *Meter) forget(now time.Time) {
	for k := range m.months {
		if k != now.Format("2006-01") && !m.dirty[k] {
			delete(m.months, k)
		}
	}
}
