package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"awg31/internal/bgpfeed"
	"awg31/internal/geo"
	"awg31/internal/policy"
	"awg31/internal/store"
)

// bgpFeedView — сервер для интерфейса: пароль наружу не уходит, видно только, что он задан.
type bgpFeedView struct {
	store.BGPFeed
	Pass    string `json:"pass,omitempty"` // перекрывает поле настройки
	PassSet bool   `json:"pass_set"`
	Used    int    `json:"used"` // сколько списков сервера стоит в правилах
}

func (s *Server) bgpView() map[string]any {
	st := s.cfg.Store.Snapshot()
	feeds := []bgpFeedView{}
	for _, f := range st.BGPFeeds {
		v := bgpFeedView{BGPFeed: f, PassSet: f.Pass != "", Used: len(feedTags(st.PolicySettings().Rules, f.ID))}
		v.BGPFeed.Pass = ""
		feeds = append(feeds, v)
	}
	out := map[string]any{"feeds": feeds, "presets": bgpfeed.Presets, "bgp_status": []bgpfeed.Status{}}
	if s.cfg.BGP != nil {
		out["bgp_status"] = s.cfg.BGP.Status()
	}
	return out
}

// feedTags — списки сервера id, которые стоят в правилах.
func feedTags(rules, id string) map[string]bool {
	list, _ := policy.Parse(rules)
	out := map[string]bool{}
	for _, r := range list {
		if tag, ok := strings.CutPrefix(r.Value, geo.FeedTag+":"+id+":"); ok && r.Kind == policy.KindGeoIP {
			out[tag] = true
		}
	}
	return out
}

func (s *Server) handleGetBGP(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, http.StatusOK, s.bgpView())
}

type bgpFeedIn struct {
	store.BGPFeed
	DropPass bool `json:"drop_pass"` // убрать пароль; пустой пароль без этого — оставить прежний
}

// mergeFeed возвращает сервер из запроса с прежним паролем и идентификатором сеанса. Пароль
// вводили для прежнего адреса, на новый он сам собой не уходит.
func mergeFeed(in bgpFeedIn, old []store.BGPFeed) (store.BGPFeed, error) {
	f := in.BGPFeed
	for _, o := range old {
		if o.ID != strings.ToLower(strings.TrimSpace(f.ID)) {
			continue
		}
		f.RouterID = o.RouterID
		if f.Pass == "" && !in.DropPass && o.Pass != "" {
			if bgpfeed.Normalize(f).Addr != o.Addr {
				return f, fmt.Errorf("BGP-сервер «%s»: адрес изменился, введите пароль заново", f.Name)
			}
			f.Pass = o.Pass
		}
	}
	return bgpfeed.Normalize(f), nil
}

func (s *Server) handlePutBGP(w http.ResponseWriter, r *http.Request, _ string) {
	var body struct {
		Feeds []bgpFeedIn `json:"feeds"`
	}
	if !decode(w, r, &body, 32<<10) {
		return
	}
	snap := s.cfg.Store.Snapshot()
	list, have := []store.BGPFeed{}, map[string]bool{}
	for _, in := range body.Feeds {
		f, err := mergeFeed(in, snap.BGPFeeds)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		list, have[f.ID] = append(list, f), true
	}
	if err := bgpfeed.Validate(list); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	for _, o := range snap.BGPFeeds {
		if !have[o.ID] && len(feedTags(snap.PolicySettings().Rules, o.ID)) > 0 {
			writeErr(w, http.StatusConflict, fmt.Sprintf("BGP-сервер «%s» нужен правилам: сначала уберите из них его списки", o.Name))
			return
		}
	}
	s.remember("bgp", "")
	if err := s.cfg.Store.Update(func(st *store.State) error { st.BGPFeeds = list; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.cfg.BGP != nil {
		s.cfg.BGP.Wake()
	}
	s.cfg.Logf("BGP servers: %d", len(list))
	writeJSON(w, http.StatusOK, s.bgpView())
}

// handleCheckBGP пробует соединиться с сервером, в том числе ещё не сохранённым.
func (s *Server) handleCheckBGP(w http.ResponseWriter, r *http.Request, _ string) {
	var in bgpFeedIn
	if !decode(w, r, &in, 8<<10) {
		return
	}
	if s.cfg.BGP == nil {
		writeErr(w, http.StatusConflict, "BGP-серверы работают только в режиме шлюза")
		return
	}
	f, err := mergeFeed(in, s.cfg.Store.Snapshot().BGPFeeds)
	if err == nil {
		err = bgpfeed.Validate([]store.BGPFeed{f})
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := timeout(r, 45*time.Second)
	defer cancel()
	via, err := s.cfg.BGP.Check(ctx, f)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"via": via})
}
