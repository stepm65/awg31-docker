package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"awg31/internal/bgpfeed"
	"awg31/internal/geo"
	"awg31/internal/policy"
	"awg31/internal/store"
	"awg31/internal/version"
)

// Перенос настроек на другой роутер. В файле нет ни профилей, ни ключей, ни паролей, ни ссылок
// подписок: у каждого роутера они свои. Правила ссылаются на туннели и устройства по имени, поэтому
// то, чего на новом роутере нет, человек сопоставляет сам.
const transferFormat = "awg31-settings"

type transferFile struct {
	Format  string          `json:"format"`
	Version string          `json:"version"`
	Created time.Time       `json:"created"`
	Rules   *transferRules  `json:"rules,omitempty"`
	Lists   *transferLists  `json:"lists,omitempty"`
	Devices *[]store.Device `json:"devices,omitempty"`
}

type transferRules struct {
	Enabled  bool   `json:"enabled"`
	Default  string `json:"default_action"`
	Scenario string `json:"scenario,omitempty"`
	Text     string `json:"text"`
	// Names — имена устройств, на которые ссылаются правила. Номера (d1, d2) у каждого роутера свои,
	// и без имени правило для телевизора досталось бы чужому d1.
	Names map[string]string `json:"device_names,omitempty"`
}

type transferLists struct {
	Policy store.Policy `json:"settings"` // без правил
	BGP    []feedOut    `json:"bgp,omitempty"`
}

type feedOut struct {
	store.BGPFeed
	Locked bool `json:"needs_password,omitempty"` // сервер требовал пароль: его вводят заново
}

func (s *Server) handleTransferExport(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		Rules   bool `json:"rules"`
		Lists   bool `json:"lists"`
		Devices bool `json:"devices"`
	}
	if !decode(w, r, &in, 256) {
		return
	}
	if !in.Rules && !in.Lists && !in.Devices {
		writeErr(w, http.StatusBadRequest, "отметьте, что перенести")
		return
	}
	st := s.cfg.Store.Snapshot()
	p := st.PolicySettings()
	out := transferFile{Format: transferFormat, Version: version.Version, Created: time.Now().UTC()}
	if in.Rules {
		x := &transferRules{Enabled: p.Enabled, Default: p.DefaultAction, Scenario: p.Scenario, Text: geo.NameTags(p.Rules, p.GeoSiteURL, p.GeoIPURL), Names: map[string]string{}}
		for id := range ruleRefs(x.Text).devices {
			if d, ok := st.DeviceByID(id); ok {
				x.Names[id] = d.Name
			}
		}
		out.Rules = x
	}
	if in.Lists {
		p.Rules, p.Enabled, p.DefaultAction, p.Scenario = "", false, "", ""
		x := &transferLists{Policy: p}
		for _, f := range st.BGPFeeds {
			o := feedOut{BGPFeed: f, Locked: f.Pass != ""}
			o.Pass, o.RouterID = "", ""
			x.BGP = append(x.BGP, o)
		}
		out.Lists = x
	}
	if in.Devices {
		for i, d := range st.Devices { // временный режим — дело этого роутера
			if !d.Until.IsZero() {
				st.Devices[i].Mode, st.Devices[i].Back, st.Devices[i].Until = d.Back, "", time.Time{}
			}
		}
		out.Devices = &st.Devices
	}
	raw, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cfg.Logf("settings file for another router downloaded")
	attachment(w, "awg31-settings-"+time.Now().Format("20060102")+".json", "application/json")
	_, _ = w.Write(raw)
}

// ---------- ссылки в правилах ----------

// reRuleHead — начало строки правила: назначение с именем туннеля. Выключенные строки («#~») тоже.
var reRuleHead = regexp.MustCompile(`^(\s*(?:#~\s*)?)(?i:PROXY|VPN|TUNNEL)[@:]([A-Za-z0-9_-]+?)(?:\.conf)?([\s,]|$)`)

var reRuleSrc = regexp.MustCompile(`(\s)(?i:src)=(\S+)`)

// ruleBody — строка с условием: без примечания в конце; ok=false — это не правило.
func ruleBody(line string) (body, note string, ok bool) {
	tr := strings.TrimSpace(line)
	if tr == "" || (strings.HasPrefix(tr, "#") && !strings.HasPrefix(tr, "#~")) {
		return line, "", false
	}
	from := 0
	if strings.HasPrefix(tr, "#~") {
		from = strings.Index(line, "#~") + 2
	}
	if i := strings.Index(line[from:], "#"); i >= 0 {
		return line[:from+i], line[from+i:], true
	}
	return line, "", true
}

type refs struct{ tunnels, devices, sources map[string]int } // имя -> сколько правил на него ссылается

var reRuleSource = regexp.MustCompile(`(?i)\b(?:geosite|geoip):([a-z0-9_-]+(?::[a-z0-9_-]+)?):`)

// ruleRefs считает, на какие туннели, устройства и источники списков ссылаются правила.
func ruleRefs(text string) refs {
	of, _ := policy.Blocks(text)
	hit := [3]map[string]map[int]bool{{}, {}, {}}
	add := func(k int, name string, line int) {
		if hit[k][name] == nil {
			hit[k][name] = map[int]bool{}
		}
		hit[k][name][of[line]] = true
	}
	for i, line := range strings.Split(text, "\n") {
		body, _, ok := ruleBody(line)
		if !ok {
			continue
		}
		if m := reRuleHead.FindStringSubmatch(body); m != nil {
			add(0, m[2], i+1)
		}
		if m := reRuleSrc.FindStringSubmatch(body); m != nil {
			for _, x := range strings.Split(strings.ToLower(m[2]), ",") {
				if id, ok := strings.CutPrefix(x, "@"); ok {
					add(1, id, i+1)
				}
			}
		}
		if m := reRuleSource.FindStringSubmatch(body); m != nil {
			src := strings.ToLower(m[1])
			if !strings.HasPrefix(src, geo.FeedTag+":") {
				src, _, _ = strings.Cut(src, ":")
			}
			add(2, src, i+1)
		}
	}
	count := func(m map[string]map[int]bool) map[string]int {
		out := map[string]int{}
		for k, v := range m {
			out[k] = len(v)
		}
		return out
	}
	return refs{count(hit[0]), count(hit[1]), count(hit[2])}
}

// remapRules подставляет в правила туннели и устройства этого роутера. Туннель "" — просто «через
// VPN». Устройство "" — его здесь нет: оно убирается из правила, а правило только для него
// выключается, иначе оно стало бы общим для всех.
func remapRules(text string, tunnels, devices map[string]string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		body, note, ok := ruleBody(line)
		if !ok {
			continue
		}
		if m := reRuleHead.FindStringSubmatchIndex(body); m != nil {
			if to, ok := tunnels[body[m[4]:m[5]]]; ok {
				act := "PROXY"
				if to != "" {
					act += "@" + to
				}
				body = body[:m[3]] + act + body[m[6]:]
			}
		}
		drop := false
		body = reRuleSrc.ReplaceAllStringFunc(body, func(m string) string {
			p := reRuleSrc.FindStringSubmatch(m)
			var keep, gone []string
			for _, x := range strings.Split(p[2], ",") {
				if id, ref := strings.CutPrefix(strings.ToLower(x), "@"); ref {
					to, known := devices[id]
					if known && to == "" {
						gone = append(gone, "@unknown-"+id) // не @d1: здесь это может быть чужое устройство
						continue
					}
					if known {
						x = "@" + to
					}
				}
				if !slices.Contains(keep, x) {
					keep = append(keep, x)
				}
			}
			if len(keep) == 0 {
				drop, keep = true, gone
			}
			return p[1] + "src=" + strings.Join(keep, ",")
		})
		line = body + note
		if drop && !strings.HasPrefix(strings.TrimSpace(line), "#~") {
			line = "#~ " + strings.TrimSpace(line)
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

// ---------- проверка и применение ----------

type transferIn struct {
	File json.RawMessage `json:"file"`
	// Tunnels и Devices — что подставить вместо туннелей и устройств, которых здесь нет.
	Tunnels map[string]string `json:"tunnels"`
	Devices map[string]string `json:"devices"`
}

type missingRef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Rules int    `json:"rules"`
}

type transferPlan struct {
	policy  store.Policy
	feeds   []store.BGPFeed
	devices []store.Device

	Created time.Time      `json:"created"`
	Version string         `json:"version"`
	Rules   map[string]any `json:"rules,omitempty"`
	Lists   map[string]any `json:"lists,omitempty"`
	Devices map[string]any `json:"devices,omitempty"`
	// Tunnels и Missing — туннели и устройства из правил, которых на этом роутере нет.
	Tunnels []missingRef `json:"tunnels"`
	Missing []missingRef `json:"missing_devices"`
	Sources []missingRef `json:"missing_sources"` // источники списков, которых здесь нет
}

func (s *Server) planTransfer(in transferIn) (*transferPlan, error) {
	var f transferFile
	if json.Unmarshal(in.File, &f) != nil || f.Format != transferFormat || (f.Rules == nil && f.Lists == nil && f.Devices == nil) {
		return nil, errors.New("это не файл переноса настроек awg31")
	}
	st := s.cfg.Store.Snapshot()
	old := st.PolicySettings()
	pl := &transferPlan{policy: old, feeds: st.BGPFeeds, devices: st.Devices, Created: f.Created, Version: f.Version, Tunnels: []missingRef{}, Missing: []missingRef{}, Sources: []missingRef{}}

	profiles, _ := s.cfg.Store.ListProfiles()
	here := func(n string) bool { return slices.Contains(profiles, n) || st.HasGroup(n) }
	lost := map[string]int{} // туннели, которых здесь нет: сколько правил и устройств их называют
	for _, to := range in.Tunnels {
		if to != "" && !here(to) {
			return nil, fmt.Errorf("туннеля «%s» здесь нет", to)
		}
	}

	// Устройства: с тем же именем или адресом — то же самое, остальные добавляются. Здешние остаются.
	ids := map[string]string{}
	byName := func(name string) int {
		return slices.IndexFunc(pl.devices, func(d store.Device) bool { return strings.EqualFold(d.Name, strings.TrimSpace(name)) })
	}
	if f.Devices != nil {
		theirs, err := store.NormalizeDevices(*f.Devices)
		if err != nil {
			return nil, err
		}
		at, added := map[string]int{}, 0
		for _, d := range theirs {
			if t := d.ModeTunnel(); t != "" && !here(t) { // туннеля из режима здесь нет: его заменяет выбранный
				lost[t]++
				if d.Mode = store.DeviceVPN; in.Tunnels[t] != "" {
					d.Mode += "@" + in.Tunnels[t]
				}
			}
			p, _ := d.Prefix()
			i := byName(d.Name)
			if i < 0 { // тот же адрес под другим именем: перенесённое имя новее
				i = slices.IndexFunc(pl.devices, func(x store.Device) bool { q, ok := x.Prefix(); return ok && q == p })
			}
			from := d.ID
			if i < 0 {
				d.ID, i, added = "", len(pl.devices), added+1
				pl.devices = append(pl.devices, d)
			} else {
				d.ID = pl.devices[i].ID
				pl.devices[i] = d
			}
			at[from] = i
		}
		if pl.devices, err = store.NormalizeDevices(pl.devices); err != nil { // новым выдаются свободные номера
			return nil, err
		}
		for from, i := range at {
			ids[from] = pl.devices[i].ID
		}
		pl.Devices = map[string]any{"now": len(st.Devices), "new": len(pl.devices), "added": added}
	}

	if f.Lists != nil {
		p := f.Lists.Policy
		p.Rules, p.Enabled, p.DefaultAction, p.Scenario = old.Rules, old.Enabled, old.DefaultAction, old.Scenario
		if f.Rules == nil { // прежние правила без имени источника остаются при своём источнике
			p.Rules = geo.NameTags(old.Rules, old.GeoSiteURL, old.GeoIPURL)
		}
		pl.policy = p
		pass := []string{}
		pl.feeds = nil
		for _, x := range st.BGPFeeds { // здешние, которых нет в файле, остаются: на них могут ссылаться правила
			if !slices.ContainsFunc(f.Lists.BGP, func(o feedOut) bool { return strings.EqualFold(strings.TrimSpace(o.ID), x.ID) }) {
				pl.feeds = append(pl.feeds, x)
			}
		}
		for _, o := range f.Lists.BGP {
			o.Pass, o.RouterID = "", ""
			n := bgpfeed.Normalize(o.BGPFeed)
			for _, x := range st.BGPFeeds {
				if x.ID == n.ID {
					n.RouterID = x.RouterID
					if x.Addr == n.Addr {
						n.Pass = x.Pass
					}
				}
			}
			if o.Locked && n.Pass == "" {
				pass = append(pass, n.Name)
			}
			pl.feeds = append(pl.feeds, n)
		}
		if err := bgpfeed.Validate(pl.feeds); err != nil {
			return nil, err
		}
		extra := []string{}
		for _, x := range p.GeoExtra {
			extra = append(extra, x.Tag)
		}
		names := []string{}
		for _, x := range pl.feeds {
			names = append(names, x.Name)
		}
		pl.Lists = map[string]any{"proxy_dns": p.ProxyDNS, "direct_dns": p.DirectDNS, "hosts": len(p.Hosts), "extra": extra, "bgp": names, "need_password": pass}
	}

	if f.Rules != nil {
		text := f.Rules.Text
		if len(text) > policy.MaxRulesBytes {
			return nil, errors.New("файл повреждён: слишком длинные правила")
		}
		rr := ruleRefs(text)
		tun := map[string]string{}
		for n, c := range rr.tunnels {
			if here(n) {
				continue
			}
			tun[n] = in.Tunnels[n]
			lost[n] += c
		}
		dev := map[string]string{}
		for id, c := range rr.devices {
			if to, ok := ids[id]; ok {
				dev[id] = to
				continue
			}
			name := f.Rules.Names[id]
			if i := byName(name); name != "" && i >= 0 {
				dev[id] = pl.devices[i].ID
				continue
			}
			to := in.Devices[id]
			if to != "" && !slices.ContainsFunc(pl.devices, func(d store.Device) bool { return d.ID == to }) {
				return nil, fmt.Errorf("устройства @%s нет в справочнике", to)
			}
			dev[id] = to
			if name == "" {
				name = "@" + id
			}
			pl.Missing = append(pl.Missing, missingRef{id, name, c})
		}
		for src, c := range rr.sources {
			tag, feed, isFeed := strings.Cut(src, ":")
			known := geo.IsBuiltin(tag) || slices.ContainsFunc(pl.policy.GeoExtra, func(x store.GeoExtra) bool { return x.Tag == tag })
			if isFeed {
				known = slices.ContainsFunc(pl.feeds, func(x store.BGPFeed) bool { return x.ID == feed })
			}
			if !known {
				pl.Sources = append(pl.Sources, missingRef{src, src, c})
			}
		}
		o := s.cfg.Tunnels.Options()
		gateway := o.AutoRoute && o.LanIface != ""
		pl.policy.Rules, pl.policy.DefaultAction, pl.policy.Enabled = remapRules(text, tun, dev), f.Rules.Default, f.Rules.Enabled && gateway
		pl.policy.Scenario = f.Rules.Scenario
		_, was := policy.Blocks(old.Rules)
		_, now := policy.Blocks(text)
		pl.Rules = map[string]any{"now": was, "new": now, "default_now": old.DefaultAction, "default_new": f.Rules.Default, "enabled_now": old.Enabled, "enabled_new": pl.policy.Enabled}
	}
	for n, c := range lost {
		pl.Tunnels = append(pl.Tunnels, missingRef{n, n, c})
	}
	for _, l := range [][]missingRef{pl.Tunnels, pl.Missing, pl.Sources} {
		sort.Slice(l, func(i, j int) bool { return l[i].ID < l[j].ID })
	}
	if errs := normalizeDNS(&pl.policy, old); len(errs) > 0 {
		return nil, errors.New(errs[0])
	}
	if errs := validatePolicy(pl.policy, s.cfg.AllowHTTPSubs); len(errs) > 0 {
		return nil, errors.New(errs[0])
	}
	return pl, nil
}

func (s *Server) readTransfer(w http.ResponseWriter, r *http.Request) (*transferPlan, bool) {
	var in transferIn
	if !decode(w, r, &in, 1<<20) {
		return nil, false
	}
	pl, err := s.planTransfer(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return pl, true
}

// handleTransferCheck показывает, что изменит файл. Ничего не меняет.
func (s *Server) handleTransferCheck(w http.ResponseWriter, r *http.Request, _ string) {
	if pl, ok := s.readTransfer(w, r); ok {
		writeJSON(w, http.StatusOK, pl)
	}
}

func (s *Server) handleTransferApply(w http.ResponseWriter, r *http.Request, _ string) {
	pl, ok := s.readTransfer(w, r)
	if !ok {
		return
	}
	s.remember("import", "")
	if err := s.cfg.Store.Update(func(st *store.State) error {
		st.Policy, st.BGPFeeds, st.Devices = &pl.policy, pl.feeds, pl.devices
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.applyAll(r.Context())
	s.cfg.Logf("settings from another router applied (v%s, %s)", pl.Version, pl.Created.Format(time.RFC3339))
	writeJSON(w, http.StatusOK, pl)
}
