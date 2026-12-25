package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCompactStorage(t *testing.T) {
	full := append(site("youtube", [2]string{"domain", "youtube.com"}), site("netflix", [2]string{"domain", "netflix.com"})...)
	full = append(full, site("ru-blocked", [2]string{"domain", "blocked.example"})...)
	text := []byte("example.com\nexample.org\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/list.txt" {
			_, _ = w.Write(text)
			return
		}
		_, _ = w.Write(full)
	}))
	defer srv.Close()
	ctx := context.Background()
	s := &Store{AllowLoopback: true, Dir: t.TempDir()}
	s.SetNeed([]string{"youtube", "missing-in-source"}, nil)
	if err := s.Download(ctx, srv.URL+"/geosite.dat", "", true); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(s.sitePath())
	if fi.Size() >= int64(len(full)) {
		t.Fatalf("компактный файл не меньше полного: %d >= %d", fi.Size(), len(full))
	}
	if got := strings.Join(fileCategories(s.sitePath()), ","); got != "youtube" {
		t.Fatalf("в файле: %s", got)
	}
	if got := strings.Join(s.Categories("geosite"), ","); got != "netflix,ru-blocked,youtube" {
		t.Fatalf("каталог: %s", got)
	}
	if err := s.Load([]string{"youtube"}, nil); err != nil || !s.MatchSite("youtube", "m.youtube.com") {
		t.Fatalf("загрузка: %v", err)
	}
	st := s.Status()
	if !st.Site.Compact || st.Site.Kept != 1 || st.Site.Total != 3 {
		t.Fatalf("статус: %+v", st.Site)
	}
	// категории нет у источника — скачивать заново незачем
	if s.stale(s.sitePath()) {
		t.Fatal("stale из-за категории, которой нет у источника")
	}
	// в правилах новая категория источника — нужно скачать заново
	s.SetNeed([]string{"youtube", "ru-blocked"}, nil)
	if !s.stale(s.sitePath()) {
		t.Fatal("новая категория не замечена")
	}
	if err := s.Download(ctx, srv.URL+"/geosite.dat", "", true); err != nil {
		t.Fatal(err)
	}
	if s.stale(s.sitePath()) || strings.Join(fileCategories(s.sitePath()), ",") != "ru-blocked,youtube" {
		t.Fatalf("после докачки: %v", fileCategories(s.sitePath()))
	}
	// хранить целиком: режим сменился — скачать заново, файл полный, списка .cats нет
	s.SetKeepFull(true)
	if !s.stale(s.sitePath()) {
		t.Fatal("смена режима не замечена")
	}
	if err := s.Download(ctx, srv.URL+"/geosite.dat", "", true); err != nil {
		t.Fatal(err)
	}
	if isCompact(s.sitePath()) || len(fileCategories(s.sitePath())) != 3 || s.stale(s.sitePath()) || s.Status().Site.Compact {
		t.Fatal("полный режим")
	}
	// текстовый список хранится целиком в любом режиме и не считается устаревшим
	s.SetKeepFull(false)
	if err := s.Download(ctx, "", srv.URL+"/list.txt", true); err == nil {
		raw, _ := os.ReadFile(s.ipPath())
		if string(raw) != string(text) || isCompact(s.ipPath()) || s.stale(s.ipPath()) {
			t.Fatalf("текстовый список: %q compact=%v", raw, isCompact(s.ipPath()))
		}
	} else {
		t.Fatal(err)
	}
}

func TestCompactLimitAndBrokenKeepOldFile(t *testing.T) {
	good := site("youtube", [2]string{"domain", "youtube.com"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good.dat":
			_, _ = w.Write(good)
		case "/big.dat":
			_, _ = w.Write(append(good, site("x", [2]string{"domain", strings.Repeat("a", 3000) + ".com"})...))
		default:
			_, _ = w.Write([]byte{0x0a, 0xff, 0xff, 0xff, 0x0f, 0x00})
		}
	}))
	defer srv.Close()
	s := &Store{AllowLoopback: true, Dir: t.TempDir(), MaxSize: 1024}
	s.SetNeed([]string{"youtube"}, nil)
	if err := s.Download(context.Background(), srv.URL+"/good.dat", "", true); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(s.sitePath())
	for _, p := range []string{"/big.dat", "/broken.dat"} {
		if err := s.Download(context.Background(), srv.URL+p, "", true); err == nil {
			t.Fatalf("%s принят", p)
		}
		after, _ := os.ReadFile(s.sitePath())
		if string(after) != string(before) {
			t.Fatalf("%s испортил рабочий файл", p)
		}
	}
	ents, _ := os.ReadDir(s.Dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".geo-") {
			t.Fatalf("остался временный файл %s", e.Name())
		}
	}
}
