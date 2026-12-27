package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func fakeSources(t *testing.T, base string) {
	old := builtins
	t.Cleanup(func() { builtins = old })
	builtins = []builtin{{"iplist", base + "/?format=geosite", base + "/?format=geoip"}, {"loyalsoldier", base + "/l/site", base + "/l/ip"}, {"runetfreedom", base + "/r/site", base + "/r/ip"}}
}

func sourceServer(t *testing.T, hits map[string]int, down func(path string) bool) *httptest.Server {
	var mu sync.Mutex
	two := func(cat, domain string) []byte {
		return append(site(cat, [2]string{"domain", domain}), site("extra-"+cat, [2]string{"domain", "x.example"})...)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.RequestURI()
		mu.Lock()
		hits[key]++
		mu.Unlock()
		if down(key) {
			http.Error(w, "нет", http.StatusBadGateway)
			return
		}
		switch key {
		case "/?format=geosite":
			_, _ = w.Write(two("youtube.com", "youtube.com"))
		case "/l/site":
			_, _ = w.Write(two("google", "google.com"))
		case "/r/site":
			_, _ = w.Write(two("ru-blocked", "blocked.example"))
		default:
			_, _ = w.Write(two("ip", "ip.example"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Правила из разных источников действуют одновременно, сбой одного источника остальным не мешает.
func TestSourcesAreIndependent(t *testing.T) {
	hits, broken := map[string]int{}, true
	srv := sourceServer(t, hits, func(p string) bool { return broken && strings.HasPrefix(p, "/r/") })
	fakeSources(t, srv.URL)
	s := &Store{AllowLoopback: true, Dir: t.TempDir()}
	need := []string{"youtube.com", "loyalsoldier:google", "runetfreedom:ru-blocked"} // первый — тег без имени
	s.SetNeed(need, nil)
	s.SetDefault(srv.URL+"/?format=geosite", srv.URL+"/?format=geoip")
	s.Start(Request{AllowHTTP: true})
	s.Wait()
	_ = s.Load(need, nil)
	if !s.MatchSite("youtube.com", "m.youtube.com") || !s.MatchSite("loyalsoldier:google", "google.com") {
		t.Fatal("исправные источники должны работать")
	}
	st := map[string]SourceStatus{}
	for _, x := range s.Sources() {
		st[x.Tag] = x
	}
	if st["runetfreedom"].Error == "" || st["iplist"].Error != "" || st["loyalsoldier"].Error != "" || !st["iplist"].Default || st["loyalsoldier"].Used != 1 {
		t.Fatalf("состояние: %+v", st)
	}
	broken = false
	if err := refresh(s); err != nil {
		t.Fatal(err)
	}
	if err := s.Load(need, nil); err != nil || !s.MatchSite("runetfreedom:ru-blocked", "blocked.example") {
		t.Fatalf("третий источник подключился: %v", err)
	}
	if hits["/?format=geosite"] != 1 || hits["/l/site"] != 1 {
		t.Fatalf("готовые источники заново не качаются: %v", hits)
	}
}

// Смена источника по умолчанию не отнимает файлы у остальных, а прежний geosite.dat становится
// файлом своего источника и второй раз не качается.
func TestDefaultSourceMigratesOldFile(t *testing.T) {
	hits := map[string]int{}
	srv := sourceServer(t, hits, func(string) bool { return false })
	fakeSources(t, srv.URL)
	s := &Store{AllowLoopback: true, Dir: t.TempDir()}
	u := srv.URL + "/?format=geosite"
	s.SetNeed([]string{"youtube.com"}, nil)
	if err := s.Download(context.Background(), u, "", true); err != nil { // как в 0.9.16
		t.Fatal(err)
	}
	s.SetDefault(u, "")
	if err := s.Load([]string{"youtube.com"}, nil); err != nil || !s.MatchSite("youtube.com", "youtube.com") {
		t.Fatalf("прежние правила: %v", err)
	}
	if _, err := os.Stat(s.sitePath()); err == nil {
		t.Fatal("geosite.dat должен был перейти источнику")
	}
	// теперь по умолчанию другой источник, прежнее правило названо явно
	s.SetNeed([]string{"iplist:youtube.com", "google"}, nil)
	s.SetDefault(srv.URL+"/l/site", srv.URL+"/l/ip")
	if err := refresh(s); err != nil {
		t.Fatal(err)
	}
	if err := s.Load([]string{"iplist:youtube.com", "google"}, nil); err != nil || !s.MatchSite("iplist:youtube.com", "youtube.com") || !s.MatchSite("google", "google.com") {
		t.Fatalf("оба источника: %v", err)
	}
	if hits["/?format=geosite"] != 1 {
		t.Fatalf("IPList скачан повторно: %v", hits)
	}
}

func TestOpenAndRemoveSource(t *testing.T) {
	srv := sourceServer(t, map[string]int{}, func(string) bool { return false })
	fakeSources(t, srv.URL)
	s := &Store{AllowLoopback: true, Dir: t.TempDir()}
	s.Start(Request{Tag: "runetfreedom", AllowHTTP: true})
	s.Wait()
	if got := strings.Join(s.SourceCategories("geosite", "runetfreedom"), ","); got != "extra-ru-blocked,ru-blocked" {
		t.Fatalf("каталог открытого источника: %q", got)
	}
	if s.Pending(Request{MaxAge: time.Nanosecond}) {
		t.Error("источник, который правилам не нужен, по расписанию не обновляется")
	}
	s.SetNeed([]string{"runetfreedom:ru-blocked"}, nil)
	if !s.Pending(Request{}) {
		t.Error("новой категории нет в компактном файле: нужно докачать")
	}
	if s.RemoveSource("runetfreedom") == nil {
		t.Error("нужный правилам источник не удаляется")
	}
	s.SetNeed(nil, nil)
	if err := s.RemoveSource("runetfreedom"); err != nil || len(s.SourceCategories("geosite", "runetfreedom")) != 0 {
		t.Errorf("удаление: %v", err)
	}
	if s.RemoveSource("../x") == nil || s.SourceCategories("geosite", "../../etc") != nil {
		t.Error("посторонние имена отклоняются")
	}
}

// Источник только с доменами: файла geoip у него нет, а пустая ссылка в настройках его не означает.
func TestSourceWithDomainsOnly(t *testing.T) {
	if got := builtinByURL("geoip", ""); got != "" {
		t.Fatalf("пустая ссылка принята за источник %q", got)
	}
	s := &Store{Dir: t.TempDir()}
	s.SetNeed([]string{"roscomvpn:whitelist"}, nil)
	n := 0
	for _, j := range s.jobs() {
		if j.tag == "roscomvpn" {
			n++
			if j.kind != "geosite" || j.url == "" {
				t.Fatalf("лишний файл: %+v", j)
			}
		}
	}
	if n != 1 {
		t.Fatalf("файлов источника: %d", n)
	}
	rules := "DIRECT geosite:roscomvpn:whitelist\n"
	if got := NameTags(rules, builtins[1].site, builtins[1].ip); got != rules {
		t.Fatalf("имя источника потеряно: %s", got)
	}
}
