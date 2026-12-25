package geo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Встроенные источники независимы: у каждого свои файлы, свои сроки и свои ошибки. Источник
// записан в самом правиле — geosite:runetfreedom:ru-blocked, — поэтому правила из разных
// источников действуют одновременно. Тег без источника относится к источнику по умолчанию.
type builtin struct{ tag, site, ip string }

var builtins = []builtin{
	{"iplist", "https://iplist.opencck.org/?format=geosite&data=domains", "https://iplist.opencck.org/?format=geoip&data=cidr4"},
	{"loyalsoldier", "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat", "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat"},
	{"runetfreedom", "https://raw.githubusercontent.com/runetfreedom/russia-v2ray-rules-dat/release/geosite.dat", "https://raw.githubusercontent.com/runetfreedom/russia-v2ray-rules-dat/release/geoip.dat"},
}

func (b builtin) url(kind string) string {
	if kind == "geoip" {
		return b.ip
	}
	return b.site
}

// IsBuiltin — tag это имя встроенного источника.
func IsBuiltin(tag string) bool {
	for _, b := range builtins {
		if b.tag == tag {
			return true
		}
	}
	return false
}

// builtinByURL — имя встроенного источника, которому принадлежит ссылка ("" — ссылка своя).
func builtinByURL(kind, u string) string {
	for _, b := range builtins {
		if b.url(kind) == strings.TrimSpace(u) {
			return b.tag
		}
	}
	return ""
}

// SetDefault задаёт источник тегов без имени. Если ссылка принадлежит встроенному источнику,
// скачанный раньше geosite.dat (geoip.dat) становится его файлом и второй раз не качается.
func (s *Store) SetDefault(siteURL, ipURL string) {
	site, ip := builtinByURL("geosite", siteURL), builtinByURL("geoip", ipURL)
	s.mu.Lock()
	changed := s.defSite != site || s.defIP != ip || s.siteURL != siteURL || s.ipURL != ipURL
	s.defSite, s.defIP, s.siteURL, s.ipURL = site, ip, siteURL, ipURL
	s.mu.Unlock()
	if !changed {
		return
	}
	src := s.readSources()
	for _, f := range []struct{ kind, path, def string }{{"geosite", s.sitePath(), site}, {"geoip", s.ipPath(), ip}} {
		tag := builtinByURL(f.kind, src[f.kind])
		if src[f.kind] == "" {
			tag = f.def // откуда файл, не записано: он служил источнику по умолчанию
		}
		if tag == "" {
			continue
		}
		dst := s.extraPath(f.kind, tag)
		if _, err := os.Stat(dst); err == nil { // у источника уже есть свой файл
			_ = os.Remove(f.path)
			_ = os.Remove(catsPath(f.path))
			continue
		}
		if os.Rename(f.path, dst) == nil {
			_ = os.Rename(catsPath(f.path), catsPath(dst))
		}
	}
}

// canon приводит имя категории к виду «источник:категория».
func (s *Store) canon(kind, cat string, tags map[string]bool) string {
	if tag, _, ok := strings.Cut(cat, ":"); ok && tags[tag] {
		return cat
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	def := s.defSite
	if kind == "geoip" {
		def = s.defIP
	}
	if def == "" {
		return cat
	}
	return def + ":" + cat
}

// active — встроенные источники, с которыми сейчас работают: названы в правилах, выбраны по
// умолчанию, открыты в каталоге или уже скачаны. Набор пользователя с тем же именем важнее.
func (s *Store) active() []Extra {
	s.mu.RLock()
	defer s.mu.RUnlock()
	taken := map[string]bool{}
	for _, e := range s.extra {
		taken[e.Tag] = true
	}
	var out []Extra
	for _, b := range builtins {
		if taken[b.tag] {
			continue
		}
		on := s.opened[b.tag] || b.tag == s.defSite || b.tag == s.defIP
		for _, list := range [][]string{s.needSites, s.needIPs} {
			for _, n := range list {
				on = on || strings.HasPrefix(n, b.tag+":")
			}
		}
		for _, kind := range []string{"geosite", "geoip"} {
			if !on {
				_, err := os.Stat(s.extraPath(kind, b.tag))
				on = err == nil
			}
		}
		if on {
			out = append(out, Extra{Tag: b.tag, URL: b.site, Kind: "geosite"}, Extra{Tag: b.tag, URL: b.ip, Kind: "geoip"})
		}
	}
	return out
}

// job — один файл: скачивается, обновляется и ошибается независимо от остальных.
type job struct{ kind, tag, url, path string }

func (j job) label() string {
	if j.tag == "" {
		return j.kind
	}
	return j.tag + " (" + j.kind + ")"
}

func (s *Store) jobs() []job {
	var out []job
	s.mu.RLock()
	siteURL, ipURL, defSite, defIP := s.siteURL, s.ipURL, s.defSite, s.defIP
	s.mu.RUnlock()
	if siteURL != "" && defSite == "" {
		out = append(out, job{"geosite", "", siteURL, s.sitePath()})
	}
	if ipURL != "" && defIP == "" {
		out = append(out, job{"geoip", "", ipURL, s.ipPath()})
	}
	for _, e := range s.extraList() {
		out = append(out, job{e.Kind, e.Tag, e.URL, s.extraPath(e.Kind, e.Tag)})
	}
	return out
}

// Request — что скачать.
type Request struct {
	Tag       string        // только этот источник («» — все)
	Force     bool          // скачать заново, даже если файлы на месте
	MaxAge    time.Duration // обновить файлы старше (0 — по возрасту не обновлять)
	AllowHTTP bool
}

// needs — файл j пора скачать.
func (s *Store) needs(j job, r Request) bool {
	if r.Tag != "" && r.Tag != j.tag {
		return false
	}
	used := len(s.wanted(j.path)) > 0
	if r.Force && (used || r.Tag != "" || !IsBuiltin(j.tag)) {
		return true // «обновить все» не трогает источники, которые правилам не нужны
	}
	s.mu.RLock()
	opened := s.opened[j.tag]
	s.mu.RUnlock()
	if !used && !(opened || (j.tag != "" && !IsBuiltin(j.tag))) {
		return false // источник ничем не занят: качать и обновлять нечего
	}
	if s.stale(j.path) {
		return true
	}
	fi, err := os.Stat(j.path)
	return used && r.MaxAge > 0 && err == nil && time.Since(fi.ModTime()) > r.MaxAge
}

// Pending — есть ли что скачивать по запросу r.
func (s *Store) Pending(r Request) bool {
	for _, j := range s.jobs() {
		if s.needs(j, r) {
			return true
		}
	}
	return false
}

// Refresh скачивает нужные файлы, не больше двух сразу. Сбой одного источника остальным не
// мешает: его ошибка видна у него, прежний файл остаётся рабочим.
func (s *Store) Refresh(ctx context.Context, r Request) (done int, err error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return 0, err
	}
	var todo []job
	for _, j := range s.jobs() {
		if s.needs(j, r) {
			todo = append(todo, j)
		}
	}
	s.mu.Lock()
	if s.busy == nil {
		s.busy, s.fileErr = map[string]bool{}, map[string]string{}
	}
	for _, j := range todo {
		s.busy[j.path] = true
	}
	s.mu.Unlock()
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []string
		sem  = make(chan struct{}, 2)
	)
	for _, j := range todo {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			err := s.fetch(ctx, j.url, j.path, r.AllowHTTP)
			s.mu.Lock()
			delete(s.busy, j.path)
			delete(s.fileErr, j.path)
			if err != nil {
				s.fileErr[j.path] = err.Error()
			}
			s.mu.Unlock()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, j.label()+": "+err.Error())
				return
			}
			done++
			if j.tag == "" {
				s.noteSource(j.kind, j.url)
			}
			if j.kind == "geosite" && IconBase(j.url, r.AllowHTTP) != "" {
				s.PruneIcons()
			}
		}()
	}
	wg.Wait()
	s.pruneExtra()
	if len(errs) > 0 {
		sort.Strings(errs)
		return done, errors.New(strings.Join(errs, "; "))
	}
	return done, nil
}

// Start запускает Refresh в фоне и сразу возвращается. Запросы, пришедшие во время работы,
// выполняются следом: ни один не теряется и два скачивания одного файла не пересекаются.
// OnDone вызывается после каждого прохода.
func (s *Store) Start(r Request) {
	s.mu.Lock()
	if r.Tag != "" {
		if s.opened == nil {
			s.opened = map[string]bool{}
		}
		s.opened[r.Tag] = true
	}
	s.queue = append(s.queue, r)
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running, s.idle = true, make(chan struct{})
	s.mu.Unlock()
	go func() {
		for {
			s.mu.Lock()
			if len(s.queue) == 0 {
				s.running = false
				close(s.idle)
				s.mu.Unlock()
				return
			}
			next := s.queue[0]
			s.queue = s.queue[1:]
			s.mu.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			done, err := s.Refresh(ctx, next)
			cancel()
			if s.OnDone != nil && (done > 0 || err != nil) {
				s.OnDone(done, err)
			}
		}
	}()
}

// Busy — идёт фоновое скачивание.
func (s *Store) Busy() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running
}

// Wait ждёт конца фонового скачивания.
func (s *Store) Wait() {
	s.mu.RLock()
	idle, running := s.idle, s.running
	s.mu.RUnlock()
	if running {
		<-idle
	}
}

// SourceStatus — состояние источника для UI. Tag "" — свои ссылки.
type SourceStatus struct {
	Tag     string     `json:"tag"`
	Default bool       `json:"default"` // к нему относятся теги без имени источника
	Used    int        `json:"used"`    // сколько категорий нужно правилам
	Busy    bool       `json:"busy"`
	Error   string     `json:"error,omitempty"`
	Site    FileStatus `json:"geosite"`
	IP      FileStatus `json:"geoip"`
}

// Sources — встроенные источники и, если заданы, свои ссылки.
func (s *Store) Sources() []SourceStatus {
	s.mu.RLock()
	defSite, defIP, custom := s.defSite, s.defIP, (s.siteURL != "" && s.defSite == "") || (s.ipURL != "" && s.defIP == "")
	taken := map[string]bool{}
	for _, e := range s.extra {
		taken[e.Tag] = true
	}
	s.mu.RUnlock()
	var out []SourceStatus
	add := func(tag string, def bool, site, ip string) {
		st := SourceStatus{Tag: tag, Default: def, Site: fileStatus(site), IP: fileStatus(ip), Used: len(s.wanted(site)) + len(s.wanted(ip))}
		compactInfo(&st.Site, site)
		compactInfo(&st.IP, ip)
		s.mu.RLock()
		st.Busy = s.busy[site] || s.busy[ip]
		var errs []string
		for _, f := range []struct{ kind, path string }{{"geosite", site}, {"geoip", ip}} {
			if e := s.fileErr[f.path]; e != "" {
				errs = append(errs, f.kind+": "+e)
			}
		}
		s.mu.RUnlock()
		st.Error = strings.Join(errs, "; ")
		out = append(out, st)
	}
	for _, b := range builtins {
		if !taken[b.tag] {
			add(b.tag, b.tag == defSite || b.tag == defIP, s.extraPath("geosite", b.tag), s.extraPath("geoip", b.tag))
		}
	}
	if custom {
		add("", true, s.sitePath(), s.ipPath())
	}
	return out
}

// RemoveSource удаляет файлы встроенного источника, который не нужен правилам.
func (s *Store) RemoveSource(tag string) error {
	if !IsBuiltin(tag) {
		return errors.New("неизвестный источник")
	}
	for _, kind := range []string{"geosite", "geoip"} {
		if len(s.wanted(s.extraPath(kind, tag))) > 0 {
			return errors.New("источник нужен правилам: сначала уберите из них его условия")
		}
	}
	if s.Busy() {
		return errors.New("идёт скачивание баз, повторите позже")
	}
	s.mu.Lock()
	delete(s.opened, tag)
	s.mu.Unlock()
	for _, kind := range []string{"geosite", "geoip"} {
		p := s.extraPath(kind, tag)
		_ = os.Remove(p)
		_ = os.Remove(catsPath(p))
		s.mu.Lock()
		delete(s.fileErr, p)
		s.mu.Unlock()
	}
	return nil
}

// SourceCategories — категории источника tag ("" — источник по умолчанию), без имени источника.
func (s *Store) SourceCategories(kind, tag string) []string {
	if tag == "" {
		return s.Categories(kind)
	}
	p := s.extraPath(kind, tag)
	if !reExtraTag.MatchString(tag) || filepath.Dir(p) != filepath.Clean(s.Dir) {
		return nil
	}
	return s.cachedCategories("extra:"+kind+":"+tag, p)
}

// IconSource — сервер значков для сайта site: им служит источник вида IPList, у которого этот
// сайт есть в списке ("" — такого нет).
func (s *Store) IconSource(site string, allowHTTP bool) string {
	has := func(list []string) bool {
		i := sort.SearchStrings(list, site)
		return i < len(list) && list[i] == site
	}
	for _, b := range builtins {
		if base := IconBase(b.site, allowHTTP); base != "" && has(s.SourceCategories("geosite", b.tag)) {
			return base
		}
	}
	s.mu.RLock()
	u := s.siteURL
	s.mu.RUnlock()
	if base := IconBase(u, allowHTTP); base != "" && has(s.Categories("geosite")) {
		return base
	}
	return ""
}

// NamedSources — имена источников и наборов вида kind, которые можно указать в правиле. Источник
// по умолчанию сюда не входит: его категории подсказываются без имени.
func (s *Store) NamedSources(kind string) []string {
	s.mu.RLock()
	def := s.defSite
	if kind == "geoip" {
		def = s.defIP
	}
	s.mu.RUnlock()
	var out []string
	for _, e := range s.extraList() {
		if e.Kind == kind && e.Tag != def {
			out = append(out, e.Tag)
		}
	}
	return out
}
