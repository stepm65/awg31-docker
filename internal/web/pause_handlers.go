package web

import (
	"net/http"
	"time"

	"awg31/internal/store"
)

// handlePause ставит VPN на паузу (PUT) и снимает её (DELETE). Туннели при этом не опускаются.
func (s *Server) handlePause(w http.ResponseWriter, r *http.Request, _ string) {
	var p *store.Pause
	if r.Method == http.MethodPut {
		var in struct {
			Minutes int `json:"minutes"` // 0 — пока не включат
		}
		if !decode(w, r, &in, 256) {
			return
		}
		if in.Minutes != 0 && in.Minutes != 15 && in.Minutes != 60 {
			writeErr(w, http.StatusBadRequest, "пауза: 15 минут, 60 минут или без срока")
			return
		}
		if o := s.cfg.Tunnels.Options(); s.cfg.Policy == nil || !o.AutoRoute || o.LanIface == "" {
			writeErr(w, http.StatusConflict, "пауза работает только в режиме шлюза")
			return
		}
		p = &store.Pause{}
		if in.Minutes > 0 {
			p.Until = time.Now().Add(time.Duration(in.Minutes) * time.Minute).UTC().Truncate(time.Second)
		}
	}
	if err := s.cfg.Store.Update(func(st *store.State) error {
		if p == nil && st.Pause == nil {
			skipSlot(st) // на паузу поставило расписание
		}
		st.Pause = p
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.cfg.Policy != nil {
		s.cfg.Policy.Refresh()
	}
	if s.cfg.DNS != nil {
		s.cfg.DNS.FlushCache()
	}
	switch {
	case p == nil:
		s.cfg.Logf("VPN pause is over (by the administrator)")
	case p.Until.IsZero():
		s.cfg.Logf("VPN is paused until it is turned on: client traffic goes directly")
	default:
		s.cfg.Logf("VPN is paused until %s: client traffic goes directly", p.Until.Format(time.RFC3339))
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
