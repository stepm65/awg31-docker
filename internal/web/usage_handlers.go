package web

import (
	"net/http"
	"strings"
	"time"

	"awg31/internal/policy"
	"awg31/internal/store"
)

// usageRule — правило, которое ссылается на удаляемое.
type usageRule struct {
	Line int    `json:"line"`
	Text string `json:"text"`
	Name string `json:"name,omitempty"` // имя блока «#@»
}

// usageView — что зависит от профиля, группы или устройства: показывается перед удалением.
type usageView struct {
	Rules        []usageRule `json:"rules"`
	Groups       []string    `json:"groups"`
	Devices      []string    `json:"devices"` // устройства, весь трафик которых идёт через этот туннель
	Primary      bool        `json:"primary"`
	Up           bool        `json:"up"`
	Subscription bool        `json:"subscription"`
	KillSwitch   bool        `json:"kill_switch"` // правила на удалённый туннель будут блокировать, а не выпускать
}

// handleUsage — GET /api/usage/{profile|group|device}/{имя}. Ничего не меняет.
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request, _ string) {
	kind, name := r.PathValue("kind"), r.PathValue("name")
	switch kind {
	case "profile", "group":
		if !store.ValidName(name) {
			writeErr(w, http.StatusBadRequest, "недопустимое имя")
			return
		}
	case "device":
		if !store.ValidDeviceID(name) {
			writeErr(w, http.StatusBadRequest, "недопустимое имя")
			return
		}
	default:
		writeErr(w, http.StatusNotFound, "не найдено")
		return
	}
	writeJSON(w, http.StatusOK, s.usage(kind, name))
}

func (s *Server) usage(kind, name string) usageView {
	st := s.cfg.Store.Snapshot()
	v := usageView{Rules: []usageRule{}, Groups: []string{}, Devices: []string{}, KillSwitch: s.cfg.Tunnels.Options().KillSwitch}
	text := st.PolicySettings().Rules
	rules, _ := policy.Parse(text)
	labels := policy.Labels(text)
	for _, ru := range rules {
		hit := false
		if kind == "device" {
			for _, src := range ru.Src {
				hit = hit || strings.EqualFold(src, "@"+name)
			}
		} else {
			hit = ru.Target == name
		}
		if hit {
			v.Rules = append(v.Rules, usageRule{Line: ru.Line, Text: ru.String(), Name: labels[ru.Line].Name})
		}
	}
	if kind == "device" {
		return v
	}
	v.Devices = append(v.Devices, policy.DeviceTunnels(st.Devices)[name]...)
	v.Primary = s.cfg.Tunnels.Primary() == name || st.Primary == name
	if kind == "profile" {
		for _, g := range st.Groups {
			for _, m := range g.Members {
				if m.Name == name {
					v.Groups = append(v.Groups, g.Name)
					break
				}
			}
		}
		_, v.Subscription = st.Subs[name]
		v.Up = s.cfg.Tunnels.Table(name) != 0
	}
	return v
}

func (s *Server) handlePutUpdate(w http.ResponseWriter, r *http.Request, _ string) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !decode(w, r, &body, 256) {
		return
	}
	if s.cfg.Update == nil {
		writeErr(w, http.StatusNotImplemented, "проверка версий не запущена")
		return
	}
	if err := s.cfg.Update.SetEnabled(body.Enabled); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.cfg.Logf("version check: enabled=%v", body.Enabled)
	writeJSON(w, http.StatusOK, s.cfg.Update.View())
}

func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Update == nil {
		writeErr(w, http.StatusNotImplemented, "проверка версий не запущена")
		return
	}
	ctx, cancel := timeout(r, 25*time.Second)
	defer cancel()
	if err := s.cfg.Update.Check(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Update.View())
}
