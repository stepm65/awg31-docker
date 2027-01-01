package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"awg31/internal/policy"
	"awg31/internal/store"
	"awg31/internal/tunnel"
)

// remember сохраняет настройки перед изменением. Неудача (кончилось место) обычному изменению не мешает,
// а восстановление из копии без неё не начинается.
func (s *Server) remember(kind, name string) error {
	_, rules := policy.Blocks(s.cfg.Store.Snapshot().PolicySettings().Rules)
	err := s.cfg.Store.Remember(kind, name, rules)
	if err != nil {
		s.cfg.Logf("settings copy not saved: %v", err)
	}
	return err
}

// policyChange — что меняют: сами правила или списки и DNS (хранятся они вместе).
func policyChange(was, now store.Policy) string {
	if was.Rules != now.Rules || was.Enabled != now.Enabled || was.DefaultAction != now.DefaultAction {
		return "rules"
	}
	return "lists"
}

func (s *Server) handleCopies(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, http.StatusOK, map[string]any{"copies": s.cfg.Store.Copies()})
}

// handleRestoreCopy возвращает настройки из копии. Нынешние перед этим сохраняются в новую.
func (s *Server) handleRestoreCopy(w http.ResponseWriter, r *http.Request, _ string) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	b, err := s.cfg.Store.OpenCopy(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if err := checkBackup(backupFile{State: b.State, Profiles: b.Profiles}, s.cfg.AllowHTTPSubs); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err := s.remember("rollback", ""); err != nil {
		writeErr(w, http.StatusInternalServerError, "восстановление: копия нынешних настроек не сохранилась, ничего не изменено: "+err.Error())
		return
	}
	// Как и восстановление из файла, начатое доводится до конца, даже если страницу закрыли.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 4*time.Minute)
	defer cancel()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	if err := s.rollback(ctx, b); err != nil {
		writeErr(w, http.StatusInternalServerError, "восстановление: "+err.Error())
		return
	}
	s.cfg.Logf("settings copy %d restored", id)
	writeJSON(w, http.StatusOK, map[string]any{"copies": s.cfg.Store.Copies()})
}

// rollback возвращает настройки из копии. В отличие от восстановления из файла туннели, которых
// изменения не коснулись, не опускаются: соединения через них не рвутся. Конфиг, который приходит по
// подписке, не откатывается: на сервере уже действует новый.
func (s *Server) rollback(ctx context.Context, b store.CopyBody) error {
	cur := s.cfg.Store.Snapshot()
	names, err := s.cfg.Store.ListProfiles()
	if err != nil {
		return err
	}
	same := map[string]bool{}
	for _, n := range names {
		text, err := s.cfg.Store.ReadProfile(n)
		if err != nil {
			return err
		}
		old, had := b.Profiles[n]
		x, y := cur.Subs[n], b.State.Subs[n]
		if had && (old == text || (x.URL != "" && x.URL == y.URL)) {
			same[n] = true
			if x.URL == y.URL { // сведения о последней проверке подписки остаются нынешними
				y.ETag, y.LastSync, y.LastError, y.LastNotice, y.Usage, y.WarnTraffic, y.WarnExpire = x.ETag, x.LastSync, x.LastError, x.LastNotice, x.Usage, x.WarnTraffic, x.WarnExpire
				if x.URL != "" {
					b.State.Subs[n] = y
				}
			}
			continue
		}
		if err := s.cfg.Tunnels.Down(ctx, n); err != nil && !errors.Is(err, tunnel.ErrNotUp) {
			return err
		}
		if !had {
			if err := s.cfg.Store.DeleteProfile(n); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
	}
	// группы с именами профилей мешают записи: сначала настройки без групп
	if err := s.cfg.Store.Update(func(st *store.State) error { st.Groups = nil; return nil }); err != nil {
		return err
	}
	for n, text := range b.Profiles {
		if !same[n] {
			if err := s.cfg.Store.WriteProfile(n, text); err != nil {
				return err
			}
		}
	}
	if err := s.cfg.Store.Update(func(st *store.State) error {
		next := b.State
		next.User, next.PassHash, next.LoginSeen, next.Update, next.Pause, next.Access = st.User, st.PassHash, st.LoginSeen, st.Update, st.Pause, st.Access
		next.AdoptInstall(*st)
		next.Settle(time.Now())
		if next.Subs == nil {
			next.Subs = map[string]store.Sub{}
		}
		up := map[string]bool{}
		for n := range b.Profiles {
			if (same[n] && cur.Up[n]) || (!same[n] && b.State.Up[n]) {
				up[n] = true
			}
		}
		next.Up, next.Primary = up, cur.Primary
		if _, ok := b.Profiles[next.Primary]; !ok && !next.HasGroup(next.Primary) {
			next.Primary = ""
		}
		*st = next
		return nil
	}); err != nil {
		return err
	}
	if s.cfg.Autostart != nil {
		s.cfg.Autostart(ctx)
	}
	s.applyAll(ctx)
	for n := range same {
		if s.cfg.Tunnels.Table(n) != 0 && (cur.Inbound[n] != b.State.Inbound[n] || cur.InboundNet[n] != b.State.InboundNet[n] || cur.InboundConsole(n) != b.State.InboundConsole(n)) {
			if err := s.cfg.Tunnels.ApplyInbound(ctx, n); err != nil {
				s.cfg.Logf("tunnel %s: inbound rules: %v", n, err)
			}
		}
	}
	return nil
}

// applyAll сообщает службам, что настройки сменились целиком.
func (s *Server) applyAll(ctx context.Context) {
	if s.cfg.Groups != nil {
		s.cfg.Groups.Update(ctx)
	}
	if s.cfg.Failover != nil {
		s.cfg.Failover.Wake()
	}
	if s.cfg.BGP != nil {
		s.cfg.BGP.Wake()
	}
	if s.cfg.Policy != nil {
		_ = s.cfg.Policy.Reload()
	}
	if p := s.cfg.Store.Snapshot().PolicySettings(); p.Enabled {
		s.fetchMissingGeo(p)
	}
	if s.cfg.Router != nil {
		s.cfg.Router.Wake()
	}
}
