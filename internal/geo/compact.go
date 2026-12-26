package geo

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// Компактное хранение баз. Полный geosite.dat — десятки мегабайт (runetfreedom ~90 МБ),
// а правилам обычно нужны несколько категорий. По умолчанию база при скачивании
// читается потоком прямо из ответа сервера, и на диск попадают только категории из
// правил (в том же формате .dat, так что загрузка не меняется) плюс список имён всех
// категорий источника — рядом, в файле «<база>.cats», для каталога и поиска в панели.
// Когда в правилах появляется категория, которой нет в файле, база скачивается заново.
// Настройка «хранить базы целиком» (SetKeepFull) возвращает прежнее поведение.

// catsPath — список имён всех категорий источника для компактного файла path.
func catsPath(path string) string { return path + ".cats" }

// SetKeepFull: true — хранить базы целиком, false — только нужные категории.
func (s *Store) SetKeepFull(v bool) {
	s.mu.Lock()
	s.keepFull = v
	s.mu.Unlock()
}

func (s *Store) keepFullOn() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.keepFull
}

// SetNeed запоминает категории, нужные правилам (как в Load: имена в нижнем регистре,
// категории наборов — «тег:категория»). По ним собирается компактный файл.
func (s *Store) SetNeed(sites, ips []string) {
	ips, feeds := splitFeeds(ips)
	s.mu.Lock()
	s.feedNeed = feeds
	s.needSites = append([]string(nil), sites...)
	s.needIPs = append([]string(nil), ips...)
	s.mu.Unlock()
}

// splitFeeds отделяет категории BGP-серверов: их не скачивают.
func splitFeeds(ips []string) (files, feeds []string) {
	for _, c := range ips {
		if isFeed(c) {
			feeds = append(feeds, c)
		} else {
			files = append(files, c)
		}
	}
	return files, feeds
}

// wanted — категории, которые должны быть в файле path.
func (s *Store) wanted(path string) []string {
	s.mu.RLock()
	sites, ips := s.needSites, s.needIPs
	s.mu.RUnlock()
	mainSites, siteTags := s.splitExtra("geosite", sites)
	mainIPs, ipTags := s.splitExtra("geoip", ips)
	switch path {
	case s.sitePath():
		return mainSites
	case s.ipPath():
		return mainIPs
	}
	for _, e := range s.extraList() {
		if s.extraPath(e.Kind, e.Tag) != path {
			continue
		}
		if e.Kind == "geosite" {
			return siteTags[e.Tag]
		}
		return ipTags[e.Tag]
	}
	return nil
}

// isCompact — файл path хранит только часть категорий (рядом лежит список .cats).
func isCompact(path string) bool {
	_, err := os.Stat(catsPath(path))
	return err == nil
}

// readCats читает список имён категорий источника.
func readCats(path string) []string {
	raw, err := os.ReadFile(catsPath(path))
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// stale — файл path нужно скачать заново: его нет, режим хранения сменился или в
// компактном файле нет категории, которая есть у источника и нужна правилам.
func (s *Store) stale(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return true
	}
	if fileIsText(path) {
		return false // текстовый список хранится целиком в любом режиме
	}
	compact := isCompact(path)
	if compact == s.keepFullOn() {
		return true
	}
	if !compact {
		return false
	}
	need := s.wanted(path)
	if len(need) == 0 {
		return false
	}
	have := set(fileCategories(path))
	src := set(readCats(path))
	for _, n := range need {
		if src[n] && !have[n] {
			return true
		}
	}
	return false
}

// writeCompact читает базу из r и пишет в dst только категории need, а в dst.cats —
// имена всех категорий. Текстовый список (одна «категория» на файл) сохраняется целиком.
// Возвращает, сколько байт прочитано из r.
func writeCompact(r io.Reader, limit int64, need map[string]bool, dir, dst string) (int64, error) {
	cr := &countReader{r: io.LimitReader(r, limit+1)}
	br := bufio.NewReaderSize(cr, 64<<10)
	tmp, err := os.CreateTemp(dir, ".geo-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	w := bufio.NewWriter(tmp)
	seen := map[string]bool{}
	var cats []string
	text, err := scanStream(br, uint64(limit), func(code string) bool {
		if code != "" && !seen[code] {
			seen[code] = true
			cats = append(cats, code)
		}
		return need[code]
	}, func(_ string, entry []byte) error {
		w.Write(appendVarint(nil, 1<<3|2))
		w.Write(appendVarint(nil, uint64(len(entry))))
		_, err := w.Write(entry)
		return err
	})
	if err == nil && text {
		if head, _ := br.Peek(64); isPage(head) {
			err = errPage
		}
	}
	if err == nil && text {
		_, err = io.Copy(w, br)
	}
	if err == nil {
		err = w.Flush()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if cr.err != nil {
		return cr.n, netErr(r, cr.err) // оборванный файл не разбирается, но формат ни при чём
	}
	if cr.n > limit {
		return cr.n, permanent{fmt.Errorf("файл больше %d МБ", limit>>20)}
	}
	if err != nil {
		return cr.n, err
	}
	if cr.n == 0 {
		return 0, errors.New("пустой файл")
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return cr.n, err
	}
	sort.Strings(cats)
	ctmp := tmp.Name() + ".cats"
	if err := os.WriteFile(ctmp, []byte(strings.Join(cats, "\n")+"\n"), 0o600); err != nil {
		return cr.n, err
	}
	defer os.Remove(ctmp)
	if err := install(tmp.Name(), dst); err != nil {
		return cr.n, err
	}
	if text {
		// у текстового списка категорий нет: он хранится целиком, как раньше
		_ = os.Remove(catsPath(dst))
		_ = os.Remove(ctmp)
		return cr.n, nil
	}
	return cr.n, install(ctmp, catsPath(dst))
}

type countReader struct {
	r   io.Reader
	n   int64
	err error // ошибка чтения, кроме конца файла
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if err != nil && err != io.EOF {
		c.err = err
	}
	return n, err
}

func appendVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

// compactInfo дополняет состояние файла: сколько категорий хранится и сколько у источника.
func compactInfo(fs *FileStatus, path string) {
	if !fs.Present || !isCompact(path) {
		return
	}
	fs.Compact = true
	fs.Total = len(readCats(path))
	fs.Kept = len(fileCategories(path))
}

// fileIsText — файл path — текстовый список (смотрится только начало файла).
func fileIsText(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := io.ReadFull(f, head)
	return n > 0 && isText(head[:n])
}
