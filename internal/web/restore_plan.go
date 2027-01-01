package web

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"awg31/internal/conf"
	"awg31/internal/geo"
	"awg31/internal/policy"
	"awg31/internal/store"
)

// restorePlan — что изменит копия. Ничего не применяет; ключей и паролей в ответе нет.
type restorePlan struct {
	Created time.Time   `json:"created"`
	Version string      `json:"version,omitempty"`
	Tunnels tunnelsPlan `json:"tunnels"`
	// Тексты правил: названия правил собирает страница, они те же, что в редакторе.
	RulesWas   string   `json:"rules_was"`
	RulesNow   string   `json:"rules_now"`
	CountWas   int      `json:"count_was"`
	CountNow   int      `json:"count_now"`
	DefaultWas string   `json:"default_was"`
	DefaultNow string   `json:"default_now"`
	EnabledWas bool     `json:"enabled_was"`
	EnabledNow bool     `json:"enabled_now"`
	Devices    listPlan `json:"devices"`
	Groups     listPlan `json:"groups"`
	Changed    []string `json:"changed"` // разделы, которые станут другими: schedule, lists, router …
	Same       []string `json:"same"`
}

type tunnelsPlan struct {
	Gone    []string       `json:"gone"`
	Changed []tunnelChange `json:"changed"`
	Added   []string       `json:"added"`
	Same    []string       `json:"same"`
}

// tunnelChange — туннель с другим конфигом. Was и Now — адреса серверов, если различаются они.
type tunnelChange struct {
	Name string `json:"name"`
	Was  string `json:"was,omitempty"`
	Now  string `json:"now,omitempty"`
}

type listPlan struct {
	Was     int      `json:"was"`
	Now     int      `json:"now"`
	Gone    []string `json:"gone"`
	Added   []string `json:"added"`
	Changed []string `json:"changed"`
}

// diffList сравнивает списки по ключу; name — как показать.
func diffList[T any](was, now []T, key, name func(T) string) listPlan {
	p := listPlan{Was: len(was), Now: len(now), Gone: []string{}, Added: []string{}, Changed: []string{}}
	old := map[string]T{}
	for _, x := range was {
		old[key(x)] = x
	}
	for _, x := range now {
		o, ok := old[key(x)]
		switch {
		case !ok:
			p.Added = append(p.Added, name(x))
		case !sameJSON(o, x):
			p.Changed = append(p.Changed, name(x))
		}
		delete(old, key(x))
	}
	for _, x := range was {
		if _, left := old[key(x)]; left {
			p.Gone = append(p.Gone, name(x))
		}
	}
	return p
}

// sameJSON — одинаково ли значения хранятся: пустой и отсутствующий списки не различаются.
func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	var u, v any
	_, _ = json.Unmarshal(x, &u), json.Unmarshal(y, &v)
	return reflect.DeepEqual(u, v)
}

func endpoint(text string) string {
	c, err := conf.Parse(text)
	if err != nil {
		return ""
	}
	if e := c.Summary().Endpoints; len(e) > 0 {
		return e[0]
	}
	return ""
}

// planRestore сравнивает копию с нынешними настройками. keepSubs — возврат к копии с роутера: конфиг,
// который приходит по подписке, он не откатывает.
func (s *Server) planRestore(st store.State, profiles map[string]string, keepSubs bool) (*restorePlan, error) {
	cur := s.cfg.Store.Snapshot()
	st = cloneRouter(st)
	st.AdoptInstall(cur)
	p := &restorePlan{Tunnels: tunnelsPlan{Gone: []string{}, Changed: []tunnelChange{}, Added: []string{}, Same: []string{}}, Changed: []string{}, Same: []string{}}
	names, err := s.cfg.Store.ListProfiles()
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		next, ok := profiles[n]
		if !ok {
			p.Tunnels.Gone = append(p.Tunnels.Gone, n)
			continue
		}
		text, err := s.cfg.Store.ReadProfile(n)
		if err != nil {
			return nil, err
		}
		if text == next || (keepSubs && cur.Subs[n].URL != "" && cur.Subs[n].URL == st.Subs[n].URL) {
			p.Tunnels.Same = append(p.Tunnels.Same, n)
			continue
		}
		c := tunnelChange{Name: n}
		if a, b := endpoint(text), endpoint(next); a != b {
			c.Was, c.Now = a, b
		}
		p.Tunnels.Changed = append(p.Tunnels.Changed, c)
	}
	for n := range profiles {
		if !slices.Contains(names, n) {
			p.Tunnels.Added = append(p.Tunnels.Added, n)
		}
	}
	slices.Sort(p.Tunnels.Added)

	a, b := cur.PolicySettings(), st.PolicySettings()
	b.Rules = geo.NameTags(b.Rules, b.GeoSiteURL, b.GeoIPURL) // так их запишет и восстановление
	p.RulesWas, p.RulesNow = a.Rules, b.Rules
	_, p.CountWas = policy.Blocks(a.Rules)
	_, p.CountNow = policy.Blocks(b.Rules)
	p.DefaultWas, p.DefaultNow, p.EnabledWas, p.EnabledNow = a.DefaultAction, b.DefaultAction, a.Enabled, b.Enabled
	p.Devices = diffList(cur.Devices, st.Devices, func(d store.Device) string { return d.ID }, func(d store.Device) string {
		if d.Name != "" {
			return d.Name
		}
		return d.Addr
	})
	group := func(g store.Group) string { return g.Name }
	p.Groups = diffList(cur.Groups, st.Groups, group, group)

	// в «Списках и DNS» хранится всё, кроме самих правил и того, что им сопутствует
	for _, x := range []*store.Policy{&a, &b} {
		x.Rules, x.Enabled, x.DefaultAction, x.Scenario = "", false, "", ""
	}
	subs := func(m map[string]store.Sub) map[string][3]any {
		out := map[string][3]any{}
		for n, x := range m {
			out[n] = [3]any{x.URL, x.PinSHA256, x.IntervalMin}
		}
		return out
	}
	inbound := func(x store.State) any {
		con := map[string]bool{}
		for n := range x.Inbound {
			con[n] = x.InboundConsole(n)
		}
		for n := range x.InboundCon {
			con[n] = x.InboundConsole(n)
		}
		return []any{onlyTrue(x.Inbound), onlyTrue(con), onlyTrue(x.InboundNet)}
	}
	for _, x := range []struct {
		key  string
		same bool
	}{
		{"lists", sameJSON(a, b)},
		{"bgp", len(cur.BGPFeeds)+len(st.BGPFeeds) == 0 || sameJSON(cur.BGPFeeds, st.BGPFeeds)},
		{"schedule", len(cur.Schedule)+len(st.Schedule) == 0 || sameJSON(cur.Schedule, st.Schedule)},
		{"subs", sameJSON(subs(cur.Subs), subs(st.Subs))},
		{"failover", sameJSON(cur.FailoverSettings(), st.FailoverSettings()) && slices.Equal(cur.Priority, st.Priority)},
		{"router", cur.NoUndo == st.NoUndo && sameJSON(cur.VPNDown, st.VPNDown) && sameJSON(cur.RouterSettings(), st.RouterSettings())},
		{"notify", sameJSON(cur.NotifySettings(), st.NotifySettings())},
		{"inbound", sameJSON(inbound(cur), inbound(st))},
	} {
		if x.same {
			p.Same = append(p.Same, x.key)
		} else {
			p.Changed = append(p.Changed, x.key)
		}
	}
	return p, nil
}

// cloneRouter — копия с собственными настройками роутера: их будут менять.
func cloneRouter(st store.State) store.State {
	if st.Router != nil {
		r := *st.Router
		st.Router = &r
	}
	return st
}

func onlyTrue(m map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k, v := range m {
		if v {
			out[k] = true
		}
	}
	return out
}

// handleRestorePlan показывает, что изменит файл копии. Пароль консоли нужен только для самого восстановления.
func (s *Server) handleRestorePlan(w http.ResponseWriter, r *http.Request, _ string) {
	var body struct {
		BackupPassword string          `json:"backup_password"`
		Backup         json.RawMessage `json:"backup"`
	}
	if !decode(w, r, &body, maxBackup) {
		return
	}
	b, err := openBackup(body.Backup, body.BackupPassword)
	if err == nil {
		err = checkBackup(b, s.cfg.AllowHTTPSubs)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.writePlan(w, b, false)
}

// handleCopyPlan показывает, что изменит возврат к копии, которую контейнер сделал сам.
func (s *Server) handleCopyPlan(w http.ResponseWriter, r *http.Request, _ string) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	c, err := s.cfg.Store.OpenCopy(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	s.writePlan(w, backupFile{State: c.State, Profiles: c.Profiles}, true)
}

func (s *Server) writePlan(w http.ResponseWriter, b backupFile, keepSubs bool) {
	p, err := s.planRestore(b.State, b.Profiles, keepSubs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	p.Created, p.Version = b.Created, b.Version
	writeJSON(w, http.StatusOK, p)
}
