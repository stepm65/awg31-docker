package web

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"awg31/internal/english"
	"awg31/internal/policy"
	"awg31/internal/store"
)

func (s *Server) devicesView() map[string]any {
	st := s.cfg.Store.Snapshot()
	st.Settle(time.Now())
	devs := st.Devices
	if devs == nil {
		devs = []store.Device{}
	}
	return map[string]any{"devices": devs, "kinds": store.DeviceKinds, "down_except": s.downExcept()}
}

// downExcept — устройства-исключения на время без VPN: при удалении об этом предупреждаем.
func (s *Server) downExcept() []string {
	out := []string{}
	if d := s.cfg.Store.Snapshot().VPNDown; d != nil {
		out = append(out, d.Except...)
	}
	return out
}

func (s *Server) handleGetDevices(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, http.StatusOK, s.devicesView())
}

// handlePutDevices сохраняет справочник целиком. Устройство, на которое ссылаются
// правила (src=@id), удалить нельзя: правило молча стало бы общим.
func (s *Server) handlePutDevices(w http.ResponseWriter, r *http.Request, _ string) {
	var body struct {
		Devices []struct {
			store.Device
			Term string `json:"term"` // срок режима: минуты или morning; пусто — как было
		} `json:"devices"`
	}
	if !decode(w, r, &body, 128<<10) {
		return
	}
	snap, now := s.cfg.Store.Snapshot(), time.Now()
	snap.Settle(now)
	in := make([]store.Device, len(body.Devices))
	for i, d := range body.Devices {
		old, _ := snap.DeviceByID(d.ID)
		in[i] = d.Device
		in[i].Until, in[i].Back = time.Time{}, ""
		if d.Term == "" && old.Mode == d.Mode {
			in[i].Until, in[i].Back = old.Until, old.Back
		}
		if d.Term != "" {
			until, ok := termEnd(d.Term, now)
			if !ok {
				writeErr(w, http.StatusBadRequest, "неизвестный срок режима")
				return
			}
			in[i].Until, in[i].Back = until, old.Mode
			if !old.Until.IsZero() { // прежний режим и сам был временным
				in[i].Back = old.Back
			}
		}
	}
	devs, err := store.NormalizeDevices(snap.NumberDevices(in))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	names, _ := s.cfg.Store.ListProfiles()
	for _, d := range devs {
		old, _ := snap.DeviceByID(d.ID) // туннель, удалённый раньше, сохранению других устройств не мешает
		if t := d.ModeTunnel(); t != "" && old.Mode != d.Mode && ((!slices.Contains(names, t) && !snap.HasGroup(t)) || s.isServerProfile(t)) {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("устройство «%s»: туннеля «%s» нет", d.Name, t))
			return
		}
	}
	keep := map[string]bool{}
	for _, d := range devs {
		keep[d.ID] = true
	}
	used := func(st store.State) error { // правило молча стало бы общим
		for _, id := range deviceRefs(st.PolicySettings().Rules) {
			if !keep[id] {
				return fmt.Errorf("устройство @%s используется в правилах маршрутизации: сначала уберите его из правил", id)
			}
		}
		return nil
	}
	if err := used(s.cfg.Store.Snapshot()); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.remember("devices", "")
	if err := s.cfg.Store.Update(func(st *store.State) error {
		if err := used(*st); err != nil { // правила могли измениться, пока мы готовились
			return err
		}
		st.SetDevices(devs)
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.cfg.Policy != nil {
		_ = s.cfg.Policy.Reload() // адреса устройств входят в правила
	}
	s.cfg.Logf("devices: %d saved", len(devs))
	writeJSON(w, http.StatusOK, s.devicesView())
}

// termEnd — когда кончится срок: 60, 120 или 360 минут либо ближайшие 07:00 по часам роутера.
func termEnd(term string, now time.Time) (time.Time, bool) {
	switch term {
	case "60", "120", "360":
		n, _ := strconv.Atoi(term)
		return now.Add(time.Duration(n) * time.Minute).UTC().Truncate(time.Second), true
	case "morning":
		y, m, d := now.Date()
		at := time.Date(y, m, d, 7, 0, 0, 0, now.Location())
		if !at.After(now) {
			at = time.Date(y, m, d+1, 7, 0, 0, 0, now.Location())
		}
		return at.UTC(), true
	}
	return time.Time{}, false
}

// handleDeviceLeases отдаёт аренды DHCP роутера, чтобы добавить устройства из них.
func (s *Server) handleDeviceLeases(w http.ResponseWriter, r *http.Request, _ string) {
	rs := s.cfg.Store.Snapshot().RouterSettings()
	if s.cfg.Router == nil || rs.Pass == "" {
		writeErr(w, http.StatusConflict, "нужна интеграция с RouterOS: на странице «RouterOS» задайте адрес, пользователя и пароль")
		return
	}
	ctx, cancel := timeout(r, 20*time.Second)
	defer cancel()
	leases, err := s.cfg.Router.Leases(ctx, rs)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "RouterOS: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"leases": leases})
}

// deviceRefs — устройства, на которые ссылаются сохранённые правила.
func deviceRefs(text string) []string {
	rules, _ := policy.Parse(text)
	return policy.DeviceRefs(rules)
}

// handleDeviceFate — что с устройством сейчас и что будет, когда VPN пропадёт. Списки и правила читаются
// с роутера заново; ничего не меняется.
func (s *Server) handleDeviceFate(w http.ResponseWriter, r *http.Request, _ string) {
	now := time.Now()
	st := s.cfg.Store.Snapshot()
	st.Settle(now)
	d, ok := st.DeviceByID(r.PathValue("id"))
	p, valid := d.Prefix()
	if !ok || !valid {
		writeErr(w, http.StatusNotFound, "такого устройства нет в справочнике")
		return
	}
	pol := st.PolicyAt(now)
	slot, _, planned := st.SlotAt(now)
	path := "pick"
	switch {
	case st.Pause != nil || (planned && slot.What == store.SlotPause):
		path = "pause"
	case d.Mode != "":
		path, _, _ = strings.Cut(d.Mode, "@")
	case !pol.Enabled:
		path = "off"
	case pol.WholeLAN():
		path = "all"
	}
	out := map[string]any{"now": path, "tunnel": d.ModeTunnel(), "whole": pol.WholeLAN() || strings.HasPrefix(d.Mode, store.DeviceVPN), "until": d.Until}
	if s.cfg.Router != nil {
		ctx, cancel := timeout(r, 20*time.Second)
		defer cancel()
		f := s.cfg.Router.Fate(ctx, p)
		if isEnglish(w) {
			f.Error = english.Text(f.Error)
		}
		out["router"] = f
	}
	writeJSON(w, http.StatusOK, out)
}
