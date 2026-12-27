package web

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"awg31/internal/policy"
	"awg31/internal/store"
)

func pausableEnv(t *testing.T) (*env, *policy.Engine) {
	var eng *policy.Engine
	e := groupsEnv(t, true, func(c *Config) {
		eng = &policy.Engine{Store: c.Store, Tunnels: c.Tunnels, Runner: &fakeRunner{}, Dir: t.TempDir()}
		c.Policy = eng
	})
	e.setup()
	return e, eng
}

func TestPauseAPI(t *testing.T) {
	e, eng := pausableEnv(t)
	if code, _, _ := e.do("PUT", "/api/pause", map[string]int{"minutes": 7}, nil); code != 400 {
		t.Fatalf("7 минут: %d", code)
	}
	if code, _, raw := e.do("PUT", "/api/pause", map[string]int{"minutes": 15}, nil); code != 200 {
		t.Fatalf("пауза: %d %s", code, raw)
	}
	on, until := eng.Paused()
	if left := time.Until(until); !on || left < 14*time.Minute || left > 15*time.Minute {
		t.Fatalf("пауза: %v до %v", on, until)
	}
	_, m, _ := e.do("GET", "/api/status", nil, nil)
	if p, ok := m["pause"].(map[string]any); !ok || p["forever"] != false {
		t.Fatalf("в состоянии: %v", m["pause"])
	}
	resp, err := e.backup(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if strings.Contains(string(openCopy(t, raw)), `"pause"`) {
		t.Fatal("пауза попала в резервную копию")
	}
	if code, _, _ := e.do("DELETE", "/api/pause", nil, nil); code != 200 {
		t.Fatalf("снять: %d", code)
	}
	if on, _ := eng.Paused(); on || e.st.Snapshot().Pause != nil {
		t.Fatal("пауза осталась")
	}
	plain := newEnv(t)
	plain.setup()
	if code, _, _ := plain.do("PUT", "/api/pause", map[string]int{"minutes": 0}, nil); code != http.StatusConflict {
		t.Fatalf("без шлюза: %d", code)
	}
}

func TestDeviceModeAPI(t *testing.T) {
	e, eng := pausableEnv(t)
	e.do("PUT", "/api/profiles/LV", map[string]string{"content": goodConf()}, nil)
	put := func(mode string) (int, string) {
		code, _, raw := e.do("PUT", "/api/devices", map[string]any{"devices": []store.Device{{ID: "d1", Name: "PC", Addr: "192.168.88.20", Kind: "pc", Mode: mode}}}, nil)
		return code, raw
	}
	for _, bad := range []string{"vpn@NL", "vpn@", "PROXY", "vpn@a b"} {
		if code, raw := put(bad); code != 400 {
			t.Errorf("%q принят: %d %s", bad, code, raw)
		}
	}
	if code, raw := put("vpn@LV"); code != 200 || len(eng.DeviceAddrs()) != 1 {
		t.Fatalf("режим: %d %s", code, raw)
	}
	if _, m, raw := e.do("GET", "/api/usage/profile/LV", nil, nil); len(m["devices"].([]any)) != 1 {
		t.Fatalf("при удалении туннеля устройство не названо: %s", raw)
	}
	e.do("DELETE", "/api/profiles/LV", nil, nil)
	if code, raw := put("vpn@LV"); code != 200 {
		t.Fatalf("старая ссылка мешает сохранить справочник: %d %s", code, raw)
	}
}

func TestScenarioFollowsDefaultAction(t *testing.T) {
	e, _ := pausableEnv(t)
	put := func(scenario, def string) (int, string) {
		p := e.st.Snapshot().PolicySettings()
		p.Scenario, p.DefaultAction = scenario, def
		code, _, _ := e.do("PUT", "/api/policy", p, nil)
		return code, e.st.Snapshot().PolicySettings().Scenario
	}
	if code, got := put("ru", "proxy"); code != 200 || got != "ru" || !e.st.Snapshot().PolicySettings().WholeLAN() {
		t.Fatalf("ru: %d %q", code, got)
	}
	if _, got := put("ru", "direct"); got != "" { // «остальной трафик» поменяли на странице «Правила»
		t.Fatalf("сценарий пережил смену: %q", got)
	}
	if code, _ := put("nope", "proxy"); code != 400 {
		t.Fatalf("неизвестный сценарий: %d", code)
	}
}

func TestSpeedMeasuresAndFallsBack(t *testing.T) {
	block := make([]byte, 64<<10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			http.Error(w, "нет", http.StatusForbidden)
			return
		}
		for range 400 { // ~8 МБ за полсекунды на соединение
			if _, err := w.Write(block); err != nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}))
	defer srv.Close()
	e := newEnv(t)
	e.setup()
	e.srv.speed.loopback = true
	e.srv.speed.direct = []speedSource{{"bad", srv.URL + "/bad"}, {"good", srv.URL + "/file"}}
	code, m, raw := e.do("POST", "/api/speed", map[string]string{"name": ""}, nil)
	if code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	res := m["results"].([]any)[0].(map[string]any)
	if res["server"] != "good" || res["bps"].(float64) < 1e6 || res["ping_ms"].(float64) < 1 {
		t.Fatalf("замер: %v", res)
	}
	if code, _, _ := e.do("POST", "/api/speed", map[string]string{"name": "LV"}, nil); code != http.StatusConflict {
		t.Fatalf("неподнятый туннель: %d", code)
	}
	bad := measureSpeed(context.Background(), func(ctx context.Context, a string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", a)
	}, []speedSource{{"bad", srv.URL + "/bad"}})
	if bad.Error == "" {
		t.Fatal("отказ сервера не замечен")
	}
}
