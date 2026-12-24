package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDownloadRefusesRedirectToHTTP(t *testing.T) {
	hits := 0
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++; _, _ = w.Write([]byte("evil.example\n")) }))
	defer plain.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) }))
	defer srv.Close()
	s := &Store{Dir: t.TempDir(), Client: srv.Client()}
	if err := s.Download(context.Background(), srv.URL+"/geosite.dat", "", false); err == nil {
		t.Error("база принята через открытый HTTP")
	}
	if _, _, err := s.Icon(context.Background(), srv.URL, "example.com", false); err == nil {
		t.Error("значок принят через открытый HTTP")
	}
	if hits != 0 {
		t.Errorf("обращений по HTTP: %d", hits)
	}
}

// Без подмены клиента службы самого контейнера недоступны.
func TestDownloadRefusesLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("запрос дошёл до loopback") }))
	defer srv.Close()
	err := (&Store{Dir: t.TempDir()}).Download(context.Background(), srv.URL, "", true)
	if err == nil || !strings.Contains(err.Error(), "запрещён") {
		t.Errorf("%v", err)
	}
}
