package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"awg31/internal/store"
	"awg31/internal/update"
)

func TestUsageListsWhatDependsOnTheTarget(t *testing.T) {
	e := policyEnv(t, true)
	if code, _, _ := e.do("GET", "/api/usage/profile/main", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	_ = e.st.WriteProfile("main", goodConf())
	_ = e.st.Update(func(s *store.State) error {
		s.Primary = "main"
		s.Subs = map[string]store.Sub{"main": {URL: "https://panel.example/sub/x"}}
		s.Groups = []store.Group{{Name: "pool", Mode: "balance", Members: []store.GroupMember{{Name: "main"}}}}
		s.Devices = []store.Device{{ID: "pc", Name: "PC", Addr: "10.0.0.2"}, {ID: "pc2", Name: "PC2", Addr: "10.0.0.3"}}
		p := store.DefaultPolicy()
		p.Rules = "#@ Видео\nPROXY@main video.example\nPROXY@pool chat.example\nDIRECT game.example src=@pc,@pc2\n#~ PROXY@main off.example\n"
		s.Policy = &p
		return nil
	})
	get := func(path string) map[string]any {
		t.Helper()
		code, m, raw := e.do("GET", "/api/usage/"+path, nil, nil)
		if code != 200 {
			t.Fatalf("%s: %d %s", path, code, raw)
		}
		return m
	}
	m := get("profile/main")
	rules := m["rules"].([]any)
	if len(rules) != 1 || rules[0].(map[string]any)["name"] != "Видео" || rules[0].(map[string]any)["line"] != 2.0 ||
		len(m["groups"].([]any)) != 1 || m["primary"] != true || m["subscription"] != true || m["up"] != false {
		t.Fatalf("профиль: %+v", m)
	}
	if m = get("group/pool"); len(m["rules"].([]any)) != 1 || m["primary"] != false {
		t.Fatalf("группа: %+v", m)
	}
	if m = get("device/pc"); len(m["rules"].([]any)) != 1 {
		t.Fatalf("устройство: %+v", m)
	}
	if m = get("device/p"); len(m["rules"].([]any)) != 0 {
		t.Fatalf("часть имени не считается: %+v", m)
	}
	if code, _, _ := e.do("GET", "/api/usage/other/main", nil, nil); code != http.StatusNotFound {
		t.Fatalf("неизвестный вид: %d", code)
	}
	if code, _, _ := e.do("GET", "/api/usage/profile/a%20b", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("плохое имя: %d", code)
	}
}

func TestUpdateEndpoints(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"tag_name":"v0.9.12","assets":[{"name":"SHA256SUMS","state":"uploaded"}]}`)
	}))
	defer gh.Close()
	e := newEnv(t, func(c *Config) { c.Update = &update.Checker{Store: c.Store, Current: "0.9.11", URL: gh.URL} })
	if code, _, _ := e.do("POST", "/api/update/check", map[string]any{}, nil); code != http.StatusUnauthorized {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	if code, m, raw := e.do("POST", "/api/update/check", map[string]any{}, nil); code != 200 || m["available"] != true || m["latest"] != "0.9.12" {
		t.Fatalf("%d %s", code, raw)
	}
	_, m, _ := e.do("GET", "/api/status", nil, nil)
	if u, _ := m["update"].(map[string]any); u == nil || u["available"] != true {
		t.Fatalf("status: %+v", m["update"])
	}
	if code, m, _ := e.do("PUT", "/api/update", map[string]any{"enabled": false}, nil); code != 200 || m["enabled"] != false || m["available"] != false {
		t.Fatalf("выключение: %d %+v", code, m)
	}
	if code, _, _ := e.do("POST", "/api/update/check", map[string]any{}, nil); code != http.StatusBadGateway {
		t.Fatalf("выключенная проверка: %d", code)
	}
}

func TestPolicyTestReturnsTrace(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	_ = e.st.Update(func(s *store.State) error {
		p := store.DefaultPolicy()
		p.Enabled, p.Rules = true, "DROP ads.example\n"
		s.Policy = &p
		return nil
	})
	_ = e.srv.cfg.Policy.Reload()
	_, m, raw := e.do("POST", "/api/policy/test", map[string]any{"query": "x.ads.example"}, nil)
	steps, _ := m["steps"].([]any)
	exit, _ := m["exit"].(map[string]any)
	if len(steps) != 1 || exit["kind"] != "drop" || m["action"] != "DROP" {
		t.Fatalf("%s", raw)
	}
}
