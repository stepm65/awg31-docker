package web

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
	if !s.restoring.TryLock() {
		writeErr(w, http.StatusConflict, store.ErrBusy.Error())
		return
	}
	defer s.restoring.Unlock()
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
// подписке, не откатывается: на сервере уже действует новый. Профили и настройки меняются разом: при сбое
// остаются прежние.
func (s *Server) rollback(ctx context.Context, b store.CopyBody) error {
	cur := s.cfg.Store.Snapshot()
	names, err := s.cfg.Store.ListProfiles()
	if err != nil {
		return err
	}
	same, now, next := map[string]bool{}, map[string]string{}, maps.Clone(b.Profiles)
	if next == nil {
		next = map[string]string{}
	}
	var down []string
	for _, n := range names {
		text, err := s.cfg.Store.ReadProfile(n)
		if err != nil {
			return err
		}
		now[n] = text
		old, had := b.Profiles[n]
		x, y := cur.Subs[n], b.State.Subs[n]
		if had && (old == text || (x.URL != "" && x.URL == y.URL)) {
			same[n], next[n] = true, text
			if x.URL == y.URL { // сведения о последней проверке подписки остаются нынешними
				y.ETag, y.LastSync, y.LastError, y.LastNotice, y.Usage, y.WarnTraffic, y.WarnExpire = x.ETag, x.LastSync, x.LastError, x.LastNotice, x.Usage, x.WarnTraffic, x.WarnExpire
				if x.URL != "" {
					b.State.Subs[n] = y
				}
			}
			continue
		}
		down = append(down, n)
	}
	staged, err := s.cfg.Store.Stage(next)
	if err != nil {
		return err
	}
	staged.BasedOn(now)
	back := func(err error) error { // на диске ничего не изменилось: поднимаем то, что опустили
		staged.Discard()
		if s.cfg.Autostart != nil {
			s.cfg.Autostart(ctx)
		}
		return fmt.Errorf("%w; прежние профили и настройки не изменены", err)
	}
	for _, n := range down {
		if err := s.cfg.Tunnels.Down(ctx, n); err != nil && !errors.Is(err, tunnel.ErrNotUp) {
			return back(fmt.Errorf("туннель %s не остановился: %w", n, err))
		}
	}
	if err := staged.Commit(func(st *store.State) error {
		next := b.State
		next.User, next.PassHash, next.LoginSeen, next.Update, next.Pause, next.Access, next.IdleMin = st.User, st.PassHash, st.LoginSeen, st.Update, st.Pause, st.Access, st.IdleMin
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
		return back(err)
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
