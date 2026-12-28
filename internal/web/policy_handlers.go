package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"awg31/internal/dns"
	"awg31/internal/geo"
	"awg31/internal/policy"
	"awg31/internal/store"
)

type policyView struct {
	Settings store.Policy      `json:"settings"`
	Stats    policy.Stats      `json:"stats"`
	Geo      *geo.Status       `json:"geo,omitempty"`
	GeoExtra []geo.ExtraStatus `json:"geo_extra"`
	// GeoSources — встроенные источники (и свои ссылки), каждый со своим состоянием.
	GeoSources []geo.SourceStatus `json:"geo_sources"`
	GeoBusy    bool               `json:"geo_busy"` // базы скачиваются в фоне
	Gateway    bool               `json:"gateway"`
	DNS        bool               `json:"dns"`
	DNSError   string             `json:"dns_error,omitempty"` // включён, но порт не открылся
	DNSCache   *dns.CacheStats    `json:"dns_cache,omitempty"`
	// DNSProviders — публичные серверы со встроенными адресами; DNSStatus — как отвечали выбранные.
	DNSProviders []dns.Provider            `json:"dns_providers"`
	DNSStatus    map[string][]dns.UpStatus `json:"dns_status,omitempty"`
	// Cover — охват категорий geosite; HardNames — домены, адреса которых заранее не узнать.
	Cover     map[string]policy.Cover `json:"cover,omitempty"`
	HardNames []string                `json:"hard_names,omitempty"`
	// Router — сколько сетей не вошло в предел списка роутера (nil — всё вошло или интеграция выключена).
	Router *routerOver `json:"router,omitempty"`
	// Scenario — «Что идёт через VPN» и расписание.
	Scenario scenarioView `json:"scenario"`
	Errors   []string     `json:"errors,omitempty"`
}

type routerOver struct {
	Dropped int `json:"dropped"`
	Limit   int `json:"limit"`
}

// dnsError — почему включённый форвардер не работает.
func (s *Server) dnsError() string {
	if s.cfg.DNS == nil {
		return ""
	}
	return s.cfg.DNS.BindError()
}

func (s *Server) policyView() policyView {
	o := s.cfg.Tunnels.Options()
	v := policyView{Settings: s.cfg.Store.Snapshot().PolicySettings(), Gateway: o.AutoRoute && o.LanIface != "", DNS: s.cfg.DNSEnabled && s.dnsError() == "", DNSError: s.dnsError(), Scenario: s.scenarioView()}
	if s.cfg.Policy != nil {
		v.Stats, v.Cover, v.HardNames = s.cfg.Policy.Stats(), s.cfg.Policy.Cover(), policy.HardNames()
	}
	if s.cfg.Router != nil && s.cfg.Store.Snapshot().RouterSettings().Mode != store.RouterOff {
		if st := s.cfg.Router.Status(); st.Dropped > 0 {
			v.Router = &routerOver{st.Dropped, st.Limit}
		}
	}
	if s.cfg.DNSCache != nil {
		if cs, ok := s.cfg.DNSCache(); ok {
			v.DNSCache = &cs
		}
	}
	v.DNSProviders = dns.Providers
	if s.cfg.DNS != nil {
		v.DNSStatus = map[string][]dns.UpStatus{"proxy": s.cfg.DNS.Status(v.Settings.ProxyDNS), "direct": s.cfg.DNS.Status(v.Settings.DirectDNS)}
	}
	v.GeoExtra, v.GeoSources = []geo.ExtraStatus{}, []geo.SourceStatus{}
	if s.cfg.Geo != nil {
		g := s.cfg.Geo.Status()
		v.Geo = &g
		v.GeoExtra, v.GeoSources, v.GeoBusy = s.cfg.Geo.ExtraStatus(), s.cfg.Geo.Sources(), s.cfg.Geo.Busy()
	}
	return v
}

// validatePolicy проверяет настройки и возвращает все ошибки сразу.
func validatePolicy(p store.Policy, allowHTTP bool) []string {
	var errs []string
	if !slices.Contains(store.Scenarios, p.Scenario) {
		errs = append(errs, "неизвестный сценарий")
	}
	if p.DefaultAction != "proxy" && p.DefaultAction != "direct" {
		errs = append(errs, "действие по умолчанию: proxy или direct")
	}
	_, lineErrs := policy.Parse(p.Rules)
	for i, e := range lineErrs {
		if i == 20 {
			errs = append(errs, fmt.Sprintf("… и ещё %d ошибок в правилах", len(lineErrs)-20))
			break
		}
		errs = append(errs, e.Error())
	}
	for _, l := range []struct{ title, list string }{{"DNS через VPN: ", p.ProxyDNS}, {"DNS мимо VPN: ", p.DirectDNS}} {
		missing, err := dns.CheckUpstreams(l.list, p.Hosts)
		if err != nil {
			errs = append(errs, l.title+err.Error())
		}
		for _, h := range missing {
			errs = append(errs, l.title+fmt.Sprintf("нет IP сервера %s: добавьте статическую запись", h))
		}
	}
	for _, u := range []string{p.GeoSiteURL, p.GeoIPURL} {
		if strings.TrimSpace(u) != "" {
			if err := geo.ValidURL(u, allowHTTP); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	if p.GeoUpdateHours < 0 || p.GeoUpdateHours > 720 {
		errs = append(errs, "период обновления баз: 0–720 часов")
	}
	if err := geo.ValidateExtra(policy.GeoExtra(p), allowHTTP); err != nil {
		errs = append(errs, err.Error())
	}
	return errs
}

// normalizeDNS приводит к одному виду статические записи и домашние имена. Запись, без которой не
// найти выбранный сервер, остаётся: её мог добавить сам контейнер, а страница ещё не знать о ней.
func normalizeDNS(p *store.Policy, old store.Policy) (errs []string) {
	hosts, err := dns.NormalizeHosts(p.Hosts)
	if err != nil {
		return []string{err.Error()}
	}
	for _, list := range []string{p.ProxyDNS, p.DirectDNS} {
		missing, _ := dns.CheckUpstreams(list, hosts)
		for _, m := range missing {
			for _, h := range old.Hosts {
				if h.Name == m && !slices.Contains(hosts, h) {
					hosts = append(hosts, h)
				}
			}
		}
	}
	p.Hosts = hosts
	if p.LocalNames, err = dns.NormalizeLocal(p.LocalNames); err != nil {
		errs = append(errs, err.Error())
	}
	return errs
}

// handleCheckDNS опрашивает серверы (в том числе ещё не сохранённые) и показывает их сертификаты.
func (s *Server) handleCheckDNS(w http.ResponseWriter, r *http.Request, _ string) {
	var body struct {
		Path    string          `json:"path"` // proxy | direct
		Servers string          `json:"servers"`
		Hosts   []store.DNSHost `json:"hosts"`
	}
	if !decode(w, r, &body, 32<<10) {
		return
	}
	if s.cfg.DNS == nil {
		writeErr(w, http.StatusConflict, "DNS-форвардер выключен")
		return
	}
	if body.Path != "proxy" && body.Path != "direct" {
		writeErr(w, http.StatusBadRequest, "укажите путь: proxy или direct")
		return
	}
	hosts, err := dns.NormalizeHosts(body.Hosts)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.cfg.DNS.Check(r.Context(), body.Path == "proxy", body.Servers, hosts)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dns_status": map[string][]dns.UpStatus{body.Path: res}})
}

func (s *Server) handleGetPolicy(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, http.StatusOK, s.policyView())
}

func (s *Server) handlePutPolicy(w http.ResponseWriter, r *http.Request, _ string) {
	var p store.Policy
	if !decode(w, r, &p, policy.MaxRulesBytes+16<<10) {
		return
	}
	p.DefaultAction = strings.ToLower(strings.TrimSpace(p.DefaultAction))
	if p.Scenario != "" && (p.Scenario == "pick") != (p.DefaultAction == "direct") {
		p.Scenario = "" // «остальной трафик» поменяли на странице «Правила»: сценарий больше не действует
	}
	p.Rules = geo.NameTags(p.Rules, p.GeoSiteURL, p.GeoIPURL)
	s.savePolicy(w, p, nil)
}

// savePolicy проверяет, сохраняет и применяет настройки; also — что ещё поменять вместе с ними.
func (s *Server) savePolicy(w http.ResponseWriter, p store.Policy, also func(*store.State)) {
	errs := normalizeDNS(&p, s.cfg.Store.Snapshot().PolicySettings())
	errs = append(errs, validatePolicy(p, s.cfg.AllowHTTPSubs)...)
	if len(errs) == 0 {
		snap := s.cfg.Store.Snapshot()
		for _, id := range deviceRefs(p.Rules) {
			if _, ok := snap.DeviceByID(id); !ok {
				errs = append(errs, "устройства @"+id+" нет в справочнике: добавьте его на странице «Устройства»")
			}
		}
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": errs[0], "errors": errs})
		return
	}
	if p.Enabled {
		if o := s.cfg.Tunnels.Options(); !o.AutoRoute || o.LanIface == "" {
			writeErr(w, http.StatusConflict, "маршрутизация по правилам работает только в режиме шлюза (AWG_AUTO_ROUTE=on и найден LAN-интерфейс)")
			return
		}
	}
	s.remember(policyChange(s.cfg.Store.Snapshot().PolicySettings(), p), "")
	if err := s.cfg.Store.Update(func(st *store.State) error {
		if also != nil {
			also(st)
		}
		st.Policy = &p
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var reloadErr error
	if s.cfg.Policy != nil {
		reloadErr = s.cfg.Policy.Reload()
	}
	// Недостающие базы скачиваются в фоне: ответ их не ждёт, готовые источники уже действуют,
	// а новый подключится сам, когда скачается (geo.Store.OnDone).
	fetching := p.Enabled && s.fetchMissingGeo(p)
	v := s.policyView()
	if reloadErr != nil && !fetching {
		v.Errors = append(v.Errors, "базы geo: "+reloadErr.Error())
	}
	s.cfg.Logf("policy: %s, default %s, rules %d", map[bool]string{true: "enabled", false: "disabled"}[p.Enabled], p.DefaultAction, v.Stats.Rules)
	writeJSON(w, http.StatusOK, v)
}

// fetchMissingGeo запускает скачивание баз, которые нужны правилам, но ещё не лежат на диске.
// Возвращает false, если качать нечего.
func (s *Server) fetchMissingGeo(p store.Policy) bool {
	if s.cfg.Geo == nil {
		return false
	}
	prepGeo(s.cfg.Geo, s.cfg.Store.Snapshot(), p)
	req := geo.Request{AllowHTTP: s.cfg.AllowHTTPSubs}
	if !s.cfg.Geo.Pending(req) {
		return false
	}
	s.cfg.Geo.Start(req)
	return true
}

// handleGeoIcon отдаёт значок сайта из списка IPList. Браузер панели наружу не ходит (CSP), поэтому
// значок берёт и кеширует контейнер. Подходят только сайты из скачанного списка IPList (или своей
// ссылки того же вида); у остальных источников значков нет (404).
func (s *Server) handleGeoIcon(w http.ResponseWriter, r *http.Request, _ string) {
	site := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("site")))
	if s.cfg.Geo == nil || !geo.IconSite(site) {
		writeErr(w, http.StatusNotFound, "значка нет")
		return
	}
	base := s.cfg.Geo.IconSource(site, s.cfg.AllowHTTPSubs)
	if base == "" {
		writeErr(w, http.StatusNotFound, "значка нет")
		return
	}
	ctx, cancel := timeout(r, 25*time.Second)
	defer cancel()
	data, ct, err := s.cfg.Geo.Icon(ctx, base, site, s.cfg.AllowHTTPSubs)
	if errors.Is(err, geo.ErrNoIcon) {
		writeErr(w, http.StatusNotFound, "значка нет")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}

func (s *Server) handleTestPolicy(w http.ResponseWriter, r *http.Request, _ string) {
	if q, ok := s.readTest(w, r); ok {
		writeJSON(w, http.StatusOK, s.explain(q))
	}
}

// testQuery — что проверяют: имя или адрес, а если заданы — устройство, протокол и порт.
type testQuery struct {
	name  string
	src   netip.Addr
	proto string
	port  uint16
}

func (s *Server) explain(q testQuery) testReply {
	res, steps, exit := s.cfg.Policy.Explain(q.name, q.src, q.proto, q.port)
	return testReply{s.withLabel(res), steps, exit}
}

func (s *Server) readTest(w http.ResponseWriter, r *http.Request) (out testQuery, ok bool) {
	var body struct {
		Query string `json:"query"`
		Src   string `json:"src"`   // IP устройства или @id (необязательно)
		Proto string `json:"proto"` // tcp | udp (необязательно)
		Port  int    `json:"port"`
	}
	if !decode(w, r, &body, 1024) {
		return out, false
	}
	q := strings.TrimSpace(body.Query)
	if q == "" || len(q) > 253 || s.cfg.Policy == nil {
		writeErr(w, http.StatusBadRequest, "укажите домен или IP-адрес")
		return out, false
	}
	if body.Src == "" && body.Proto == "" && body.Port == 0 {
		body.Port = 443
	}
	var src netip.Addr
	if id, ok := strings.CutPrefix(strings.TrimSpace(body.Src), "@"); ok {
		d, found := s.cfg.Store.Snapshot().DeviceByID(id)
		p, okp := d.Prefix()
		if !found || !okp {
			writeErr(w, http.StatusBadRequest, "устройства @"+id+" нет в справочнике")
			return out, false
		}
		src = p.Addr()
	} else if body.Src != "" {
		a, err := netip.ParseAddr(strings.TrimSpace(body.Src))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "устройство: IP-адрес или @устройство")
			return out, false
		}
		src = a
	}
	proto := strings.ToLower(body.Proto)
	if proto == "" {
		proto = "tcp"
	}
	if (proto != "tcp" && proto != "udp") || body.Port < 0 || body.Port > 65535 {
		writeErr(w, http.StatusBadRequest, "протокол tcp или udp, порт 0–65535")
		return out, false
	}
	return testQuery{q, src, proto, uint16(body.Port)}, true
}

// testReply — ответ проверки маршрута: решение, шаги к нему и действительный выход.
type testReply struct {
	policy.TestResult
	Steps []policy.Step `json:"steps"`
	Exit  policy.Exit   `json:"exit"`
}

// withLabel добавляет к ответу имя блока правила.
func (s *Server) withLabel(t policy.TestResult) policy.TestResult {
	if t.Line > 0 {
		if lb, ok := policy.Labels(s.cfg.Store.Snapshot().PolicyAt(time.Now()).Rules)[t.Line]; ok {
			t.Rule = lb.Name
		}
	}
	return t
}

// handleGeoUpdate скачивает базы заново в фоне: все или одного источника (tag). Ход и ошибки
// видны в geo_sources и geo_extra.
func (s *Server) handleGeoUpdate(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Geo == nil {
		writeErr(w, http.StatusNotImplemented, "базы geo не настроены")
		return
	}
	var body struct {
		Tag     string `json:"tag"`
		Missing bool   `json:"missing"` // только если файлов ещё нет
	}
	if r.ContentLength != 0 && !decode(w, r, &body, 256) {
		return
	}
	if body.Tag != "" && !geo.IsBuiltin(body.Tag) {
		writeErr(w, http.StatusBadRequest, "неизвестный источник")
		return
	}
	st := s.cfg.Store.Snapshot()
	prepGeo(s.cfg.Geo, st, st.PolicySettings())
	s.cfg.Geo.Start(geo.Request{Tag: body.Tag, Force: !body.Missing, AllowHTTP: s.cfg.AllowHTTPSubs})
	writeJSON(w, http.StatusOK, s.policyView())
}

// handleGeoRemove удаляет файлы источника, который не нужен правилам.
func (s *Server) handleGeoRemove(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Geo == nil {
		writeErr(w, http.StatusNotImplemented, "базы geo не настроены")
		return
	}
	if err := s.cfg.Geo.RemoveSource(r.PathValue("tag")); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.policyView())
}

// handleGeoCategories ищет категории в загруженных базах: нужен редактору правил, чтобы
// подсказать имена geosite/geoip вместо угадывания. Сначала совпадения с начала имени.
func (s *Server) handleGeoCategories(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Geo == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []string{}})
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "geosite" && kind != "geoip" {
		writeErr(w, http.StatusBadRequest, "kind: geosite или geoip")
		return
	}
	// all=1 — весь список категорий загруженной базы: из него редактор строит каталог IPList.
	if src := r.URL.Query().Get("source"); src == geo.FeedTag {
		items := []string{}
		if s.cfg.BGP != nil && kind == "geoip" {
			items = append(items, s.cfg.BGP.Tags()...)
		}
		writeJSON(w, http.StatusOK, map[string]any{"kind": kind, "items": items})
		return
	}
	if r.URL.Query().Get("all") == "1" {
		all := s.cfg.Geo.SourceCategories(kind, r.URL.Query().Get("source"))
		if len(all) > 5000 {
			all = all[:5000]
		}
		if all == nil {
			all = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"kind": kind, "items": all})
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	limit := 30
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v < limit {
		limit = v
	}
	items := []string{}
	if len(q) >= 2 && len(q) <= 64 {
		var prefix, inner []string
		cats := s.cfg.Geo.Categories(kind)
		for _, tag := range s.cfg.Geo.NamedSources(kind) {
			cats = append(cats, s.cfg.Geo.ExtraCategories(kind, tag)...)
		}
		for _, c := range cats {
			switch {
			case strings.HasPrefix(c, q):
				prefix = append(prefix, c)
			case strings.Contains(c, q):
				inner = append(inner, c)
			}
		}
		items = append(append(items, prefix...), inner...) // не nil: в JSON должен быть [], не null
		if len(items) > limit {
			items = items[:limit]
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": kind, "items": items})
}

// prepGeo передаёт хранилищу баз наборы, режим хранения и категории правил p — по ним
// собирается компактный файл при скачивании. Возвращает категории правил.
func prepGeo(g *geo.Store, st store.State, p store.Policy) (sites, ips []string) {
	rules, _ := policy.Parse(st.GeoRules(p.Rules))
	return policy.PrepareGeo(g, p, rules)
}
