package store

import (
	"strings"
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, time.UTC)
	if err != nil {
		panic(err)
	}
	return t
}

func TestScenarioRulesKeepOwnRules(t *testing.T) {
	own := "#@ YouTube | youtube\nPROXY geosite:iplist:youtube.com\n\nDIRECT domain:bank.example\n#@ RU TV\nDIRECT geoip:ru src=@tv\n"
	p := Policy{Rules: own, DefaultAction: "direct"}
	if p.ScenarioNow() != ScenarioAll || (Policy{Rules: own, DefaultAction: "direct", Enabled: true}).ScenarioNow() != ScenarioPick {
		t.Fatal("сценарий без выбора")
	}
	for _, id := range []string{ScenarioRU, ScenarioWhite, ScenarioAll, ScenarioRU, ScenarioPick, ScenarioWhite} {
		p = p.WithScenario(id)
		if p.ScenarioNow() != id || !strings.HasPrefix(p.Rules, own) || strings.Count(p.Rules, "geoip:loyalsoldier:ru\n") > 1 {
			t.Fatalf("%s -> %s:\n%s", id, p.ScenarioNow(), p.Rules)
		}
	}
	if !strings.Contains(p.Rules, "\n#~ DIRECT geoip:loyalsoldier:ru\n") || !strings.Contains(p.Rules, "\nDIRECT geoip:runetfreedom:ru-whitelist\n") {
		t.Fatalf("блоки:\n%s", p.Rules)
	}
	// правило без заголовка и прежний вид тега без источника тоже узнаются
	q := Policy{Rules: "DIRECT geoip:ru", DefaultAction: "proxy", Enabled: true}
	if q.ScenarioNow() != ScenarioRU || q.WithScenario(ScenarioAll).Rules != "#~ DIRECT geoip:ru" || q.WithScenario(ScenarioAll).WithScenario(ScenarioRU).Rules != "DIRECT geoip:ru" {
		t.Fatalf("без заголовка: %q", q.WithScenario(ScenarioAll).Rules)
	}
}

func TestScheduleSlots(t *testing.T) {
	st := State{Schedule: []Slot{{"work", "09:00", "18:00", "all"}, {"all", "23:00", "06:00", SlotPause}, {"weekend", "10:00", "11:00", "white"}, {"all", "08:00", "20:00", "ru"}}}
	for when, want := range map[string]string{
		"2026-12-28 08:59": "ru", "2026-12-28 09:00": "all 18:00", "2026-12-28 17:59": "all", "2026-12-28 18:00": "ru 20:00",
		"2026-12-28 21:00": "", "2026-12-28 23:30": "pause 06:00", "2026-12-29 05:59": "pause 06:00", "2026-12-29 06:00": "",
		"2026-12-27 10:30": "white 11:00", "2026-12-27 12:00": "ru",
	} {
		x, end, ok := st.SlotAt(at(when))
		got := ""
		if ok {
			got = x.What
			if strings.Contains(want, " ") {
				got += " " + end.Format("15:04")
			}
		}
		if got != want {
			t.Errorf("%s: %q вместо %q", when, got, want)
		}
	}
	// ночная строка для выходных начинается в субботу и воскресенье и кончается утром следующего дня
	n := State{Schedule: []Slot{{"weekend", "22:00", "07:00", "all"}}}
	for when, want := range map[string]bool{"2026-12-25 23:00": false, "2026-12-26 06:00": false, "2026-12-26 23:00": true, "2026-12-28 06:00": true, "2026-12-28 23:00": false} {
		if _, _, ok := n.SlotAt(at(when)); ok != want {
			t.Errorf("выходные, %s: %v", when, ok)
		}
	}
	st.ScheduleOff = at("2026-12-28 18:00")
	if _, _, ok := st.SlotAt(at("2026-12-28 12:00")); ok {
		t.Error("отложенное расписание действует")
	}
	if x, _, _ := st.SlotAt(at("2026-12-28 18:00")); x.What != "ru" {
		t.Error("после отсрочки расписание не вернулось")
	}
	if _, _, ok := (State{Schedule: st.Schedule}).SlotAt(at("1970-01-01 09:30")); ok {
		t.Error("расписание работает при неверных часах")
	}
	base := State{Policy: &Policy{DefaultAction: "direct", Enabled: true, Rules: "PROXY domain:a.example\n", Scenario: "pick"}, Schedule: []Slot{{"all", "09:00", "10:00", "white"}}}
	if p := base.PolicyAt(at("2026-12-28 09:30")); p.Scenario != "white" || !p.WholeLAN() || !strings.Contains(p.Rules, "ru-whitelist") {
		t.Fatalf("по расписанию: %+v", p)
	}
	if p := base.PolicyAt(at("2026-12-28 11:30")); p.Scenario != "pick" || p.Rules != base.Policy.Rules || !strings.Contains(base.GeoRules(p.Rules), "roscomvpn:whitelist") {
		t.Fatalf("вне расписания: %+v", p)
	}
	for _, bad := range []Slot{{"mon", "09:00", "10:00", "all"}, {"all", "9:00", "10:00", "all"}, {"all", "09:00", "25:00", "all"}, {"all", "09:00", "09:00", "all"}, {"all", "09:00", "10:00", ""}, {"all", "09:00", "10:00", "x"}} {
		if ValidateSchedule([]Slot{bad}) == nil {
			t.Errorf("принято: %+v", bad)
		}
	}
	if err := ValidateSchedule(st.Schedule); err != nil {
		t.Error(err)
	}
}

func TestTemporaryDeviceMode(t *testing.T) {
	now := at("2026-12-28 12:00")
	d := Device{ID: "d1", Mode: "vpn", Back: "direct", Until: now.Add(time.Hour)}
	if d.ModeAt(now) != "vpn" || d.ModeAt(now.Add(time.Hour)) != "direct" || d.ModeAt(at("1970-01-01 00:00")) != "direct" {
		t.Fatal("режим по времени")
	}
	st := State{Devices: []Device{d}}
	if st.Settle(now) || st.Settle(at("1970-01-01 00:00")) || !st.Settle(now.Add(2*time.Hour)) {
		t.Fatal("когда убирать срок")
	}
	if x := st.Devices[0]; x.Mode != "direct" || x.Back != "" || !x.Until.IsZero() {
		t.Fatalf("после срока: %+v", x)
	}
}
