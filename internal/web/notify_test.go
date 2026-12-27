package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"awg31/internal/notify"
	"awg31/internal/store"
)

const (
	ntToken = "123456789:AAEhBP0av28Gw4gK_xqzTj8h1abcDEFGHIJ"
	ntHook  = "https://hooks.example.com/services/ZXCVBNM1234567890secret"
)

// ntReceiver запоминает тела запросов, пришедших на «Telegram».
type ntReceiver struct {
	mu     sync.Mutex
	paths  []string
	bodies []string
	code   int
}

func (r *ntReceiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	raw, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.paths, r.bodies = append(r.paths, req.URL.Path), append(r.bodies, string(raw))
	code := r.code
	r.mu.Unlock()
	if code == 0 {
		code = 200
	}
	w.WriteHeader(code)
	if code != 200 {
		_, _ = io.WriteString(w, `{"ok":false,"description":"Bad Request: chat not found"}`)
	}
}

func notifyEnv(t *testing.T, rc *ntReceiver) *env {
	t.Helper()
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	return newEnv(t, func(c *Config) {
		c.Notify = &notify.Notifier{Store: c.Store, AllowLoopback: true, TelegramBase: srv.URL}
	})
}

func TestNotifyAPIRequiresLogin(t *testing.T) {
	e := notifyEnv(t, &ntReceiver{})
	for _, r := range [][2]string{{"GET", "/api/notify"}, {"PUT", "/api/notify"}, {"POST", "/api/notify/test"}} {
		if code, _, _ := e.do(r[0], r[1], map[string]any{}, nil); code != http.StatusUnauthorized {
			t.Errorf("%s %s без входа: %d", r[0], r[1], code)
		}
	}
}

func TestNotifySecretsNeverReturned(t *testing.T) {
	e := notifyEnv(t, &ntReceiver{})
	e.setup()
	code, _, raw := e.do("PUT", "/api/notify", map[string]any{"enabled": true, "kind": "telegram", "token": ntToken, "chat_id": "-100500", "name": "R1", "lang": "en"}, nil)
	if code != 200 {
		t.Fatalf("сохранение: %d %s", code, raw)
	}
	if strings.Contains(raw, ntToken) || strings.Contains(raw, "AAEhBP") {
		t.Fatalf("токен в ответе PUT: %s", raw)
	}
	code, v, raw := e.do("GET", "/api/notify", nil, nil)
	if code != 200 || strings.Contains(raw, "AAEhBP") {
		t.Fatalf("GET: %d %s", code, raw)
	}
	set := v["settings"].(map[string]any)
	if set["token_set"] != true || set["chat_id"] != "-100500" || set["kind"] != "telegram" || set["enabled"] != true || set["lang"] != "en" {
		t.Errorf("настройки: %v", set)
	}
	if _, ok := set["token"]; ok {
		t.Error("в ответе есть поле token")
	}
	if got := e.st.Snapshot().NotifySettings(); got.Token != ntToken {
		t.Error("токен не сохранён в состоянии")
	}

	// пустой токен в запросе — оставить прежний
	if code, _, raw := e.do("PUT", "/api/notify", map[string]any{"enabled": true, "kind": "telegram", "chat_id": "-100777", "lang": "ru"}, nil); code != 200 {
		t.Fatalf("повторное сохранение: %d %s", code, raw)
	}
	if got := e.st.Snapshot().NotifySettings(); got.Token != ntToken || got.ChatID != "-100777" {
		t.Errorf("после сохранения без токена: %+v", got)
	}

	// адрес приёма: в ответе только замаскированный
	code, _, raw = e.do("PUT", "/api/notify", map[string]any{"enabled": true, "kind": "json", "url": ntHook}, nil)
	if code != 200 || strings.Contains(raw, "ZXCVBNM1234567890secret") {
		t.Fatalf("json: %d %s", code, raw)
	}
	_, v, raw = e.do("GET", "/api/notify", nil, nil)
	set = v["settings"].(map[string]any)
	if strings.Contains(raw, "ZXCVBNM") || set["url_set"] != true || !strings.HasPrefix(set["url_masked"].(string), "https://hooks.example.com/") {
		t.Errorf("адрес: %s", raw)
	}
	// смена вида сбрасывает секреты прежнего вида
	got := e.st.Snapshot().NotifySettings()
	if got.Token != "" || got.ChatID != "" || got.URL != ntHook {
		t.Errorf("после смены на json: %+v", got)
	}
	if code, _, _ := e.do("PUT", "/api/notify", map[string]any{"enabled": false, "kind": "telegram"}, nil); code != 200 {
		t.Fatal("выключенные настройки сохраняются")
	}
	if got := e.st.Snapshot().NotifySettings(); got.URL != "" {
		t.Errorf("адрес должен сброситься при смене на telegram: %+v", got)
	}
}

func TestNotifyValidation(t *testing.T) {
	e := notifyEnv(t, &ntReceiver{})
	e.setup()
	bad := []map[string]any{
		{"enabled": true, "kind": "telegram", "token": "abc", "chat_id": "1"},
		{"enabled": true, "kind": "telegram", "token": ntToken, "chat_id": "мой чат"},
		{"enabled": true, "kind": "json", "url": "http://example.com/x"},
		{"enabled": true, "kind": "json", "url": "https://127.0.0.1/x"},
		{"enabled": true, "kind": "text", "url": "https://169.254.169.254/latest"},
		{"enabled": true, "kind": "json"},
		{"enabled": true, "kind": "sms"},
		{"enabled": false, "kind": "telegram", "lang": "de"},
		{"enabled": false, "kind": "telegram", "mute": []string{"bogus"}},
	}
	for i, b := range bad {
		if code, _, raw := e.do("PUT", "/api/notify", b, nil); code != http.StatusBadRequest {
			t.Errorf("случай %d: код %d, %s", i, code, raw)
		}
	}
	if e.st.Snapshot().Notify != nil {
		t.Fatal("после отказов настройки не должны сохраняться")
	}
	// в логе и ответе при отказе нет секретов
	_, _, raw := e.do("PUT", "/api/notify", map[string]any{"enabled": true, "kind": "json", "url": "http://example.com/topsecret"}, nil)
	if strings.Contains(raw, "topsecret") {
		t.Errorf("адрес попал в текст ошибки: %s", raw)
	}
}

func TestNotifyMuteDeduplicated(t *testing.T) {
	e := notifyEnv(t, &ntReceiver{})
	e.setup()
	code, _, raw := e.do("PUT", "/api/notify", map[string]any{"enabled": false, "kind": "telegram", "mute": []string{"tunnel_up", "tunnel_up", "geo_error"}}, nil)
	if code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	if got := e.st.Snapshot().NotifySettings().Mute; len(got) != 2 {
		t.Errorf("Mute: %v", got)
	}
}

func TestNotifyTestEndpoint(t *testing.T) {
	rc := &ntReceiver{}
	e := notifyEnv(t, rc)
	e.setup()
	form := map[string]any{"kind": "telegram", "token": ntToken, "chat_id": "-100500", "lang": "en", "name": "R1"}
	code, v, raw := e.do("POST", "/api/notify/test", form, nil)
	if code != 200 {
		t.Fatalf("проверка: %d %s", code, raw)
	}
	if len(rc.bodies) != 1 || rc.paths[0] != "/bot"+ntToken+"/sendMessage" {
		t.Fatalf("запросы: %v %v", rc.paths, rc.bodies)
	}
	var sent map[string]any
	_ = json.Unmarshal([]byte(rc.bodies[0]), &sent)
	if sent["text"] != "[R1] Notification test: everything works" || sent["chat_id"] != "-100500" {
		t.Errorf("отправлено: %v", sent)
	}
	if st, _ := v["status"].(map[string]any); st == nil || st["sent"] != float64(1) || st["last_event"] != "test" {
		t.Errorf("состояние: %v", v["status"])
	}
	if e.st.Snapshot().Notify != nil {
		t.Error("проверка не должна сохранять настройки")
	}

	// отказ получателя: код 502, причина видна, токена в ответе нет
	rc.mu.Lock()
	rc.code = 400
	rc.mu.Unlock()
	code, _, raw = e.do("POST", "/api/notify/test", form, nil)
	if code != http.StatusBadGateway || !strings.Contains(raw, "chat not found") {
		t.Fatalf("отказ: %d %s", code, raw)
	}
	if strings.Contains(raw, "AAEhBP") {
		t.Errorf("токен в ответе: %s", raw)
	}
	// с сохранёнными настройками пустой токен берётся из состояния
	_ = e.st.Update(func(s *store.State) error {
		s.Notify = &store.Notify{Kind: "telegram", Token: ntToken, ChatID: "1"}
		return nil
	})
	rc.mu.Lock()
	rc.code = 0
	rc.mu.Unlock()
	if code, _, raw := e.do("POST", "/api/notify/test", map[string]any{"kind": "telegram", "chat_id": "1"}, nil); code != 200 {
		t.Fatalf("с токеном из состояния: %d %s", code, raw)
	}
	// некорректная форма
	if code, _, _ := e.do("POST", "/api/notify/test", map[string]any{"kind": "json", "url": "http://example.com/x"}, nil); code != http.StatusBadRequest {
		t.Errorf("некорректный адрес: %d", code)
	}
}

func TestNotifyBackupRoundTripAndValidation(t *testing.T) {
	good := backupFile{State: store.State{Notify: &store.Notify{Enabled: true, Kind: "telegram", Token: ntToken, ChatID: "1"}}}
	if err := checkBackup(good, false); err != nil {
		t.Fatalf("корректная копия: %v", err)
	}
	for name, n := range map[string]store.Notify{
		"http":  {Enabled: true, Kind: "json", URL: "http://example.com/x"},
		"kind":  {Kind: "carrier-pigeon"},
		"token": {Enabled: true, Kind: "telegram", Token: "x", ChatID: "1"},
	} {
		n := n
		if err := checkBackup(backupFile{State: store.State{Notify: &n}}, false); err == nil {
			t.Errorf("%s: копия с недопустимыми настройками уведомлений принята", name)
		}
	}
	// настройки переживают копирование состояния (clone) и попадают в резервную копию
	e := notifyEnv(t, &ntReceiver{})
	e.setup()
	_ = e.st.Update(func(s *store.State) error { s.Notify = good.State.Notify; return nil })
	_, _, raw := e.do("POST", "/api/backup", map[string]any{"password": "correct horse battery", "backup_password": copyPassword}, nil)
	raw = string(openCopy(t, []byte(raw)))
	if !strings.Contains(raw, `"notify"`) || !strings.Contains(raw, "AAEhBP") {
		t.Errorf("в резервной копии нет настроек уведомлений")
	}
}
