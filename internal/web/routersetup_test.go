package web

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"awg31/internal/store"
	"awg31/routeros"
)

// fetchSetup вызывает обработчик напрямую: так можно задать и адрес клиента, и адрес контейнера,
// на который пришёл запрос (в httptest оба — loopback).
func fetchSetup(t *testing.T, s *Server, remote, local, query string) (int, string, http.Header) {
	t.Helper()
	req := httptest.NewRequest("GET", "/router-setup.rsc"+query, nil)
	req.RemoteAddr = remote
	if local != "" {
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(mustTCPAddr(t, local))))
	}
	rec := httptest.NewRecorder()
	s.handleRouterSetup(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(body), rec.Header()
}

// preludeOf — только строки, которые подставил сервер: во встроенном скрипте те же :global
// упоминаются в комментариях шапки, и проверка по всему ответу ничего бы не доказывала.
func preludeOf(t *testing.T, body string) string {
	t.Helper()
	if !strings.HasSuffix(body, routeros.RouterSetup) {
		t.Fatal("ответ должен заканчиваться встроенным router-setup.rsc")
	}
	return strings.TrimSuffix(body, routeros.RouterSetup)
}

// textAddr — адрес в виде, который net.TCPAddr сам не выдаёт: IPv4 внутри IPv6.
type textAddr string

func (a textAddr) Network() string { return "tcp" }
func (a textAddr) String() string  { return string(a) }

func mustTCPAddr(t *testing.T, s string) *net.TCPAddr {
	t.Helper()
	a, err := net.ResolveTCPAddr("tcp", s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRouterSetupIsServedWithoutLogin(t *testing.T) {
	e := newEnv(t) // входа нет: RouterOS не умеет логиниться в консоль
	resp, err := http.Get(e.ts.URL + "/router-setup.rsc")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	body := string(raw)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("%d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("скрипт не должен кэшироваться: %q", resp.Header.Get("Cache-Control"))
	}
	if !strings.HasPrefix(body, "# awg31 ") || !strings.HasSuffix(body, routeros.RouterSetup) {
		t.Fatal("ответ: строка с версией, настройки и затем встроенный router-setup.rsc целиком")
	}
	pre := preludeOf(t, body)
	for _, want := range []string{":global AWG31ALL false\n", ":global AWG31LIST \"\"\n", ":global AWG31IIFLIST \"\"\n", ":global AWG31LAST false\n"} {
		if !strings.Contains(pre, want) {
			t.Errorf("без параметров настройки заданы явно и пусты (иначе остался бы хвост прошлого запуска): нет %q в %q", want, pre)
		}
	}
	// остальной API без входа по-прежнему закрыт
	if code, _, _ := e.do("GET", "/api/router", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("/api/router без входа: %d", code)
	}
}

func TestRouterSetupSettingsFromQuery(t *testing.T) {
	e := newEnv(t)
	_, body, _ := fetchSetup(t, e.srv, "192.168.253.1:5000", "192.168.253.2:8443", "?all=1&list=my-vpn&iif=!WAN&last=true&v=7")
	pre := preludeOf(t, body)
	for _, want := range []string{":global AWG31ALL true\n", ":global AWG31LIST \"my-vpn\"\n", ":global AWG31IIFLIST \"!WAN\"\n", ":global AWG31LAST true\n"} {
		if !strings.Contains(pre, want) {
			t.Errorf("нет строки %q", want)
		}
	}
	// флаги независимы: all без last и наоборот
	_, body, _ = fetchSetup(t, e.srv, "192.168.253.1:5000", "192.168.253.2:8443", "?all=1")
	if pre := preludeOf(t, body); !strings.Contains(pre, ":global AWG31ALL true\n") || !strings.Contains(pre, ":global AWG31LAST false\n") {
		t.Errorf("только all: %q", pre)
	}
	_, body, _ = fetchSetup(t, e.srv, "192.168.253.1:5000", "192.168.253.2:8443", "?last=yes")
	if pre := preludeOf(t, body); !strings.Contains(pre, ":global AWG31ALL false\n") || !strings.Contains(pre, ":global AWG31LAST true\n") {
		t.Errorf("только last: %q", pre)
	}
	_, body, _ = fetchSetup(t, e.srv, "192.168.253.1:5000", "192.168.253.2:8443", "?all=0&last=off")
	if pre := preludeOf(t, body); !strings.Contains(pre, ":global AWG31ALL false\n") || !strings.Contains(pre, ":global AWG31LAST false\n") {
		t.Errorf("0 и off — выключено: %q", pre)
	}
}

func TestRouterSetupRejectsAnythingThatCouldInjectACommand(t *testing.T) {
	e := newEnv(t)
	long := strings.Repeat("a", 64)
	bad := map[string]string{
		"кавычка и команда":       "list=" + url.QueryEscape(`x"; /system reset-configuration; :global Y "`),
		"перевод строки":          "list=" + url.QueryEscape("a\n/system reboot"),
		"пробел":                  "list=" + url.QueryEscape("a b"),
		"точка с запятой":         "list=" + url.QueryEscape("a;b"),
		"квадратная скобка":       "list=" + url.QueryEscape("a[b]"),
		"доллар":                  "list=" + url.QueryEscape("$x"),
		"64 символа":              "list=" + long,
		"iif с командой":          "iif=" + url.QueryEscape(`!WAN"; /x`),
		"двойной восклицательный": "iif=!!WAN",
		"iif слишком длинный":     "iif=" + long,
		"all не флаг":             "all=maybe",
		"last не флаг":            "last=2",
		"неизвестный параметр":    "foo=1",
		"повтор параметра":        "all=1&all=0",
		"повтор списка":           "list=a&list=b",
	}
	for name, q := range bad {
		code, body, _ := fetchSetup(t, e.srv, "192.168.253.1:5000", "192.168.253.2:8443", "?"+q)
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d, нужен 400", name, code)
		}
		if strings.Contains(body, routeros.RouterSetup[:200]) || strings.Contains(body, ":global AWG31") {
			t.Errorf("%s: при ошибке скрипт отдаваться не должен", name)
		}
	}
	// допустимые имена принимаются, в том числе на границе длины
	for _, q := range []string{"list=" + strings.Repeat("a", 63), "list=my_vpn.2-b", "iif=awg31-in", "iif=!LAN", "list=&iif="} {
		if code, _, _ := fetchSetup(t, e.srv, "192.168.253.1:5000", "192.168.253.2:8443", "?"+q); code != 200 {
			t.Errorf("%s: %d", q, code)
		}
	}
}

func TestEveryServedSettingLineIsPlainRouterOSAssignment(t *testing.T) {
	e := newEnv(t)
	_, body, _ := fetchSetup(t, e.srv, "192.168.253.1:5000", "192.168.253.2:8443", "?all=1&list=a-b.c_d&iif=!LAN&last=1")
	prelude := strings.TrimSuffix(body, routeros.RouterSetup)
	lines := strings.Split(strings.TrimRight(prelude, "\n"), "\n")
	if len(lines) != 6 || !strings.HasPrefix(lines[0], "# ") {
		t.Fatalf("ожидалась строка-комментарий и пять присваиваний: %q", lines)
	}
	re := regexp.MustCompile(`^:global AWG31[A-Z0-9]+ ("[A-Za-z0-9_.!-]*"|true|false)$`)
	for _, l := range lines[1:] {
		if !re.MatchString(l) {
			t.Errorf("строка выходит за простое присваивание: %q", l)
		}
	}
}

func TestRouterSetupIsServedToPrivateClientsOnly(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		remote string
		xff    string
		want   int
	}{
		{"192.168.253.1:1", "", 200},
		{"10.1.2.3:1", "", 200},
		{"172.18.0.1:1", "", 200},
		{"127.0.0.1:1", "", 200},
		{"[fd00:192:168:253::1]:1", "", 200},
		{"[::ffff:192.168.253.1]:1", "", 200},
		{"[::ffff:203.0.113.9]:1", "", 403},
		{"169.254.1.1:1", "", 200},
		{"203.0.113.9:1", "", 403},
		{"8.8.8.8:1", "", 403},
		{"[2001:db8::1]:1", "", 403},
		// заголовок X-Forwarded-For от недоверенного источника не делает чужой адрес частным
		{"203.0.113.9:1", "192.168.1.1", 403},
		{"garbage", "", 403},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "/router-setup.rsc", nil)
		req.RemoteAddr = c.remote
		if c.xff != "" {
			req.Header.Set("X-Forwarded-For", c.xff)
		}
		rec := httptest.NewRecorder()
		e.srv.handleRouterSetup(rec, req)
		if rec.Code != c.want {
			t.Errorf("клиент %s (XFF %q): %d, ждали %d", c.remote, c.xff, rec.Code, c.want)
		}
		if c.want == 403 && strings.Contains(rec.Body.String(), ":global") {
			t.Errorf("клиент %s: отказ не должен содержать скрипт", c.remote)
		}
	}
}

func TestRouterSetupNamesTheContainerAddress(t *testing.T) {
	e := newEnv(t)
	hint := func(local string) string {
		_, body, _ := fetchSetup(t, e.srv, "192.168.253.1:5000", local, "")
		m := regexp.MustCompile(`(?m)^:global AWG31IPHINT "([^"]*)"$`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("нет строки AWG31IPHINT для %q", local)
		}
		return m[1]
	}
	if got := hint("192.168.253.2:8443"); got != "192.168.253.2" {
		t.Errorf("адрес контейнера на veth: %q", got)
	}
	// IPv4 в записи IPv6 (двойной сокет): адрес всё равно называется как IPv4
	req := httptest.NewRequest("GET", "/router-setup.rsc", nil)
	req.RemoteAddr = "192.168.253.1:5000"
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(textAddr("[::ffff:172.18.0.2]:8443"))))
	rec := httptest.NewRecorder()
	e.srv.handleRouterSetup(rec, req)
	if !strings.Contains(preludeOf(t, rec.Body.String()), ":global AWG31IPHINT \"172.18.0.2\"\n") {
		t.Errorf("IPv4 в записи IPv6: %q", preludeOf(t, rec.Body.String()))
	}
	if sc, addr := setupEndpoint(req); sc != "http" || addr != "172.18.0.2:8443" {
		t.Errorf("адрес для fetch: %q %q", sc, addr)
	}
	for _, local := range []string{"127.0.0.1:8443", "0.0.0.0:8443", "[fd00:192:168:253::2]:8443", ""} {
		if got := hint(local); got != "" {
			t.Errorf("для %q подсказки быть не должно: %q", local, got)
		}
	}
}

func TestOnlyAnIPv4HintReachesTheScript(t *testing.T) {
	pre := preludeOf(t, routerSetupScript(setupParams{Hint: netip.MustParseAddr("fd00:192:168:253::2")}, store.Install{}))
	if !strings.Contains(pre, ":global AWG31IPHINT \"\"\n") {
		t.Errorf("адрес IPv6 в подсказку не попадает: %q", pre)
	}
	pre = preludeOf(t, routerSetupScript(setupParams{Hint: netip.MustParseAddr("192.168.253.2")}, store.Install{}))
	if !strings.Contains(pre, ":global AWG31IPHINT \"192.168.253.2\"\n") {
		t.Errorf("адрес IPv4: %q", pre)
	}
}

func TestRouterViewTellsWhereTheRouterShouldFetchFrom(t *testing.T) {
	e := routerEnv(t, true)
	mk := func(local string, withTLS bool) *http.Request {
		req := httptest.NewRequest("GET", "/api/router", nil)
		if local != "" {
			req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(mustTCPAddr(t, local))))
		}
		if withTLS {
			req.TLS = &tls.ConnectionState{}
		}
		return req
	}
	v := e.srv.routerView(mk("192.168.253.2:8443", true))
	setup, ok := v["setup"].(map[string]string)
	if !ok || setup["scheme"] != "https" || setup["addr"] != "192.168.253.2:8443" {
		t.Fatalf("setup: %v", v["setup"])
	}
	if v := e.srv.routerView(mk("192.168.253.2:8080", false)); v["setup"].(map[string]string)["scheme"] != "http" {
		t.Errorf("без TLS схема http: %v", v["setup"])
	}
	for _, local := range []string{"127.0.0.1:8443", "[fd00::2]:8443", ""} {
		if _, ok := e.srv.routerView(mk(local, true))["setup"]; ok {
			t.Errorf("для %q адрес не называется: контейнер недоступен роутеру по такому адресу", local)
		}
	}
}

// install-container.rsc сверяет скрипт с контрольной суммой: plain отдаёт его байт в байт, без настроек.
func TestRouterSetupPlain(t *testing.T) {
	p, err := parseSetupQuery(url.Values{"plain": {"1"}})
	if err != nil || routerSetupScript(p, store.Install{}) != routeros.RouterSetup {
		t.Fatalf("%v", err)
	}
	if p, _ = parseSetupQuery(url.Values{}); routerSetupScript(p, store.Install{}) == routeros.RouterSetup {
		t.Fatal("без plain впереди должны быть настройки")
	}
}

// Поставили со своими именами: команда из консоли не заводит второй набор правил с обычными.
func TestRouterSetupKeepsInstallNames(t *testing.T) {
	pre := preludeOf(t, routerSetupScript(setupParams{List: "vpn-sites"}, store.NewInstall("vpn", "vpn-sites", "AWG: ", "tunnel")))
	for _, want := range []string{":global AWG31NAME \"vpn\"\n", ":global AWG31TABLE \"tunnel\"\n", ":global AWG31PREFIX \"AWG: \"\n", ":global AWG31LIST \"vpn-sites\"\n"} {
		if !strings.Contains(pre, want) {
			t.Errorf("нет %q в %q", want, pre)
		}
	}
	// обычные имена не задаются: ответы, сохранённые меню на роутере, важнее
	if pre := preludeOf(t, routerSetupScript(setupParams{}, store.NewInstall("", "", "", ""))); strings.Contains(pre, "AWG31NAME") || strings.Contains(pre, "AWG31PREFIX") {
		t.Errorf("лишнее: %q", pre)
	}
	if i := store.NewInstall(`a"; /user/add`, "x y", "1\n", "$t"); i != store.NewInstall("", "", "", "") {
		t.Errorf("негодные имена приняты: %+v", i)
	}
}

func TestUndoSwitch(t *testing.T) {
	e := newEnv(t)
	ask := func() string {
		resp, err := http.Get(e.ts.URL + "/router-undo") // роутер спрашивает без входа
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if got := ask(); got != "on" {
		t.Fatalf("по умолчанию: %q", got)
	}
	if code, _, _ := e.do("PUT", "/api/router/undo", map[string]any{"on": false}, nil); code != http.StatusUnauthorized || ask() != "on" {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	code, m, raw := e.do("PUT", "/api/router/undo", map[string]any{"on": false}, nil)
	if code != 200 || m["undo"] != false || ask() != "off" {
		t.Fatalf("%d %s", code, raw)
	}
	if code, _, _ := e.do("PUT", "/api/router/undo", map[string]any{}, nil); code != http.StatusBadRequest || ask() != "off" {
		t.Fatalf("без поля: %d", code)
	}
	e.do("PUT", "/api/router/undo", map[string]any{"on": true}, nil)
	if ask() != "on" {
		t.Fatal("не включилось обратно")
	}
}
