package web

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"awg31/internal/store"
	"awg31/internal/tunnel"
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

// Доступ к домашней сети включается отдельно для каждого туннеля.
func TestProfileInboundAPI(t *testing.T) {
	var e *env
	e = newEnvOpts(t, tunnel.Options{RunDir: t.TempDir(), AutoRoute: true, LanIface: "eth0",
		Inbound:    func(n string) bool { return e.st.Snapshot().Inbound[n] },
		InboundCon: func(n string) bool { return e.st.Snapshot().InboundConsole(n) },
		InboundNet: func(n string) bool { return e.st.Snapshot().InboundNet[n] }})
	put := func(name string, body map[string]any) int {
		code, _, _ := e.do("PUT", "/api/profiles/"+name+"/inbound", body, nil)
		return code
	}
	on, off := map[string]any{"allowed": true}, map[string]any{"allowed": false}
	if code := put("home", on); code != http.StatusUnauthorized {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	_, server, _ := strings.Cut(goodConf(), "[Interface]\n")
	server = "[Interface]\nListenPort = 51820\n" + strings.ReplaceAll(server, "Endpoint", "#Endpoint")
	for n, c := range map[string]string{"home": goodConf(), "shop": goodConf(), "srv": server} {
		if err := e.st.WriteProfile(n, c); err != nil {
			t.Fatal(err)
		}
	}
	state := func() string {
		_, m, _ := e.do("GET", "/api/status", nil, nil)
		var out []string
		for _, p := range m["profiles"].([]any) {
			if p := p.(map[string]any); p["inbound"] == true {
				out = append(out, p["name"].(string))
			}
		}
		return strings.Join(out, ",")
	}
	if state() != "" {
		t.Fatalf("по умолчанию закрыто: %q", state())
	}
	if code := put("home", on); code != 200 || state() != "home" {
		t.Fatalf("открыт только home: %d %q", code, state())
	}
	for name, c := range map[string]struct {
		p    string
		b    map[string]any
		code int
	}{"пустой запрос": {"home", map[string]any{}, 400}, "нет профиля": {"nope", on, 404}, "сервер": {"srv", on, 409}} {
		if code := put(c.p, c.b); code != c.code {
			t.Errorf("%s: %d", name, code)
		}
	}
	// интернет через дом — отдельно, и без доступа к дому его не бывает
	inet := func() bool { s := e.st.Snapshot(); return s.InboundNet["home"] }
	if code := put("home", map[string]any{"allowed": true, "internet": true}); code != 200 || !inet() {
		t.Fatalf("интернет через дом: %d %v", code, inet())
	}
	if code := put("home", map[string]any{"allowed": false, "internet": true}); code != 200 || inet() || state() != "" {
		t.Fatalf("закрытый туннель без интернета: %d %v", code, inet())
	}
	// консоль — своя настройка: у прежних открытых туннелей она открыта, запросы без поля её не трогают
	con := func() bool { return e.st.Snapshot().InboundConsole("home") }
	_ = e.st.Update(func(s *store.State) error { s.Inbound = map[string]bool{"home": true}; s.InboundCon = nil; return nil })
	if !con() {
		t.Fatal("после обновления вход через туннель пропал")
	}
	put("home", map[string]any{"allowed": true, "console": false})
	if con() || state() != "home" {
		t.Fatal("консоль закрывается отдельно от дома")
	}
	put("home", map[string]any{"allowed": false, "console": true})
	if !con() || state() != "" {
		t.Fatal("консоль открывается и без дома")
	}
	put("home", off)
	if !con() {
		t.Fatal("запрос без console изменил её")
	}
	put("home", map[string]any{"allowed": true, "console": false})
	if inet() {
		t.Fatal("снова открытый туннель начинает без интернета")
	}
	// настройка входит в копию и возвращается вместе с ней
	resp, err := e.backup("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if code := put("home", off); code != 200 || state() != "" {
		t.Fatalf("выключить: %d %q", code, state())
	}
	if code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup_password": copyPassword, "backup": json.RawMessage(raw)}, nil); code != 200 || state() != "home" {
		t.Fatalf("из копии: %d %s", code, body)
	}
	// новый профиль с тем же именем разрешения не наследует
	if err := e.st.DeleteProfile("home"); err != nil {
		t.Fatal(err)
	}
	_ = e.st.WriteProfile("home", goodConf())
	if state() != "" {
		t.Fatalf("разрешение пережило удаление профиля: %q", state())
	}
}
