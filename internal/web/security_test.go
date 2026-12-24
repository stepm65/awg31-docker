package web

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"awg31/internal/store"
)

func TestBackupNeedsPassword(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	_ = e.st.WriteProfile("main", goodConf())
	if code, _, raw := e.do("GET", "/api/backup", nil, nil); code == 200 && strings.Contains(raw, "PrivateKey") {
		t.Fatalf("копия отдана без пароля: %d", code)
	}
	resp, err := e.backup("wrong password!!")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || strings.Contains(string(raw), "PrivateKey") {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
}

// Пачка одновременных запросов не должна проверить больше паролей, чем позволяет лимит.
func TestLoginLimitHoldsForParallelRequests(t *testing.T) {
	e := newEnv(t)
	e.setup()
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := http.Post(e.ts.URL+"/api/auth/login", "application/json", strings.NewReader(`{"user":"admin","password":"guess-guess-guess"}`))
			if err != nil {
				return
			}
			resp.Body.Close()
			mu.Lock()
			codes[resp.StatusCode]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[http.StatusUnauthorized] > 4 || codes[http.StatusTooManyRequests] < 20 {
		t.Fatalf("ответы: %v", codes)
	}
	if len(e.srv.pwQueue) != 0 {
		t.Errorf("очередь не освобождена: %v", e.srv.pwQueue)
	}
}

func TestLimitKeyGroupsIPv6Network(t *testing.T) {
	if limitKey("2001:db8:1:2::1") != limitKey("2001:db8:1:2:ffff::9") || limitKey("2001:db8:1:2::1") == limitKey("2001:db8:1:3::1") {
		t.Error("IPv6 считается по сети /64")
	}
	if limitKey("::ffff:10.0.0.1") != "10.0.0.1" || limitKey("10.0.0.1") == limitKey("10.0.0.2") {
		t.Error("IPv4 считается по адресу")
	}
}

// Сохранённые пароль роутера и токен подписки не уходят на другой сервер.
func TestSavedSecretsStayWithTheirServer(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	_ = e.st.WriteProfile("main", goodConf())
	_ = e.st.Update(func(s *store.State) error {
		r := store.DefaultRouter()
		r.Mode, r.URL, r.User, r.Pass = store.RouterAddressList, "https://192.168.88.1", "awg31", "router-secret"
		s.Router = &r
		s.Subs["main"] = store.Sub{URL: "https://panel.example/sub/a/tok", Token: "sub-secret"}
		return nil
	})
	in := e.st.Snapshot().RouterSettings()
	in.Pass, in.URL = "", "https://evil.example"
	for _, call := range [][2]string{{"PUT", "/api/router"}, {"POST", "/api/router/test"}} {
		if code, _, raw := e.do(call[0], call[1], in, nil); code != http.StatusBadRequest || !strings.Contains(raw, "заново") {
			t.Errorf("%v: %d %s", call, code, raw)
		}
	}
	in.URL = "https://192.168.88.1:443"
	if code, _, raw := e.do("PUT", "/api/router", in, nil); code != 200 || e.st.Snapshot().RouterSettings().Pass != "router-secret" {
		t.Errorf("тот же роутер: %d %s", code, raw)
	}
	sub := map[string]any{"url": "https://evil.example/sub/a/tok"}
	if code, _, raw := e.do("PUT", "/api/subscriptions/main", sub, nil); code != http.StatusBadRequest {
		t.Errorf("другой сервер подписки: %d %s", code, raw)
	}
	sub["clear_token"] = true
	if code, _, raw := e.do("PUT", "/api/subscriptions/main", sub, nil); code != 200 || e.st.Snapshot().Subs["main"].Token != "" {
		t.Errorf("с удалением токена: %d %s", code, raw)
	}
}

// Копия проверяется теми же правилами, что и ввод в интерфейсе.
func TestRestoreValidatesAllSettings(t *testing.T) {
	bad := map[string]string{
		"правила":     `{"policy":{"default_action":"proxy","rules":"НЕЧТО x"}}`,
		"база http":   `{"policy":{"default_action":"proxy","geosite_url":"http://10.0.0.1/x"}}`,
		"роутер":      `{"router":{"mode":"address_list","url":"http://evil.example","user":"a","address_list":"x","dynamic_min":60}}`,
		"проба":       `{"failover":{"mode":"standby","trigger":"probe","interval_sec":0}}`,
		"подписка":    `{"subs":{"main":{"url":"http://evil.example/x"}}}`,
		"имя профиля": `{"subs":{"../x":{"url":"https://evil.example/x"}}}`,
		"пин":         `{"subs":{"main":{"url":"https://evil.example/x","pin_sha256":"zz"}}}`,
	}
	for name, js := range bad {
		var b backupFile
		if err := json.Unmarshal([]byte(`{"state":`+js+`}`), &b); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := checkBackup(b, false); err == nil {
			t.Errorf("%s: копия принята", name)
		}
	}
	pol, ro, fo := store.DefaultPolicy(), store.DefaultRouter(), store.DefaultFailover()
	if err := checkBackup(backupFile{State: store.State{Policy: &pol, Router: &ro, Failover: &fo}}, false); err != nil {
		t.Errorf("настройки по умолчанию: %v", err)
	}
}

func TestNetworkInboundAPI(t *testing.T) {
	e := policyEnv(t, true)
	if code, _, _ := e.do("PUT", "/api/network", map[string]any{"tunnel_inbound": true}, nil); code != http.StatusUnauthorized {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	allowed := func() any {
		_, m, _ := e.do("GET", "/api/status", nil, nil)
		return m["network"].(map[string]any)["inbound_allowed"]
	}
	if allowed() != false {
		t.Fatal("по умолчанию закрыто")
	}
	if code, _, raw := e.do("PUT", "/api/network", map[string]any{"tunnel_inbound": true}, nil); code != 200 || allowed() != true || !e.st.Snapshot().TunnelInbound {
		t.Fatalf("включить: %d %s", code, raw)
	}
	if code, _, _ := e.do("PUT", "/api/network", map[string]any{}, nil); code != http.StatusBadRequest || allowed() != true {
		t.Fatalf("пустой запрос: %d", code)
	}
	// настройка входит в копию и возвращается вместе с ней
	resp, err := e.backup("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if code, _, _ := e.do("PUT", "/api/network", map[string]any{"tunnel_inbound": false}, nil); code != 200 || allowed() != false {
		t.Fatalf("выключить: %d", code)
	}
	if code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup": json.RawMessage(raw)}, nil); code != 200 || allowed() != true {
		t.Fatalf("из копии: %d %s", code, body)
	}
}
