package web

import (
	"net/http"
	"slices"
	"time"

	"awg31/internal/store"
	"awg31/internal/usage"
)

// scenarioView — «Что идёт через VPN»: что действует, что выбрано и что меняет расписание.
type scenarioView struct {
	Now   string    `json:"now"`  // действует сейчас: сценарий или pause
	Base  string    `json:"base"` // выбрано человеком
	Until time.Time `json:"until,omitzero"`
	// SkipUntil — до какого времени расписание отложено выбором человека.
	SkipUntil time.Time    `json:"skip_until,omitzero"`
	Schedule  []store.Slot `json:"schedule"`
	Clock     time.Time    `json:"clock"`
	Zone      int          `json:"zone"` // смещение часов роутера от UTC, секунд
}

func (s *Server) scenarioView() scenarioView {
	st, now := s.cfg.Store.Snapshot(), time.Now()
	_, zone := now.Zone()
	v := scenarioView{Base: st.PolicySettings().ScenarioNow(), Schedule: append([]store.Slot{}, st.Schedule...), Clock: now, Zone: zone}
	v.Now = v.Base
	if x, end, ok := st.SlotAt(now); ok {
		v.Now, v.Until = x.What, end
	} else if now.Before(st.ScheduleOff) {
		v.SkipUntil = st.ScheduleOff
	}
	return v
}

// handleScenario выбирает сценарий. Если сейчас действует строка расписания, до её конца остаётся
// выбор человека.
func (s *Server) handleScenario(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &in, 256) {
		return
	}
	if in.ID == "" || !slices.Contains(store.Scenarios, in.ID) {
		writeErr(w, http.StatusBadRequest, "неизвестный сценарий")
		return
	}
	s.savePolicy(w, s.cfg.Store.Snapshot().PolicySettings().WithScenario(in.ID), skipSlot)
}

// skipSlot откладывает расписание до конца строки, которая действует сейчас.
func skipSlot(st *store.State) {
	if _, end, ok := st.SlotAt(time.Now()); ok {
		st.ScheduleOff = end
	}
}

func (s *Server) handlePutSchedule(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		Schedule []store.Slot `json:"schedule"`
	}
	if !decode(w, r, &in, 8<<10) {
		return
	}
	if err := store.ValidateSchedule(in.Schedule); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if o := s.cfg.Tunnels.Options(); len(in.Schedule) > 0 && (s.cfg.Policy == nil || !o.AutoRoute || o.LanIface == "") {
		writeErr(w, http.StatusConflict, "расписание работает только в режиме шлюза")
		return
	}
	s.remember("schedule", "")
	if err := s.cfg.Store.Update(func(st *store.State) error {
		st.Schedule, st.ScheduleOff = in.Schedule, time.Time{}
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.applyTimed()
	if st := s.cfg.Store.Snapshot(); st.GeoRules("") != "" {
		s.fetchMissingGeo(st.PolicySettings()) // базы для сценариев расписания — заранее
	}
	s.cfg.Logf("schedule: %d rows saved", len(in.Schedule))
	writeJSON(w, http.StatusOK, s.scenarioView())
}

// applyTimed сразу применяет то, что зависит от времени.
func (s *Server) applyTimed() {
	if s.cfg.Policy != nil {
		s.cfg.Policy.Tick()
	}
	if s.cfg.DNS != nil {
		s.cfg.DNS.FlushCache()
	}
}

// handleHints — подсказки по сохранённым правилам.
func (s *Server) handleHints(w http.ResponseWriter, _ *http.Request, _ string) {
	st := s.cfg.Store.Snapshot()
	names, _ := s.cfg.Store.ListProfiles()
	writeJSON(w, http.StatusOK, map[string]any{"hints": s.cfg.Policy.Hints(st.PolicySettings().Rules, func(n string) bool {
		return slices.Contains(names, n) || st.HasGroup(n)
	})})
}

// handleRuleUsage — расход по правилам: первая строка правила -> байты за сегодня, 7 и 30 дней.
func (s *Server) handleRuleUsage(w http.ResponseWriter, _ *http.Request, _ string) {
	rules, ok := map[int]usage.RuleUse{}, false
	if s.cfg.Usage != nil {
		rules, ok = s.cfg.Usage.RuleReport(s.cfg.Store.Snapshot().PolicySettings().Rules)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "ok": ok})
}

// handleTraffic — расход по дням: ?range=today|7|30|month.
func (s *Server) handleTraffic(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Usage == nil {
		writeJSON(w, http.StatusOK, usage.Report{Days: []usage.Bar{}, Tunnels: []usage.Row{}, Devices: []usage.Row{}})
		return
	}
	now := time.Now()
	from := now
	switch r.URL.Query().Get("range") {
	case "7":
		from = now.AddDate(0, 0, -6)
	case "30":
		from = now.AddDate(0, 0, -29)
	case "month":
		from = now.AddDate(0, 0, 1-now.Day())
	}
	writeJSON(w, http.StatusOK, s.cfg.Usage.Report(from))
}
