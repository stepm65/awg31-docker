package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
)

// Файлы интерфейса отдаются сжатыми и с меткой содержимого (ETag): на медленной связи консоль
// открывается быстрее, а при следующем открытии браузер спрашивает, изменился ли файл, и заново его
// не качает. У файлов внутри программы нет времени изменения, поэтому метка — хеш содержимого.

// assets раздаёт файлы каталога по точному имени; каталоги не листаются.
func assets(dir fs.FS) http.Handler {
	files := map[string]http.Handler{}
	_ = fs.WalkDir(dir, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := fs.ReadFile(dir, name)
		if err == nil {
			files["/"+name] = assetHandler(name, data)
		}
		return err
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := files[r.URL.Path]; h != nil {
			h.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

// stripComments убирает из скрипта строки, где есть только пояснение «//»: браузеру они не нужны, а весят
// заметно. Сами строки остаются пустыми, поэтому номера в ошибках верны. Многострочных литералов, внутри
// которых такая строка была бы текстом, в скриптах нет: это проверяет тест.
func stripComments(src []byte) []byte {
	lines := bytes.Split(src, []byte("\n"))
	for i, l := range lines {
		if bytes.HasPrefix(bytes.TrimSpace(l), []byte("//")) {
			lines[i] = nil
		}
	}
	return bytes.Join(lines, []byte("\n"))
}

func assetHandler(name string, data []byte) http.Handler {
	ctype := mime.TypeByExtension(path.Ext(name))
	switch path.Ext(name) { // от системной таблицы типов не зависим
	case ".html":
		ctype = "text/html; charset=utf-8"
	case ".js":
		ctype = "text/javascript; charset=utf-8"
		data = stripComments(data)
	case ".css":
		ctype = "text/css; charset=utf-8"
	case ".svg":
		ctype = "image/svg+xml"
	case ".woff2":
		ctype = "font/woff2"
	}
	sum := sha256.Sum256(data)
	etag := hex.EncodeToString(sum[:10])
	packed := sync.OnceValue(func() []byte { // сжимается при первом запросе
		if path.Ext(name) == ".woff2" {
			return nil // уже сжат
		}
		var b bytes.Buffer
		z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
		_, _ = z.Write(data)
		_ = z.Close()
		if b.Len() >= len(data) {
			return nil
		}
		return b.Bytes()
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", ctype)
		h.Set("Vary", "Accept-Encoding")
		body, tag := data, `"`+etag+`"`
		if z := packed(); z != nil && acceptsGzip(r.Header.Get("Accept-Encoding")) {
			body, tag = z, `"`+etag+`-gz"`
			h.Set("Content-Encoding", "gzip")
		}
		h.Set("ETag", tag)
		if strings.Contains(r.Header.Get("If-None-Match"), etag) {
			h.Del("Content-Type")
			h.Del("Content-Encoding")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		h.Set("Content-Length", strconv.Itoa(len(body)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	})
}

// acceptsGzip — браузер принимает gzip («gzip;q=0» — отказ).
func acceptsGzip(v string) bool {
	for _, p := range strings.Split(v, ",") {
		name, q, _ := strings.Cut(strings.TrimSpace(p), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			q = strings.ReplaceAll(q, " ", "")
			return q != "q=0" && !strings.HasPrefix(q, "q=0.000")
		}
	}
	return false
}
