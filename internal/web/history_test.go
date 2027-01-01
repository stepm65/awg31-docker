package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"awg31/internal/notify"
	"awg31/internal/store"
)

const (
	uaPhone   = "Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Mobile/15E148 Safari/604.1"
	uaFirefox = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
)

func TestAgentNameKnowsOnlyKnownPrograms(t *testing.T) {
	for ua, want := range map[string]string{
		uaPhone: "Safari, iOS", uaFirefox: "Firefox, Linux",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36":               "Chrome, Windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0.0.0": "Edge, Windows",
		"<script>alert(1)</script>": "", "": "",
	} {
		if got := agentName(ua); got != want {
			t.Errorf("%q: %q, ожидалось %q", ua, got, want)
		}
	}
}

// login входит отдельным браузером; возвращает запросы от его имени.
func (e *env) login(ua string) func(method, path string) (int, map[string]any) {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	do := func(method, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, e.ts.URL+path, strings.NewReader(body))
		req.Header.Set("User-Agent", ua)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.Do(req)
		if err != nil {
			e.t.Fatal(err)
		}
		defer resp.Body.Close()
		m := map[string]any{}
		_ = json.NewDecoder(resp.Body).Decode(&m)
		return resp.StatusCode, m
	}
	st := e.st.Snapshot()
	if code, m := do("POST", "/api/auth/login", `{"user":"`+st.User+`","password":"`+testPassword+`"}`); code != 200 {
		e.t.Fatalf("вход: %d %v", code, m)
	}
	return func(method, path string) (int, map[string]any) { return do(method, path, "") }
}

func TestSessionsListAndRevoke(t *testing.T) {
	e := newEnv(t)
	e.setup()
	phone, linux := e.login(uaPhone), e.login(uaFirefox)
	_, m, raw := e.do("GET", "/api/sessions", nil, nil)
	list := m["sessions"].([]any)
	if len(list) != 3 || !list[0].(map[string]any)["current"].(bool) || strings.Contains(raw, "token") {
		t.Fatalf("список: %s", raw)
	}
	id := ""
	for _, x := range list {
		if x.(map[string]any)["agent"] == "Safari, iOS" {
			id = x.(map[string]any)["id"].(string)
		}
	}
	if code, _, _ := e.do("DELETE", "/api/sessions/"+id, nil, nil); code != 200 || id == "" {
		t.Fatalf("завершить: %d", code)
	}
	if code, _ := phone("GET", "/api/status"); code != http.StatusUnauthorized {
		t.Fatalf("завершённый сеанс работает: %d", code)
	}
	if code, _ := linux("GET", "/api/status"); code != 200 {
		t.Fatalf("чужой сеанс завершён: %d", code)
	}
	_, m, _ = e.do("DELETE", "/api/sessions", nil, nil)
	if n := len(m["sessions"].([]any)); n != 1 {
		t.Fatalf("после «завершить остальные» осталось %d", n)
	}
	if code, _ := linux("GET", "/api/sessions"); code != http.StatusUnauthorized {
		t.Fatalf("остальные не завершены: %d", code)
	}
	if code, _, _ := e.do("GET", "/api/status", nil, nil); code != 200 {
		t.Fatalf("свой сеанс завершён: %d", code)
	}
}

func TestTunnelOfRequest(t *testing.T) {
	e := newEnv(t)
	put := func(name, addr string) {
		if err := e.st.WriteProfile(name, strings.Replace(goodConf(), "10.0.0.2/32", addr, 1)); err != nil {
			t.Fatal(err)
		}
	}
	put("LV", "10.8.0.2/32")
	put("DE", "10.9.0.2/32")
	from := func(ip string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = ip + ":5000"
		return e.srv.tunnelOf(r)
	}
	if from("10.8.0.1") != "LV" || from("10.9.0.7") != "DE" || from("192.168.88.20") != "" {
		t.Fatalf("туннель: %q %q %q", from("10.8.0.1"), from("10.9.0.7"), from("192.168.88.20"))
	}
	put("FI", "10.8.0.9/32") // та же сеть у двух туннелей: не угадываем
	if got := from("10.8.0.1"); got != "" {
		t.Fatalf("неоднозначный туннель назван: %q", got)
	}
}

func TestLoginNotifications(t *testing.T) {
	got := make(chan string, 20)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- string(b)
	}))
	defer hook.Close()
	var n *notify.Notifier
	e := newEnv(t, func(c *Config) {
		n = &notify.Notifier{Store: c.Store, AllowLoopback: true}
		c.Notify = n
		c.TrustedProxies = mustPrefixes("127.0.0.0/8")
	})
	go n.Run(t.Context())
	e.setup()
	if err := e.st.Update(func(s *store.State) error {
		s.Notify = &store.Notify{Enabled: true, Kind: notify.KindText, URL: hook.URL, Lang: "ru"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	try := func(ip, pw string) int {
		code, _, _ := e.do("POST", "/api/auth/login", map[string]string{"user": e.st.Snapshot().User, "password": pw}, map[string]string{"X-Forwarded-For": ip, "User-Agent": uaFirefox})
		return code
	}
	wait := func(want string) {
		t.Helper()
		select {
		case m := <-got:
			if !strings.Contains(m, want) {
				t.Fatalf("уведомление %q, ожидалось %q", m, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("нет уведомления %q", want)
		}
	}
	silent := func(why string) {
		t.Helper()
		select {
		case m := <-got:
			t.Fatalf("%s: лишнее уведомление %q", why, m)
		case <-time.After(150 * time.Millisecond):
		}
	}
	try("192.168.88.31", testPassword)
	wait("Вход в консоль с нового адреса: 192.168.88.31, Firefox, Linux")
	try("192.168.88.32", testPassword)
	wait("192.168.88.32")
	try("192.168.88.31", testPassword)
	silent("знакомый адрес")
	for i := 0; i < 4; i++ {
		try("192.168.88.77", "wrong password")
	}
	silent("четыре ошибки")
	try("192.168.88.77", "wrong password")
	wait("Подбор пароля: 5 неверных попыток с 192.168.88.77")
	for i := 0; i < 5; i++ {
		try("192.168.88.78", "wrong password")
	}
	silent("второй адрес сразу следом")
	if s := e.st.Snapshot().LoginSeen; len(s) != 3 || s[0] != "192.168.88.31" {
		t.Fatalf("адреса входа: %v", s)
	}
}

func rulesPut(e *env, rules string) {
	e.t.Helper()
	p := e.st.Snapshot().PolicySettings()
	p.Rules = rules
	if code, _, raw := e.do("PUT", "/api/policy", p, nil); code != 200 {
		e.t.Fatalf("правила: %d %s", code, raw)
	}
}

func TestCopiesBeforeChanges(t *testing.T) {
	e := newEnv(t)
	e.setup()
	for _, n := range []string{"a", "b"} {
		e.do("PUT", "/api/profiles/"+n, map[string]string{"content": goodConf()}, nil)
	}
	e.do("POST", "/api/profiles/a/up", nil, nil)
	e.do("POST", "/api/profiles/b/up", nil, nil)
	rulesPut(e, "#@ One\nDIRECT one.example\n")
	rulesPut(e, "#@ One\nDIRECT one.example\n\n#@ Two\nDIRECT two.example\n")
	copies := func() []any {
		_, m, _ := e.do("GET", "/api/copies", nil, nil)
		return m["copies"].([]any)
	}
	top := copies()[0].(map[string]any)
	if top["kind"] != "rules" || top["rules"] != 1.0 || top["tunnels"] != 2.0 {
		t.Fatalf("копия: %v", top)
	}
	n := len(copies())
	rulesPut(e, "#@ One\nDIRECT one.example\n\n#@ Two\nDIRECT two.example\n") // то же самое
	rulesPut(e, "#@ One\nDIRECT one.example\n\n#@ Two\nDIRECT two.example\n")
	if len(copies()) != n+1 {
		t.Fatalf("сохранения без изменений плодят копии: %d", len(copies())-n)
	}

	// удалили туннель, затем вернули: профиль и его подъём на месте, второй туннель не трогали
	e.do("DELETE", "/api/profiles/b", nil, nil)
	del := copies()[0].(map[string]any)
	if del["kind"] != "profile_del" || del["name"] != "b" {
		t.Fatalf("копия перед удалением: %v", del)
	}
	raw, err := os.ReadFile(filepath.Join(e.st.Dir(), "history", "000001.json"))
	if err != nil || strings.Contains(string(raw), "PrivateKey") || strings.Contains(string(raw), secretKey) {
		t.Fatalf("копия хранит ключи открыто: %v %s", err, raw)
	}
	rulesPut(e, "DIRECT three.example\n")
	hash := e.st.Snapshot().PassHash
	code, _, body := e.do("POST", "/api/copies/"+num(del["id"])+"/restore", nil, nil)
	if code != 200 || strings.Contains(body, secretKey) {
		t.Fatalf("возврат: %d %s", code, body)
	}
	st := e.st.Snapshot()
	names, _ := e.st.ListProfiles()
	if len(names) != 2 || !st.Up["a"] || !st.Up["b"] || !strings.Contains(st.PolicySettings().Rules, "Two") || st.PassHash != hash {
		t.Fatalf("после возврата: %v %v %q", names, st.Up, st.PolicySettings().Rules)
	}
	if !e.run.up["a"] {
		t.Fatal("незатронутый туннель опущен")
	}
	if c := copies()[0].(map[string]any); c["kind"] != "rollback" {
		t.Fatalf("нынешние настройки перед возвратом не сохранены: %v", c)
	}
	for i := 0; i < 15; i++ {
		rulesPut(e, "DIRECT n"+num(float64(i))+".example\n")
	}
	if len(copies()) != store.MaxCopies {
		t.Fatalf("копий %d", len(copies()))
	}
	if code, _, _ := e.do("POST", "/api/copies/1/restore", nil, nil); code != http.StatusNotFound {
		t.Fatalf("вытесненная копия: %d", code)
	}
}

func TestCopyKeepsConfigFromSubscription(t *testing.T) {
	e := newEnv(t)
	e.setup()
	_ = e.st.WriteProfile("a", goodConf())
	_ = e.st.Update(func(s *store.State) error {
		s.Subs["a"] = store.Sub{URL: "https://vpn.example/sub/a/x", ETag: "old"}
		return nil
	})
	rulesPut(e, "DIRECT one.example\n")
	fresh := strings.Replace(goodConf(), "192.0.2.1", "192.0.2.99", 1)
	_ = e.st.WriteProfile("a", fresh) // подписка прислала новый конфиг
	_ = e.st.Update(func(s *store.State) error { x := s.Subs["a"]; x.ETag = "new"; s.Subs["a"] = x; return nil })
	if code, _, raw := e.do("POST", "/api/copies/1/restore", nil, nil); code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	if text, _ := e.st.ReadProfile("a"); text != fresh || e.st.Snapshot().Subs["a"].ETag != "new" {
		t.Fatal("возврат откатил конфиг, который ведёт подписка")
	}
	if e.st.Snapshot().PolicySettings().Rules != "" {
		t.Fatal("правила не вернулись")
	}
}

// Сбой при возврате к копии: профили, группы и настройки остаются прежними целиком.
func TestRollbackIsAllOrNothing(t *testing.T) {
	e := newEnv(t)
	e.setup()
	for _, n := range []string{"a", "b"} {
		_ = e.st.WriteProfile(n, goodConf())
	}
	_ = e.st.Update(func(s *store.State) error {
		s.Groups = []store.Group{{Name: "both", Mode: "ordered", Members: []store.GroupMember{{Name: "a"}, {Name: "b"}}}}
		return nil
	})
	_ = e.st.Remember("rules", "", 0)
	id := e.st.Copies()[0].ID
	_ = e.st.DeleteProfile("b")
	_ = e.st.WriteProfile("c", goodConf())
	_ = e.st.Update(func(s *store.State) error {
		s.Groups = []store.Group{{Name: "pair", Mode: "ordered", Members: []store.GroupMember{{Name: "a"}, {Name: "c"}}}}
		return nil
	})
	restore := func() (int, string) {
		c, _, raw := e.do("POST", "/api/copies/"+strconv.Itoa(id)+"/restore", nil, nil)
		return c, raw
	}
	look := func() string {
		names, _ := e.st.ListProfiles()
		return strings.Join(names, ",") + " " + e.st.Snapshot().Groups[0].Name
	}
	// идёт другое восстановление
	e.srv.restoring.Lock()
	if c, raw := restore(); c != http.StatusConflict {
		t.Fatalf("одновременно: %d %s", c, raw)
	}
	e.srv.restoring.Unlock()
	// один из туннелей не остановился: всё остаётся как было, подготовленный набор убран
	e.do("POST", "/api/profiles/c/up", nil, nil)
	e.run.stuck = "c"
	if c, raw := restore(); c != 500 || look() != "a,c pair" || !strings.Contains(raw, "не изменены") {
		t.Fatalf("сбой: %d %s, осталось %s", c, raw, look())
	}
	if _, err := os.Stat(filepath.Join(e.st.Dir(), "profiles.new")); !os.IsNotExist(err) {
		t.Fatalf("набор не убран: %v", err)
	}
	e.run.stuck = ""
	if c, raw := restore(); c != 200 || look() != "a,b both" {
		t.Fatalf("возврат: %d %s, стало %s", c, raw, look())
	}
}

func TestBackupTooLarge(t *testing.T) {
	e := newEnv(t)
	e.setup()
	c, v, _ := e.do("POST", "/api/backup/plan", map[string]any{"backup_password": "", "backup": strings.Repeat("x", maxBackup)}, nil)
	if c != http.StatusRequestEntityTooLarge || !strings.Contains(v["error"].(string), "больше 8192 КиБ") {
		t.Fatalf("%d %v", c, v)
	}
}
