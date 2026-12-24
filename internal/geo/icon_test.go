package geo

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func testPNG(w, h uint32) []byte {
	b := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}, make([]byte, 8)...)
	binary.BigEndian.PutUint32(b[16:], w)
	binary.BigEndian.PutUint32(b[20:], h)
	return append(b, make([]byte, 20)...)
}

func TestIconBase(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"https://iplist.opencck.org/?format=geosite&data=domains", "https://iplist.opencck.org/"},
		{"https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat", ""},
		{"https://example.org/lists/?format=geosite", ""}, // не корень
		{"http://x.test/?format=geosite", ""},             // http без разрешения
		{"", ""},
	} {
		if got := IconBase(c.in, false); got != c.want {
			t.Errorf("IconBase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := IconBase("http://127.0.0.1:1/?format=geosite", true); got != "http://127.0.0.1:1/" {
		t.Errorf("http разрешён: %q", got)
	}
	for tag, want := range map[string]bool{"telegram.org": true, "jetbrains@cdn": false, "messengers": false, "../x.com": false, "a.b": true} {
		if IconSite(tag) != want {
			t.Errorf("IconSite(%q) != %v", tag, want)
		}
	}
}

func TestIconFetchCacheAndRejects(t *testing.T) {
	var hits int32
	good := testPNG(32, 32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.URL.Path != "/favicon" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("site") {
		case "good.org":
			w.Header().Set("Content-Type", "image/x-icon") // заголовку не верим, смотрим на содержимое
			_, _ = w.Write(good)
		case "page.org":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(bytes.Repeat([]byte("<!DOCTYPE html><html>"), 5))
		case "blank.org":
			_, _ = w.Write(testPNG(1, 1))
		case "gone.org":
			http.NotFound(w, r)
		default:
			http.Error(w, "boom", http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	st := &Store{AllowLoopback: true, Dir: t.TempDir()}
	ctx := context.Background()

	data, ct, err := st.Icon(ctx, srv.URL+"/", "good.org", true)
	if err != nil || ct != "image/png" || !bytes.Equal(data, good) {
		t.Fatalf("значок: %v %q", err, ct)
	}
	if _, _, err = st.Icon(ctx, srv.URL+"/", "good.org", true); err != nil || atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("второй раз из кеша: %v, запросов %d", err, hits)
	}
	for _, site := range []string{"page.org", "blank.org", "gone.org"} {
		if _, _, err = st.Icon(ctx, srv.URL+"/", site, true); !errors.Is(err, ErrNoIcon) {
			t.Fatalf("%s: ждали ErrNoIcon, вышло %v", site, err)
		}
	}
	n := atomic.LoadInt32(&hits)
	if _, _, err = st.Icon(ctx, srv.URL+"/", "page.org", true); !errors.Is(err, ErrNoIcon) || atomic.LoadInt32(&hits) != n {
		t.Fatalf("отсутствие значка запоминается на сутки: %v, запросов %d→%d", err, n, hits)
	}
	// по прошествии суток поиск повторяется
	r := st.icons.idx["page.org"]
	r.at = time.Now().Add(-48 * time.Hour)
	st.icons.idx["page.org"] = r
	if _, _, err = st.Icon(ctx, srv.URL+"/", "page.org", true); !errors.Is(err, ErrNoIcon) || atomic.LoadInt32(&hits) != n+1 {
		t.Fatalf("повторная проверка: %v, запросов %d", err, hits)
	}
	// сбой сервера не запоминается как «значка нет»
	if _, _, err = st.Icon(ctx, srv.URL+"/", "err.org", true); err == nil || errors.Is(err, ErrNoIcon) {
		t.Fatalf("сбой должен остаться ошибкой: %v", err)
	}
	if _, ok := st.icons.idx["err.org"]; ok {
		t.Fatal("сбой в кеш не записывается")
	}
	// после перезапуска всё на месте, а на диске один файл
	n = atomic.LoadInt32(&hits)
	st = &Store{AllowLoopback: true, Dir: st.Dir}
	if data, _, err = st.Icon(ctx, srv.URL+"/", "good.org", true); err != nil || !bytes.Equal(data, good) || atomic.LoadInt32(&hits) != n {
		t.Fatalf("после перезапуска: %v", err)
	}
	if ents, _ := os.ReadDir(st.Dir); len(ents) != 1 || ents[0].Name() != iconFile {
		t.Fatalf("файлы: %v", ents)
	}
	if _, _, err = st.Icon(ctx, srv.URL+"/", "../etc.passwd", true); !errors.Is(err, ErrNoIcon) {
		t.Fatalf("недопустимое имя: %v", err)
	}
	if _, _, err = st.Icon(ctx, "ftp://x/", "good2.org", false); err == nil {
		t.Fatal("адрес сервера проверяется")
	}
}

// Каталог icons прежних версий переносится в один файл и исчезает.
func TestIconsImportOldDir(t *testing.T) {
	st := &Store{AllowLoopback: true, Dir: t.TempDir()}
	dir := filepath.Join(st.Dir, "icons")
	_ = os.MkdirAll(dir, 0o700)
	img := testPNG(16, 16)
	for n, b := range map[string][]byte{"a.org.img": img, "b.org.none": nil, "bad.org.img": []byte("x"), "junk.txt": []byte("x")} {
		_ = os.WriteFile(filepath.Join(dir, n), b, 0o600)
	}
	st.PrepareIcons()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("каталог остался: %v", err)
	}
	if d, _, ok := st.icons.get("a.org"); !ok || !bytes.Equal(d, img) {
		t.Fatal("значок не перенесён")
	}
	if d, _, ok := st.icons.get("b.org"); !ok || len(d) != 0 || len(st.icons.idx) != 2 {
		t.Fatalf("указатель: %v", st.icons.idx)
	}
}

// Обрыв записи или мусор в конце не портят остальное, и дальше файл пишется как обычно.
func TestIconsDamagedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, iconFile)
	img, now := testPNG(16, 16), time.Now()
	st := &Store{AllowLoopback: true, Dir: dir}
	st.PrepareIcons()
	_, _ = st.icons.put("a.org", img, now), st.icons.put("b.org", img, now)
	whole, _ := os.ReadFile(path)
	for name, body := range map[string][]byte{"обрыв": whole[:len(whole)-5], "нули": append(append([]byte{}, whole...), make([]byte, 64)...), "не наш файл": []byte("hello"), "пусто": nil} {
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		st := &Store{AllowLoopback: true, Dir: dir}
		st.PrepareIcons()
		want := map[string]int{"обрыв": 1, "нули": 2}[name]
		if len(st.icons.idx) != want {
			t.Fatalf("%s: записей %d", name, len(st.icons.idx))
		}
		if err := st.icons.put("c.org", img, now); err != nil {
			t.Fatal(err)
		}
		st = &Store{AllowLoopback: true, Dir: dir}
		st.PrepareIcons()
		if d, _, ok := st.icons.get("c.org"); !ok || !bytes.Equal(d, img) || len(st.icons.idx) != want+1 {
			t.Fatalf("%s: после записи %v", name, st.icons.idx)
		}
	}
}

func TestPruneIcons(t *testing.T) {
	st := &Store{AllowLoopback: true, Dir: t.TempDir()}
	st.PrepareIcons()
	img, now := testPNG(16, 16), time.Now()
	for _, n := range []string{"keep.org", "gone.org", "keep.org"} {
		if err := st.icons.put(n, img, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"keep2.org", "gone2.org"} {
		_ = st.icons.put(n, nil, now)
	}
	size := st.icons.end
	st.PruneIcons() // базы нет — ничего не удаляется
	if len(st.icons.idx) != 4 {
		t.Fatalf("без базы кеш не трогаем: %d", len(st.icons.idx))
	}
	pb := func(v []byte) []byte { return append([]byte{0x0a, byte(len(v))}, v...) }
	var data []byte
	for _, c := range []string{"KEEP.ORG", "KEEP2.ORG", "MESSENGERS"} {
		e := pb([]byte(c))
		data = append(data, append([]byte{0x0a, byte(len(e))}, e...)...)
	}
	if err := os.WriteFile(filepath.Join(st.Dir, "geosite.dat"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	st.PruneIcons()
	d, _, ok := st.icons.get("keep.org")
	_, ok2 := st.icons.idx["keep2.org"]
	if len(st.icons.idx) != 2 || !ok || !ok2 || !bytes.Equal(d, img) || st.icons.end >= size {
		t.Fatalf("остались: %v", st.icons.idx)
	}
	again := &Store{AllowLoopback: true, Dir: st.Dir}
	again.PrepareIcons()
	if len(again.icons.idx) != 2 {
		t.Fatalf("с диска: %v", again.icons.idx)
	}
}
