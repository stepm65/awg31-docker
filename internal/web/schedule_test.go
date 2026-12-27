package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"awg31/internal/store"
)

func TestScenarioAndScheduleAPI(t *testing.T) {
	e, eng := pausableEnv(t)
	now := time.Now()
	from, to := now.Add(-time.Hour).Format("15:04"), now.Add(time.Hour).Format("15:04")
	view := func() (v scenarioView) {
		t.Helper()
		_, _, raw := e.do("GET", "/api/policy", nil, nil)
		var p struct{ Scenario scenarioView }
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		return p.Scenario
	}
	if code, _, raw := e.do("POST", "/api/policy/scenario", map[string]string{"id": "nope"}, nil); code != 400 {
		t.Fatalf("%d %s", code, raw)
	}
	if code, _, raw := e.do("POST", "/api/policy/scenario", map[string]string{"id": "pick"}, nil); code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	if v := view(); v.Now != "pick" || v.Base != "pick" || !v.Until.IsZero() {
		t.Fatalf("%+v", v)
	}
	put := func(s ...store.Slot) (int, string) {
		code, _, raw := e.do("PUT", "/api/schedule", map[string]any{"schedule": s}, nil)
		return code, raw
	}
	if code, _ := put(store.Slot{Days: "all", From: "09:00", To: "09:00", What: "all"}); code != 400 {
		t.Fatal(code)
	}
	if code, raw := put(store.Slot{Days: "all", From: from, To: to, What: "all"}); code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	if v := view(); v.Now != "all" || v.Base != "pick" || v.Until.IsZero() || eng.Stats().Default != "proxy" {
		t.Fatalf("%+v %+v", v, eng.Stats())
	}
	// выбор человека сильнее расписания до конца строки
	e.do("POST", "/api/policy/scenario", map[string]string{"id": "ru"}, nil)
	if v := view(); v.Now != "ru" || v.Base != "ru" || v.SkipUntil.IsZero() {
		t.Fatalf("%+v", v)
	}
	// новое расписание действует сразу; пауза по расписанию снимается вручную
	put(store.Slot{Days: "all", From: from, To: to, What: store.SlotPause})
	if on, _ := eng.Paused(); !on || view().Now != "pause" {
		t.Fatal("пауза по расписанию не началась")
	}
	_, m, _ := e.do("GET", "/api/status", nil, nil)
	if p, _ := m["pause"].(map[string]any); p == nil || p["scheduled"] != true || p["forever"] != false {
		t.Fatalf("%v", m["pause"])
	}
	e.do("DELETE", "/api/pause", nil, nil)
	if on, _ := eng.Paused(); on || view().Now != "ru" {
		t.Fatal("пауза по расписанию не снялась")
	}
	if code, _, raw := e.do("GET", "/api/policy/hints", nil, nil); code != 200 || !strings.Contains(raw, `"hints":[]`) {
		t.Fatalf("%d %s", code, raw)
	}
	if code, _, raw := e.do("GET", "/api/traffic?range=7", nil, nil); code != 200 || !strings.Contains(raw, `"days":[]`) {
		t.Fatalf("%d %s", code, raw)
	}
	plain := newEnv(t)
	plain.setup()
	if code, _, _ := plain.do("PUT", "/api/schedule", map[string]any{"schedule": []store.Slot{{Days: "all", From: from, To: to, What: "all"}}}, nil); code != 409 {
		t.Fatal(code)
	}
}

func TestDeviceTermAPI(t *testing.T) {
	e, _ := pausableEnv(t)
	put := func(d map[string]any) store.Device {
		t.Helper()
		d["id"], d["name"], d["addr"], d["kind"] = "d1", "TV", "192.168.88.20", "tv"
		if code, _, raw := e.do("PUT", "/api/devices", map[string]any{"devices": []any{d}}, nil); code != 200 {
			t.Fatalf("%d %s", code, raw)
		}
		return e.st.Snapshot().Devices[0]
	}
	d := put(map[string]any{"mode": "direct"})
	if !d.Until.IsZero() {
		t.Fatalf("%+v", d)
	}
	d = put(map[string]any{"mode": "vpn", "term": "120"})
	if left := time.Until(d.Until); d.Back != "direct" || left < 119*time.Minute || left > 2*time.Hour {
		t.Fatalf("%+v", d)
	}
	until := d.Until
	if d = put(map[string]any{"mode": "vpn"}); !d.Until.Equal(until) || d.Back != "direct" {
		t.Fatalf("сохранение без изменений сбросило срок: %+v", d)
	}
	if d = put(map[string]any{"mode": "", "term": "morning"}); d.Back != "direct" || d.Until.Local().Hour() != 7 || time.Until(d.Until) > 24*time.Hour {
		t.Fatalf("прежний режим сам был временным: %+v", d)
	}
	if d = put(map[string]any{"mode": "direct"}); !d.Until.IsZero() || d.Back != "" {
		t.Fatalf("вернуть сейчас: %+v", d)
	}
	if code, _, _ := e.do("PUT", "/api/devices", map[string]any{"devices": []any{map[string]any{"name": "a", "addr": "192.168.88.21", "mode": "vpn", "term": "5"}}}, nil); code != 400 {
		t.Fatal(code)
	}
}
