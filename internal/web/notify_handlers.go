package web

import (
	"net/http"
	"strings"
	"time"

	"awg31/internal/notify"
	"awg31/internal/store"
	"awg31/internal/subfetch"
)

// notifyView — настройки уведомлений для интерфейса. Токен бота и адрес приёма —
// секреты: наружу уходит только факт, что они заданы, и адрес с замаскированным хвостом.
type notifyView struct {
	Enabled   bool     `json:"enabled"`
	Kind      string   `json:"kind"`
	ChatID    string   `json:"chat_id"`
	Name      string   `json:"name"`
	Lang      string   `json:"lang"`
	Mute      []string `json:"mute"`
	TokenSet  bool     `json:"token_set"`
	URLSet    bool     `json:"url_set"`
	URLMasked string   `json:"url_masked,omitempty"`
}

func (s *Server) notifyView() map[string]any {
	c := s.cfg.Store.Snapshot().NotifySettings()
	v := notifyView{Enabled: c.Enabled, Kind: c.Kind, ChatID: c.ChatID, Name: c.Name, Lang: c.Lang, Mute: append([]string{}, c.Mute...),
		TokenSet: c.Token != "", URLSet: c.URL != "", URLMasked: subfetch.MaskURL(c.URL)}
	if v.Lang == "" {
		v.Lang = "ru"
	}
	out := map[string]any{"settings": v, "types": notify.Types}
	if s.cfg.Notify != nil {
		out["status"] = s.cfg.Notify.Status()
	}
	return out
}

// mergeNotify принимает настройки из запроса. Пустые токен и адрес означают «оставить
// прежние»; поля чужого вида получателя сбрасываются, чтобы лишние секреты не копились.
func (s *Server) mergeNotify(w http.ResponseWriter, r *http.Request) (store.Notify, bool) {
	var in struct {
		Enabled bool     `json:"enabled"`
		Kind    string   `json:"kind"`
		Token   string   `json:"token"`
		ChatID  string   `json:"chat_id"`
		URL     string   `json:"url"`
		Name    string   `json:"name"`
		Lang    string   `json:"lang"`
		Mute    []string `json:"mute"`
	}
	if !decode(w, r, &in, 16<<10) {
		return store.Notify{}, false
	}
	cur := s.cfg.Store.Snapshot().NotifySettings()
	c := store.Notify{Enabled: in.Enabled, Kind: strings.TrimSpace(in.Kind), Name: strings.TrimSpace(in.Name), Lang: strings.TrimSpace(in.Lang)}
	seen := map[string]bool{}
	for _, m := range in.Mute {
		if !seen[m] {
			seen[m] = true
			c.Mute = append(c.Mute, m)
		}
	}
	token, url := strings.TrimSpace(in.Token), strings.TrimSpace(in.URL)
	if token == "" {
		token = cur.Token
	}
	if url == "" {
		url = cur.URL
	}
	switch c.Kind {
	case notify.KindTelegram:
		c.Token, c.ChatID = token, strings.TrimSpace(in.ChatID)
	case notify.KindJSON, notify.KindText:
		c.URL = url
	}
	if err := notify.Validate(c, false); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return store.Notify{}, false
	}
	return c, true
}

func (s *Server) handleGetNotify(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, http.StatusOK, s.notifyView())
}

func (s *Server) handlePutNotify(w http.ResponseWriter, r *http.Request, _ string) {
	c, ok := s.mergeNotify(w, r)
	if !ok {
		return
	}
	s.remember("notify", "")
	if err := s.cfg.Store.Update(func(st *store.State) error { st.Notify = &c; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cfg.Logf("notifications: enabled=%v, kind %s", c.Enabled, c.Kind)
	writeJSON(w, http.StatusOK, s.notifyView())
}

// handleTestNotify отправляет проверочное сообщение с настройками из формы (не сохраняя их).
func (s *Server) handleTestNotify(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Notify == nil {
		writeErr(w, http.StatusNotImplemented, "уведомления не запущены")
		return
	}
	c, ok := s.mergeNotify(w, r)
	if !ok {
		return
	}
	c.Enabled = true
	if err := notify.Validate(c, false); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := timeout(r, 25*time.Second)
	defer cancel()
	if err := s.cfg.Notify.SendTest(ctx, c); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.notifyView())
}
