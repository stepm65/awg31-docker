package geo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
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
	{"roscomvpn", "https://raw.githubusercontent.com/hydraponique/roscomvpn-geosite/release/geosite.dat", ""}, // только домены: белый список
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
		if u := strings.TrimSpace(u); u != "" && b.url(kind) == u {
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

// iplistTopics — темы IPList, которых нет среди категорий других встроенных источников.
var iplistTopics = map[string]bool{"ai": true, "socials": true, "messengers": true, "video": true, "music": true, "games": true, "news": true, "education": true,
	"art": true, "tools": true, "hosting": true, "finance": true, "shop": true, "torrent": true, "casino": true, "porn": true}

var reBareTag = regexp.MustCompile(`(?i)\b(geosite|geoip):(?:(loyalsoldier|runetfreedom):)?([a-z0-9!@_.-]+)(:?)`)

// NameTags дописывает имя источника тегам правил, у которых его нет, чтобы смена источника по
// умолчанию их больше не касалась. Сайты и темы IPList узнаются по виду (youtube.com, messengers):
// у других источников таких имён нет. Остальные теги относятся к источнику по умолчанию. Если он
// задан своими ссылками, теги без имени не меняются. Сайт IPList, записанный за другим источником
// (runetfreedom:youtube.com — так делала смена источника в 0.9.17), возвращается к IPList.
func NameTags(rules, siteURL, ipURL string) string {
	def := map[string]string{"geosite": builtinByURL("geosite", siteURL), "geoip": builtinByURL("geoip", ipURL)}
	lines := strings.Split(rules, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#@") {
			continue // название правила
		}
		lines[i] = reBareTag.ReplaceAllStringFunc(line, func(m string) string {
			p := reBareTag.FindStringSubmatch(m)
			kind, tag := strings.ToLower(p[1]), strings.ToLower(p[3])
			src, named := def[kind], p[2] != ""
			if p[4] != "" || (src == "" && !named) {
				return m
			}
			if site := strings.Contains(tag, ".") || iplistTopics[tag]; site {
				src = "iplist"
			} else if named {
				return m
			} else if src == "iplist" && !strings.Contains("|discord|youtube|anime|jetbrains|", "|"+tag+"|") {
				return m // в IPList такого тега нет: оставляем как написано
			}
			return kind + ":" + src + ":" + tag
		})
	}
	return strings.Join(lines, "\n")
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
			out = append(out, Extra{Tag: b.tag, URL: b.site, Kind: "geosite"})
			if b.ip != "" {
				out = append(out, Extra{Tag: b.tag, URL: b.ip, Kind: "geoip"})
			}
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

	only map[string]bool // повтор после неудачи: только эти файлы
}

// needs — файл j пора скачать.
func (s *Store) needs(j job, r Request) bool {
	if !r.Force && r.Tag == "" && r.only == nil {
		s.mu.RLock()
		at, off := s.gaveUp[j.path]
		s.mu.RUnlock()
		if off && time.Since(at) < giveUp {
			return false
		}
	}
	if r.only != nil {
		return r.only[j.path]
	}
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

// Refresh скачивает нужные файлы одновременно. Сбой или медленная загрузка одного источника
// остальных не задерживает: каждый файл начинает действовать, как только скачался (OnFile), ошибка
// видна у своего источника, прежний файл остаётся рабочим. Один файл двумя запросами сразу не
// качается: второй дожидается первого и продолжает, только если файла всё ещё не хватает.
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
		s.busy, s.fileErr = map[string]int{}, map[string]string{}
		s.progress, s.tries = map[string][2]int64{}, map[string]int{}
		s.locks, s.gaveUp = map[string]*sync.Mutex{}, map[string]time.Time{}
	}
	for _, j := range todo {
		s.busy[j.path]++
		if s.locks[j.path] == nil {
			s.locks[j.path] = &sync.Mutex{}
		}
	}
	s.mu.Unlock()
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []string
	)
	for _, j := range todo {
		wg.Add(1)
		go func() {
			defer wg.Done()
			skipped, err := s.refreshFile(ctx, j, r)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				errs = append(errs, j.label()+": "+err.Error())
			case !skipped:
				done++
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

func (s *Store) refreshFile(ctx context.Context, j job, r Request) (skipped bool, err error) {
	s.mu.RLock()
	lock := s.locks[j.path]
	s.mu.RUnlock()
	waited := !lock.TryLock()
	if waited {
		lock.Lock()
	}
	defer lock.Unlock()
	finish := func(set func()) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.busy[j.path]--; s.busy[j.path] <= 0 {
			delete(s.busy, j.path)
		}
		set()
	}
	if waited && !s.needs(j, Request{Tag: r.Tag}) {
		finish(func() {})
		return true, nil
	}
	s.mu.Lock()
	delete(s.progress, j.path)
	delete(s.fileErr, j.path)
	s.mu.Unlock()
	err = s.fetch(ctx, j.url, j.path, r.AllowHTTP)
	finish(func() {
		if err != nil {
			s.fileErr[j.path] = err.Error()
			s.tries[j.path]++
			if isPermanent(err) {
				s.tries[j.path] = len(tune.retries) + 1
				s.gaveUp[j.path] = time.Now()
			}
		} else {
			delete(s.tries, j.path)
			delete(s.gaveUp, j.path)
		}
	})
	if err != nil {
		return false, err
	}
	if j.tag == "" {
		s.noteSource(j.kind, j.url)
	}
	if j.kind == "geosite" && IconBase(j.url, r.AllowHTTP) != "" {
		s.PruneIcons()
	}
	if s.OnFile != nil {
		s.OnFile()
	}
	return false, nil
}

// Start запускает Refresh в фоне и сразу возвращается. Запросы друг друга не ждут: медленный
// источник не задерживает те, что понадобились позже. После каждого прохода вызывается OnDone.
func (s *Store) Start(r Request) {
	s.mu.Lock()
	if r.Tag != "" {
		if s.opened == nil {
			s.opened = map[string]bool{}
		}
		s.opened[r.Tag] = true
	}
	if s.running == 0 {
		s.idle = make(chan struct{})
	}
	s.running++
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		done, err := s.Refresh(ctx, r)
		s.planRetry(r.AllowHTTP)
		if s.OnDone != nil && (done > 0 || err != nil) {
			s.OnDone(done, err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.running--; s.running == 0 {
			close(s.idle)
		}
	}()
}

// planRetry назначает повтор для файлов, которые не скачались: через минуту, пять, пятнадцать и
// тридцать. Дальше их подхватит обычная проверка раз в час.
func (s *Store) planRetry(allowHTTP bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retry != nil {
		s.retry.Stop()
		s.retry, s.retryAt = nil, time.Time{}
	}
	only, wait := map[string]bool{}, time.Duration(0)
	for path := range s.fileErr {
		if n := s.tries[path]; n > 0 && n <= len(tune.retries) {
			only[path] = true
			if w := tune.retries[n-1]; wait == 0 || w < wait {
				wait = w
			}
		}
	}
	if len(only) == 0 {
		return
	}
	s.retryAt = time.Now().Add(wait)
	s.retry = time.AfterFunc(wait, func() { s.Start(Request{AllowHTTP: allowHTTP, only: only}) })
}

func (s *Store) setProgress(path string, got, total int64) {
	s.mu.Lock()
	if s.progress != nil && s.busy[path] > 0 {
		s.progress[path] = [2]int64{got, total}
	}
	s.mu.Unlock()
}

// Busy — идёт фоновое скачивание.
func (s *Store) Busy() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.running > 0
}

// Wait ждёт конца фонового скачивания.
func (s *Store) Wait() {
	s.mu.RLock()
	idle, running := s.idle, s.running > 0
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
	Got     int64      `json:"got,omitempty"`   // сколько байт уже скачано
	Total   int64      `json:"total,omitempty"` // из скольких (0 — сервер не сказал)
	RetryAt *time.Time `json:"retry_at,omitempty"`
	Site    FileStatus `json:"geosite"`
	IP      FileStatus `json:"geoip"`
}

// sameError — у обоих файлов источника одна и та же ошибка: показать её достаточно один раз.
func (s *Store) sameError(site, ip string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fileErr[site] == s.fileErr[ip]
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
		st.Busy = s.busy[site]+s.busy[ip] > 0
		var errs []string
		unknown := false
		for _, f := range []struct{ kind, path string }{{"geosite", site}, {"geoip", ip}} {
			if p, ok := s.progress[f.path]; ok {
				st.Got += p[0]
				st.Total += p[1]
				unknown = unknown || p[1] <= 0
			}
			if e := s.fileErr[f.path]; e != "" {
				if !s.retryAt.IsZero() && s.tries[f.path] <= len(tune.retries) {
					at := s.retryAt
					st.RetryAt = &at
				}
				errs = append(errs, f.kind+": "+e)
			}
		}
		s.mu.RUnlock()
		if unknown {
			st.Total = 0
		}
		if !st.Busy {
			st.Got, st.Total = 0, 0
		}
		if len(errs) == 2 && s.sameError(site, ip) {
			errs = []string{strings.TrimPrefix(errs[0], "geosite: ")}
		}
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
	s.mu.RLock()
	busy := s.busy[s.extraPath("geosite", tag)]+s.busy[s.extraPath("geoip", tag)] > 0
	s.mu.RUnlock()
	if busy {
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
		delete(s.tries, p)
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
