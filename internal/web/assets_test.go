package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAssetsAreCompressedAndCached(t *testing.T) {
	e := newEnv(t)
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	get := func(path string, hdr ...string) (*http.Response, []byte) {
		req, _ := http.NewRequest(http.MethodGet, e.ts.URL+path, nil)
		for i := 0; i < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	total := 0
	for _, p := range []string{"/", "/app.js", "/app.css", "/services.js", "/topics.js", "/rules.js"} {
		_, plain := get(p)
		resp, z := get(p, "Accept-Encoding", "gzip, br")
		if resp.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s: не сжат", p)
		}
		zr, err := gzip.NewReader(bytes.NewReader(z))
		if err != nil {
			t.Fatal(err)
		}
		if raw, _ := io.ReadAll(zr); !bytes.Equal(raw, plain) {
			t.Fatalf("%s: после распаковки другое содержимое", p)
		}
		total += len(z)
		again, b := get(p, "Accept-Encoding", "gzip", "If-None-Match", resp.Header.Get("ETag"))
		if again.StatusCode != http.StatusNotModified || len(b) != 0 {
			t.Fatalf("%s: повторный запрос: %d, %d байт", p, again.StatusCode, len(b))
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("%s: Cache-Control %q", p, cc) // после обновления контейнера нужен новый файл
		}
	}
	if total > 280<<10 {
		t.Errorf("интерфейс в сжатом виде весит %d КБ", total>>10)
	}
	if resp, _ := get("/fonts/exo-2-latin-wght-normal.woff2", "Accept-Encoding", "gzip"); resp.Header.Get("Content-Encoding") != "" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "font/") {
		t.Errorf("шрифт: %v", resp.Header)
	}
	if resp, _ := get("/fonts/"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("каталог /fonts/ отвечает %d", resp.StatusCode)
	}
	if resp, _ := get("/app.js", "Accept-Encoding", "gzip;q=0"); resp.Header.Get("Content-Encoding") != "" {
		t.Error("gzip;q=0 — отказ от сжатия")
	}
}

// Повтор ключа в I18N молча подменяет текст на другой странице: JS берёт последнее значение.
func TestInterfaceTextsHaveNoDuplicateKeys(t *testing.T) {
	raw, err := staticFS.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	from := strings.Index(text, "const I18N")
	text = text[from:]
	text = text[:strings.Index(text, "\n};")]
	ru, en, ok := strings.Cut(text, "\n  en: {")
	if !ok {
		t.Fatal("не найдены тексты en")
	}
	str, key := regexp.MustCompile(`"(?:[^"\\]|\\.)*"`), regexp.MustCompile(`(\w+): ""`)
	sets := map[string]map[string]bool{}
	for name, part := range map[string]string{"ru": ru, "en": en} {
		seen := map[string]bool{}
		for _, m := range key.FindAllStringSubmatch(str.ReplaceAllString(part, `""`), -1) {
			if seen[m[1]] {
				t.Errorf("%s: ключ %s повторяется", name, m[1])
			}
			seen[m[1]] = true
		}
		sets[name] = seen
	}
	if len(sets["ru"]) < 1000 {
		t.Fatalf("разобрано всего %d ключей", len(sets["ru"]))
	}
	for k := range sets["ru"] {
		if !sets["en"][k] {
			t.Errorf("нет английского текста %s", k)
		}
	}
}

// Пояснения убираются построчно: в скриптах не должно быть литералов на несколько строк.
func TestScriptsAllowStrippingComments(t *testing.T) {
	files, _ := filepath.Glob("static/*.js")
	if len(files) == 0 {
		t.Fatal("скриптов не видно")
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, l := range strings.Split(string(raw), "\n") {
			if strings.Count(l, "`")%2 != 0 || strings.HasSuffix(l, "\\") {
				t.Errorf("%s:%d: конструкция на несколько строк", f, i+1)
			}
		}
		out := stripComments(raw)
		if bytes.Count(out, []byte("\n")) != bytes.Count(raw, []byte("\n")) || bytes.Contains(out, []byte("\n// ")) {
			t.Errorf("%s: номера строк сбились или пояснения остались", f)
		}
	}
}
