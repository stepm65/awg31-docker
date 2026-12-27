package store

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Сценарии «Что идёт через VPN» (Policy.Scenario) и расписание, которое на время ставит другой.
//
// Расписание не переписывает правила: действующие настройки считаются на каждый момент (PolicyAt),
// а в state.json остаётся то, что выбрал человек.
const (
	ScenarioPick  = "pick"  // только выбранное
	ScenarioRU    = "ru"    // всё, кроме российского
	ScenarioAll   = "all"   // весь трафик
	ScenarioWhite = "white" // белые списки
	SlotPause     = "pause" // только в расписании: VPN на паузе
)

type ruleBlock struct {
	lines []int // номера строк с условиями
	off   int   // сколько из них выключено
	id    string
}

// managedBlocks находит в тексте управляемые блоки: все строки ведут напрямую и есть узнаваемое условие.
func managedBlocks(lines []string) (out []ruleBlock) {
	var cur *ruleBlock
	other := false
	flush := func() {
		if cur != nil && cur.id != "" && !other {
			out = append(out, *cur)
		}
		cur, other = nil, false
	}
	for i, raw := range lines {
		tr := strings.TrimSpace(raw)
		body, off := strings.CutPrefix(tr, "#~")
		switch {
		case tr == "":
			flush()
			continue
		case strings.HasPrefix(tr, "#@"):
			flush()
			cur = &ruleBlock{}
			continue
		case strings.HasPrefix(tr, "#") && !off:
			continue
		}
		single := cur == nil // строка без заголовка — сама себе правило
		if single {
			cur = &ruleBlock{}
		}
		cur.lines = append(cur.lines, i)
		if off {
			cur.off++
		}
		body, _, _ = strings.Cut(body, "#")
		f := strings.Fields(strings.ReplaceAll(body, ",", " "))
		if len(f) != 2 || !slices.Contains([]string{"DIRECT", "BYPASS"}, strings.ToUpper(f[0])) {
			other = true // другое назначение или правило только для части устройств
		} else {
			for _, m := range managed {
				if m.cond.MatchString(strings.ToLower(f[1])) {
					cur.id = m.id
				}
			}
		}
		if single {
			flush()
		}
	}
	flush()
	return out
}

// ScenarioRules включает в тексте управляемый блок сценария id (если его нет — дописывает в конец) и
// выключает остальные управляемые блоки. Номера прежних строк не меняются.
func ScenarioRules(rules, id string) string {
	lines := strings.Split(rules, "\n")
	found := false
	for _, b := range managedBlocks(lines) {
		want := b.id == id
		found = found || want
		if isOff := b.off == len(b.lines); isOff == !want {
			continue
		}
		for _, i := range b.lines {
			body, off := strings.CutPrefix(strings.TrimLeft(lines[i], " \t"), "#~")
			switch {
			case want && off:
				lines[i] = strings.TrimPrefix(body, " ")
			case !want && !off:
				lines[i] = "#~ " + lines[i]
			}
		}
	}
	out := strings.Join(lines, "\n")
	for _, m := range managed {
		if m.id == id && !found {
			if strings.TrimSpace(out) != "" {
				out = strings.TrimRight(out, "\n") + "\n\n"
			} else {
				out = ""
			}
			out += m.text
		}
	}
	return out
}

// WithScenario — настройки с выбранным сценарием.
func (p Policy) WithScenario(id string) Policy {
	p.Rules, p.Enabled, p.Scenario, p.DefaultAction = ScenarioRules(p.Rules, id), true, id, "proxy"
	if id == ScenarioPick {
		p.DefaultAction = "direct"
	}
	return p
}

// ScenarioNow — какому сценарию соответствуют настройки, даже если его ни разу не выбирали.
func (p Policy) ScenarioNow() string {
	if !p.Enabled {
		return ScenarioAll
	}
	if p.DefaultAction == "direct" {
		return ScenarioPick
	}
	now := ScenarioAll
	for _, b := range managedBlocks(strings.Split(p.Rules, "\n")) {
		if b.off < len(b.lines) {
			if b.id == ScenarioWhite {
				return ScenarioWhite
			}
			now = b.id
		}
	}
	return now
}

// ---------- расписание ----------

// MaxSlots — сколько строк в расписании.
const MaxSlots = 16

// Slot — строка расписания. From и To — «ЧЧ:ММ» по часам роутера; To не позже From значит «до
// следующего дня». Дни относятся к началу.
type Slot struct {
	Days string `json:"days"` // all | work | weekend
	From string `json:"from"`
	To   string `json:"to"`
	What string `json:"what"` // сценарий или pause
}

func clock(s string) (h, m int, ok bool) {
	t, err := time.Parse("15:04", s)
	return t.Hour(), t.Minute(), err == nil && len(s) == 5
}

// ValidateSchedule проверяет расписание.
func ValidateSchedule(list []Slot) error {
	if len(list) > MaxSlots {
		return fmt.Errorf("в расписании не больше %d строк", MaxSlots)
	}
	for i, s := range list {
		_, _, ok1 := clock(s.From)
		_, _, ok2 := clock(s.To)
		switch {
		case !ok1 || !ok2:
			return fmt.Errorf("расписание, строка %d: время — часы и минуты, например 09:00", i+1)
		case s.From == s.To:
			return fmt.Errorf("расписание, строка %d: начало и конец совпадают", i+1)
		case !slices.Contains([]string{"all", "work", "weekend"}, s.Days):
			return fmt.Errorf("расписание, строка %d: неизвестные дни", i+1)
		case s.What != SlotPause && (s.What == "" || !slices.Contains(Scenarios, s.What)):
			return fmt.Errorf("расписание, строка %d: неизвестный сценарий", i+1)
		}
	}
	return nil
}

func (s Slot) on(d time.Weekday) bool {
	weekend := d == time.Saturday || d == time.Sunday
	return s.Days == "all" || (s.Days == "weekend") == weekend
}

// span — промежуток строки, который начинается в день day.
func (s Slot) span(day time.Time) (from, to time.Time, ok bool) {
	h1, m1, ok1 := clock(s.From)
	h2, m2, ok2 := clock(s.To)
	if !ok1 || !ok2 || !s.on(day.Weekday()) {
		return from, to, false
	}
	y, mo, d := day.Date()
	from = time.Date(y, mo, d, h1, m1, 0, 0, day.Location())
	if h2*60+m2 <= h1*60+m1 {
		d++
	}
	return from, time.Date(y, mo, d, h2, m2, 0, 0, day.Location()), true
}

// clockReady — часы роутера идут: после включения без интернета там 1970 год или дата сборки прошивки.
func clockReady(now time.Time) bool { return now.Year() >= 2026 }

// SlotAt — какая строка расписания действует сейчас и до какого времени. При пересечении — верхняя.
func (s State) SlotAt(now time.Time) (Slot, time.Time, bool) {
	if !clockReady(now) || (now.Before(s.ScheduleOff) && s.ScheduleOff.Sub(now) <= 24*time.Hour) {
		return Slot{}, time.Time{}, false
	}
	for _, x := range s.Schedule {
		for _, back := range []int{0, -1} {
			if from, to, ok := x.span(now.AddDate(0, 0, back)); ok && !now.Before(from) && now.Before(to) {
				return x, to, true
			}
		}
	}
	return Slot{}, time.Time{}, false
}

// PolicyAt — действующие настройки: сохранённые или со сценарием из расписания.
func (s State) PolicyAt(now time.Time) Policy {
	p := s.PolicySettings()
	if x, _, ok := s.SlotAt(now); ok && x.What != SlotPause {
		return p.WithScenario(x.What)
	}
	return p
}

// GeoRules — правила вместе с теми, что включит расписание: базы для них скачиваются заранее.
func (s State) GeoRules(rules string) string {
	for _, m := range managed {
		if slices.ContainsFunc(s.Schedule, func(x Slot) bool { return x.What == m.id }) {
			rules = strings.TrimRight(rules, "\n") + "\n\n" + m.text
		}
	}
	return rules
}

// ---------- временный режим устройства ----------

// MaxDeviceTerm — самый долгий временный режим. Если до конца осталось больше, сбились часы.
const MaxDeviceTerm = 24 * time.Hour

// ModeAt — действующий режим устройства: временный по истечении срока сменяется прежним.
func (d Device) ModeAt(now time.Time) string {
	if d.Until.IsZero() || (now.Before(d.Until) && d.Until.Sub(now) <= MaxDeviceTerm+time.Hour) {
		return d.Mode
	}
	return d.Back
}

// Settle убирает из справочника истёкшие сроки. Возвращает true, если что-то изменилось.
func (s *State) Settle(now time.Time) (changed bool) {
	if !clockReady(now) {
		return false
	}
	for i, d := range s.Devices {
		if !d.Until.IsZero() && !now.Before(d.Until) {
			s.Devices[i].Mode, s.Devices[i].Back, s.Devices[i].Until = d.Back, "", time.Time{}
			changed = true
		}
	}
	return changed
}
