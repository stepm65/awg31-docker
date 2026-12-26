package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"awg31/internal/bgpfeed"
	"awg31/internal/geo"
	"awg31/internal/policy"
	"awg31/internal/store"
	"awg31/internal/tunnel"
)

func policyEnv(t *testing.T, gateway bool) *env {
	o := tunnel.Options{RunDir: t.TempDir()}
	if gateway {
		o.AutoRoute, o.LanIface = true, "eth0"
	}
	return newEnvOpts(t, o, func(c *Config) {
		c.Geo = &geo.Store{AllowLoopback: true, Dir: filepath.Join(t.TempDir(), "geo")}
		c.Policy = &policy.Engine{Store: c.Store, Geo: c.Geo, Tunnels: c.Tunnels}
		c.Geo.OnDone = func(int, error) { _ = c.Policy.Reload() }
		c.AllowHTTPSubs = true
	})
}

func TestPolicyAPI(t *testing.T) {
	e := policyEnv(t, true)
	if code, _, _ := e.do("GET", "/api/policy", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	p := store.DefaultPolicy()
	p.Enabled = true
	p.Rules = "PROXY youtube.com\nFORWARD x\nDIRECT 10.0.0.0/8\nPROXY@bad;x a.com\n"
	p.ProxyDNS = "dns.google"
	code, m, _ := e.do("PUT", "/api/policy", p, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("ошибки должны отвергаться: %d", code)
	}
	errs := m["errors"].([]any)
	joined := ""
	for _, x := range errs {
		joined += x.(string) + "\n"
	}
	if len(errs) != 3 || !strings.Contains(joined, "строка 2") || !strings.Contains(joined, "строка 4") || !strings.Contains(joined, "DNS через VPN") {
		t.Fatalf("все ошибки сразу, с номерами строк: %v", errs)
	}
	p.Rules = "PROXY youtube.com\nDIRECT 10.0.0.0/8\n"
	p.ProxyDNS = "1.1.1.1, https://dns.google/dns-query"
	code, m, raw := e.do("PUT", "/api/policy", p, nil)
	if code != 200 {
		t.Fatalf("сохранение: %d %s", code, raw)
	}
	if st := m["stats"].(map[string]any); st["rules"].(float64) != 2 || st["enabled"] != true {
		t.Fatalf("статистика: %v", st)
	}
	code, m, _ = e.do("POST", "/api/policy/test", map[string]string{"query": "www.YouTube.com"}, nil)
	if code != 200 || m["action"] != "PROXY" || m["matched_by"] != "domain:youtube.com" {
		t.Fatalf("проверка имени: %d %v", code, m)
	}
	if _, m, _ = e.do("POST", "/api/policy/test", map[string]string{"query": "10.1.2.3"}, nil); m["action"] != "DIRECT" {
		t.Fatalf("проверка адреса: %v", m)
	}
}

func TestPolicyNeedsGateway(t *testing.T) {
	e := policyEnv(t, false)
	e.setup()
	p := store.DefaultPolicy()
	p.Enabled = true
	if code, _, _ := e.do("PUT", "/api/policy", p, nil); code != http.StatusConflict {
		t.Fatalf("без режима шлюза политика не включается: %d", code)
	}
	p.Enabled = false
	if code, _, _ := e.do("PUT", "/api/policy", p, nil); code != 200 {
		t.Fatalf("выключенная сохраняется: %d", code)
	}
}

func TestGeoUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("youtube.com\n"))
	}))
	defer srv.Close()
	e := policyEnv(t, true)
	e.setup()
	p := store.DefaultPolicy()
	p.Enabled, p.Rules, p.GeoSiteURL, p.GeoIPURL = true, "PROXY geosite:youtube\n", srv.URL+"/geosite.dat", ""
	if code, _, raw := e.do("PUT", "/api/policy", p, nil); code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	code, _, raw := e.do("POST", "/api/geo/update", nil, nil)
	if code != 200 {
		t.Fatalf("обновление баз: %d %s", code, raw)
	}
	m := e.geoReady()
	g := m["geo"].(map[string]any)
	if g["geosite"].(map[string]any)["present"] != true || g["site_loaded"].(map[string]any)["youtube"].(float64) != 1 {
		t.Fatalf("база скачана и категория загружена: %v", g)
	}
	if _, m, _ = e.do("POST", "/api/policy/test", map[string]string{"query": "music.youtube.com"}, nil); m["matched_by"] != "geosite:youtube" {
		t.Fatalf("geosite после обновления: %v", m)
	}
}

// Включение правил с geosite на свежем контейнере сразу скачивает недостающие
// базы, без ошибки «no such file or directory».
func TestPolicySaveFetchesMissingGeo(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte("youtube.com\n"))
	}))
	defer srv.Close()
	e := policyEnv(t, true)
	e.setup()
	p := store.DefaultPolicy()
	p.Enabled, p.Rules, p.GeoSiteURL, p.GeoIPURL = true, "PROXY geosite:youtube\n", srv.URL+"/geosite.dat", srv.URL+"/geoip.dat"
	code, m, raw := e.do("PUT", "/api/policy", p, nil)
	if code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	if errs, _ := m["errors"].([]any); len(errs) != 0 {
		t.Fatalf("ошибок быть не должно: %v", errs)
	}
	m = e.geoReady()
	if hits != 1 {
		t.Fatalf("качается только geosite (geoip правилам не нужна): %d запросов", hits)
	}
	g := m["geo"].(map[string]any)
	if g["geosite"].(map[string]any)["present"] != true || g["site_loaded"].(map[string]any)["youtube"].(float64) != 1 {
		t.Fatalf("база скачана и загружена: %v", g)
	}
	// повторное сохранение уже имеющиеся базы не качает
	if code, _, raw = e.do("PUT", "/api/policy", p, nil); code != 200 || hits != 1 {
		t.Fatalf("повторное сохранение: %d %s, запросов %d", code, raw, hits)
	}
}

// Если скачать не удалось, правила всё равно сохранены, а ошибка понятная.
func TestPolicySaveGeoDownloadFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "нет", http.StatusInternalServerError)
	}))
	defer srv.Close()
	e := policyEnv(t, true)
	e.setup()
	p := store.DefaultPolicy()
	p.Enabled, p.Rules, p.GeoSiteURL = true, "PROXY geosite:youtube\n", srv.URL+"/geosite.dat"
	code, _, raw := e.do("PUT", "/api/policy", p, nil)
	if code != 200 {
		t.Fatalf("правила сохраняются и при сбое загрузки: %d %s", code, raw)
	}
	for _, x := range e.geoReady()["geo_sources"].([]any) {
		if src := x.(map[string]any); src["tag"] == "" {
			if msg, _ := src["error"].(string); !strings.Contains(msg, "500") || src["busy"] != false {
				t.Fatalf("ошибка источника: %v", src)
			}
			return
		}
	}
	t.Fatal("своих ссылок нет среди источников")
}

// geoReady ждёт конца фонового скачивания и возвращает состояние правил.
func (e *env) geoReady() map[string]any {
	e.t.Helper()
	e.srv.cfg.Geo.Wait()
	_, m, _ := e.do("GET", "/api/policy", nil, nil)
	return m
}

// Сохранение не ждёт скачивания: медленный источник не держит ответ и не рвёт соединение.
func TestPolicySaveDoesNotWaitForDownload(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		_, _ = w.Write([]byte("youtube.com\n"))
	}))
	defer srv.Close()
	e := policyEnv(t, true)
	e.setup()
	p := store.DefaultPolicy()
	p.Enabled, p.Rules, p.GeoSiteURL, p.GeoIPURL = true, "PROXY geosite:youtube\n", srv.URL+"/geosite.dat", ""
	code, m, raw := e.do("PUT", "/api/policy", p, nil)
	if code != 200 || m["geo_busy"] != true || m["errors"] != nil {
		t.Fatalf("ответ сразу, без ошибок: %d %s", code, raw)
	}
	close(release)
	if m = e.geoReady(); m["geo_busy"] != false || m["geo"].(map[string]any)["site_loaded"].(map[string]any)["youtube"].(float64) != 1 {
		t.Fatalf("после скачивания: %v", m["geo"])
	}
}

// Значок сайта для списка IPList: отдаётся только сайт из загруженной базы, картинка
// проверяется по содержимому и кешируется.
func TestGeoIcon(t *testing.T) {
	png := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R', 0, 0, 0, 16, 0, 0, 0, 16}, make([]byte, 20)...)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/favicon" {
			http.NotFound(w, r)
			return
		}
		hits++
		if r.URL.Query().Get("site") == "page.org" {
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>not an icon at all</body></html>"))
			return
		}
		_, _ = w.Write(png)
	}))
	defer srv.Close()
	e := policyEnv(t, true)
	if code, _, _ := e.do("GET", "/api/geo/icon?site=telegram.org", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	dir := e.srv.cfg.Geo.Dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	pb := func(v []byte) []byte { return append([]byte{0x0a, byte(len(v))}, v...) }
	var data []byte
	for _, c := range []string{"MESSENGERS", "PAGE.ORG", "TELEGRAM.ORG"} {
		entry := pb([]byte(c))
		data = append(data, append([]byte{0x0a, byte(len(entry))}, entry...)...)
	}
	if err := os.WriteFile(filepath.Join(dir, "geosite.dat"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	set := func(siteURL string) {
		p := store.DefaultPolicy()
		p.GeoSiteURL, p.GeoIPURL = siteURL, ""
		if code, _, raw := e.do("PUT", "/api/policy", p, nil); code != 200 {
			t.Fatalf("настройки: %d %s", code, raw)
		}
	}
	get := func(site string) (int, string) {
		resp, err := e.client.Get(e.ts.URL + "/api/geo/icon?site=" + site)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("Content-Type")
	}
	// источник без сервера значков (как Loyalsoldier): 404
	set("https://example.org/geosite.dat")
	if code, _ := get("telegram.org"); code != http.StatusNotFound {
		t.Fatalf("у обычного источника значков нет: %d", code)
	}
	set(srv.URL + "/?format=geosite&data=domains")
	if code, ct := get("telegram.org"); code != 200 || ct != "image/png" {
		t.Fatalf("значок: %d %q", code, ct)
	}
	if code, _ := get("telegram.org"); code != 200 || hits != 1 {
		t.Fatalf("повторно из кеша: %d, запросов %d", code, hits)
	}
	if code, _ := get("page.org"); code != http.StatusNotFound {
		t.Fatalf("страница вместо значка: %d", code)
	}
	for _, site := range []string{"messengers", "nothere.org", "..%2Fx.org"} {
		if code, _ := get(site); code != http.StatusNotFound {
			t.Fatalf("%s: %d", site, code)
		}
	}
}

func TestGeoCategoriesSearch(t *testing.T) {
	e := policyEnv(t, true)
	if code, _, _ := e.do("GET", "/api/geo/categories?kind=geosite&q=you", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	dir := e.srv.cfg.Geo.Dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// geosite.dat в двоичном виде: три категории
	pb := func(num int, v []byte) []byte {
		n := len(v)
		l := []byte{byte(num<<3 | 2)}
		for n >= 0x80 {
			l = append(l, byte(n)|0x80)
			n >>= 7
		}
		return append(append(l, byte(n)), v...)
	}
	var data []byte
	for _, c := range []string{"YOUTUBE", "my-youtube-mirror", "telegram"} {
		data = append(data, pb(1, pb(1, []byte(c)))...)
	}
	if err := os.WriteFile(filepath.Join(dir, "geosite.dat"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	items := func(q string) []any {
		code, m, raw := e.do("GET", "/api/geo/categories?kind=geosite&q="+q, nil, nil)
		if code != 200 {
			t.Fatalf("%s: %d %s", q, code, raw)
		}
		return m["items"].([]any)
	}
	if got := items("you"); len(got) != 2 || got[0] != "youtube" || got[1] != "my-youtube-mirror" {
		t.Fatalf("сначала совпадения с начала имени, потом из середины: %v", got)
	}
	if got := items("y"); len(got) != 0 {
		t.Fatalf("короче двух символов не ищем: %v", got)
	}
	if got := items("nothing"); len(got) != 0 {
		t.Fatalf("нет совпадений: %v", got)
	}
	if code, _, _ := e.do("GET", "/api/geo/categories?kind=bogus&q=you", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("неизвестный вид: %d", code)
	}
	// all=1 отдаёт весь список (для каталога IPList), без поиска и без лимита подсказок
	code, m, raw := e.do("GET", "/api/geo/categories?kind=geosite&all=1", nil, nil)
	if got, _ := m["items"].([]any); code != 200 || len(got) != 3 {
		t.Fatalf("весь список: %d %s", code, raw)
	}
	// базы geoip нет: пустой список, а не null и не ошибка
	code, m, raw = e.do("GET", "/api/geo/categories?kind=geoip&all=1", nil, nil)
	if got, ok := m["items"].([]any); code != 200 || !ok || len(got) != 0 {
		t.Fatalf("пустой список: %d %s", code, raw)
	}
}

// Статические записи: без адреса свой сервер не сохраняется, а запись, без которой его не найти,
// не пропадает, если страница о ней не знала.
func TestPolicyDNSHosts(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	p := store.DefaultPolicy()
	p.DirectDNS = "tls://ns.home"
	if code, m, _ := e.do("PUT", "/api/policy", p, nil); code != http.StatusBadRequest || !strings.Contains(m["error"].(string), "ns.home") {
		t.Fatalf("сервер по имени без записи: %d %v", code, m)
	}
	p.Hosts = []store.DNSHost{{Name: "NS.home.", IPs: "192.168.88.5"}}
	p.LocalNames = ".lan"
	code, m, raw := e.do("PUT", "/api/policy", p, nil)
	if code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	if st := m["settings"].(map[string]any); st["dns_local"] != "lan" || len(m["dns_providers"].([]any)) < 5 {
		t.Fatalf("%v", st)
	}
	p.Hosts = nil
	if code, _, raw := e.do("PUT", "/api/policy", p, nil); code != 200 || !strings.Contains(string(raw), "192.168.88.5") {
		t.Fatalf("нужная запись осталась: %d %s", code, raw)
	}
	p.DirectDNS = "1.1.1.1"
	if code, _, raw := e.do("PUT", "/api/policy", p, nil); code != 200 || strings.Contains(string(raw), "192.168.88.5") {
		t.Fatalf("ненужная запись удаляется: %d %s", code, raw)
	}
	if code, _, _ := e.do("POST", "/api/dns/check", map[string]any{"path": "direct", "servers": "1.1.1.1"}, nil); code != http.StatusConflict {
		t.Fatalf("форвардера нет: %d", code)
	}
}

// Внешние BGP-серверы: пароль не отдаётся и не уходит на другой адрес, нужный правилам сервер не удалить.
func TestBGPFeedsAPI(t *testing.T) {
	e := newEnvOpts(t, tunnel.Options{AutoRoute: true, LanIface: "eth0"}, func(c *Config) {
		c.Policy = &policy.Engine{Store: c.Store, Tunnels: c.Tunnels}
		c.BGP = &bgpfeed.Manager{Store: c.Store}
	})
	if code, _, _ := e.do("GET", "/api/bgp", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	feed := map[string]any{"id": "antifilter-download", "name": "A", "addr": "45.154.73.71", "remote_as": 65432, "local_as": 64999, "via": "auto", "pass": "bgp-secret-1"}
	put := func(f ...map[string]any) (int, map[string]any, string) {
		code, m, raw := e.do("PUT", "/api/bgp", map[string]any{"feeds": f}, nil)
		return code, m, string(raw)
	}
	code, m, raw := put(feed)
	if code != 200 || strings.Contains(raw, "bgp-secret-1") || m["feeds"].([]any)[0].(map[string]any)["pass_set"] != true {
		t.Fatalf("%d %s", code, raw)
	}
	id := e.st.Snapshot().BGPFeeds[0].RouterID
	feed["pass"] = ""
	if code, _, raw = put(feed); code != 200 || e.st.Snapshot().BGPFeeds[0].Pass != "bgp-secret-1" || e.st.Snapshot().BGPFeeds[0].RouterID != id {
		t.Fatalf("пустой пароль — прежний: %d %s", code, raw)
	}
	disk, _ := os.ReadFile(filepath.Join(e.st.Dir(), "state.json"))
	if strings.Contains(string(disk), "bgp-secret-1") {
		t.Fatal("пароль на диске открытым текстом")
	}
	feed["addr"] = "192.0.2.9"
	if code, _, _ = put(feed); code != http.StatusBadRequest {
		t.Fatalf("прежний пароль не уходит на новый адрес: %d", code)
	}
	feed["drop_pass"] = true
	if code, _, _ = put(feed); code != 200 || e.st.Snapshot().BGPFeeds[0].Pass != "" {
		t.Fatal("пароль убирается")
	}
	p := store.DefaultPolicy()
	p.Rules = "PROXY geoip:bgp:antifilter-download:65432-100\n"
	if code, _, raw := e.do("PUT", "/api/policy", p, nil); code != 200 || e.st.Snapshot().Policy.Rules != p.Rules {
		t.Fatalf("правило со списком: %d %s", code, raw)
	}
	if code, _, _ = put(); code != http.StatusConflict {
		t.Fatalf("сервер нужен правилам: %d", code)
	}
	p.Rules = ""
	e.do("PUT", "/api/policy", p, nil)
	if code, _, _ = put(); code != 200 || len(e.st.Snapshot().BGPFeeds) != 0 {
		t.Fatal("удаление")
	}
}
