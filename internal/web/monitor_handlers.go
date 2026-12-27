package web

import (
	"net/http"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"awg31/internal/monitor"
	"awg31/internal/version"
)

// handleMonitor — история трафика за окно (?window=секунды, по умолчанию 15 минут)
// и состояние системы. Лёгкий запрос: его опрашивают «Обзор» и боковое меню.
func (s *Server) handleMonitor(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Monitor == nil {
		writeJSON(w, http.StatusOK, map[string]any{"traffic": []monitor.Point{}, "load": []monitor.Load{}, "system": monitor.System{}, "host": s.hostInfo(), "step": int(monitor.Step.Seconds())})
		return
	}
	win := 15 * time.Minute
	if v, err := strconv.Atoi(r.URL.Query().Get("window")); err == nil && v >= 60 && v <= 3600 {
		win = time.Duration(v) * time.Second
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"traffic": s.cfg.Monitor.Traffic(win),
		"load":    s.cfg.Monitor.LoadHist(win),
		"system":  s.cfg.Monitor.System(),
		"memory":  s.cfg.Monitor.Peak(),
		"host":    s.hostInfo(),
		"counts":  s.overviewCounts(),
		"step":    int(monitor.Step.Seconds()),
	})
}

// handleMonitorFlows — соединения клиентов по устройствам, правилам и выходам.
func (s *Server) handleMonitorFlows(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Monitor == nil {
		writeJSON(w, http.StatusOK, monitor.Snapshot{Source: "none", Devices: []monitor.Node{}, Rules: []monitor.Node{}, Outs: []monitor.Node{}, Paths: []monitor.Path{}, Conns: []monitor.Conn{}, ByLine: map[string]int{}, ByProto: map[string]int{}})
		return
	}
	ctx, cancel := timeout(r, 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.cfg.Monitor.Flows(ctx))
}

// hostInfo — строка «Система» на «Обзоре»: версия awg31, архитектура, место на диске
// с данными и, если настроено подключение к RouterOS, модель роутера, версия RouterOS
// и сведения о контейнере от самого роутера.
func (s *Server) hostInfo() map[string]any {
	out := map[string]any{"version": version.Version, "goarch": runtime.GOARCH}
	if s.cfg.Store != nil {
		var fs syscall.Statfs_t
		if err := syscall.Statfs(s.cfg.Store.Dir(), &fs); err == nil {
			bs := uint64(fs.Bsize)
			out["disk_total"] = uint64(fs.Blocks) * bs
			out["disk_free"] = uint64(fs.Bavail) * bs
		}
	}
	if s.cfg.Router != nil {
		if h, ok := s.cfg.Router.Host(); ok {
			out["router"] = h
		}
	}
	return out
}

// overviewCounts — счётчики для плиток «Обзора»: правила и маршруты политики,
// адреса, выученные по доменам, и записи, переданные в RouterOS.
func (s *Server) overviewCounts() map[string]any {
	out := map[string]any{}
	if s.cfg.Policy != nil {
		st := s.cfg.Policy.Stats()
		out["policy"] = map[string]any{"enabled": st.Enabled, "rules": st.Rules, "routes": st.Routes, "learned": st.Learned}
	}
	if s.cfg.Router != nil {
		rs := s.cfg.Router.Status()
		out["ros"] = map[string]any{"mode": rs.Mode, "static": rs.Static, "dynamic": rs.Dynamic, "domains": rs.Domains, "error": rs.LastError != ""}
	}
	return out
}
