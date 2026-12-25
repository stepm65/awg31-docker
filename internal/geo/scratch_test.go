package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// С каталогом в памяти на флеш пишется только готовый список и только если он изменился.
func TestCacheDirSparesFlash(t *testing.T) {
	fastTune(t)
	body := site("a", [2]string{"domain", "a.example"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	for _, full := range []bool{false, true} {
		dir := t.TempDir()
		s := &Store{Dir: filepath.Join(dir, "flash"), CacheDir: filepath.Join(dir, "ram"), AllowLoopback: true}
		if err := os.MkdirAll(s.Dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(s.Dir, iconFile), []byte("x"), 0o600)
		s.SetKeepFull(full)
		s.SetNeed([]string{"a"}, nil)
		s.PrepareIcons()
		get := func() os.FileInfo {
			t.Helper()
			if err := s.fetch(context.Background(), srv.URL, s.sitePath(), true); err != nil {
				t.Fatal(err)
			}
			if err := s.Load([]string{"a"}, nil); err != nil {
				t.Fatal(err)
			}
			fi, err := os.Stat(s.sitePath())
			if err != nil {
				t.Fatal(err)
			}
			return fi
		}
		first := get()
		old := time.Now().Add(-48 * time.Hour)
		_ = os.Chtimes(s.sitePath(), old, old)
		second := get()
		if !os.SameFile(first, second) {
			t.Error("тот же список записан на флеш заново")
		}
		if time.Since(second.ModTime()) > time.Hour {
			t.Error("время проверки не обновилось: список будет качаться при каждой проверке")
		}
		body = append(body, site("a", [2]string{"domain", "b.example"})...)
		if third := get(); os.SameFile(first, third) {
			t.Error("новый список не записан")
		}
		body = site("a", [2]string{"domain", "a.example"})
		ents, _ := os.ReadDir(s.Dir)
		for _, e := range ents {
			if e.Name() == iconFile || e.Name()[0] == '.' {
				t.Errorf("на флеше лишнее: %s", e.Name())
			}
		}
	}
}
