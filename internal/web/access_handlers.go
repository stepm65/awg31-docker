package web

import (
	"net/http"
	"net/netip"
	"time"

	"awg31/internal/ros"
	"awg31/internal/store"
)

// openPaths доступны с любого адреса: проба здоровья и то, что скачивает сам роутер при установке.
var openPaths = map[string]bool{"/healthz": true, "/router-setup.rsc": true, "/router-undo": true}

// allowed пускает к консоли только с выбранных адресов. Остальным не показывается даже форма входа.
func (s *Server) allowed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a := s.cfg.Store.Snapshot().Access; a != nil && a.On && !s.cfg.OpenAccess && !openPaths[r.URL.Path] {
			if ip, err := netip.ParseAddr(s.clientIP(r)); err != nil || !a.Has(ip) {
				http.Error(w, "forbidden: this address is not in the list of allowed addresses", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) accessView(r *http.Request) map[string]any {
	a := s.cfg.Store.Snapshot().Access
	if a == nil {
		a = &store.Access{}
	}
	me := s.clientIP(r)
	v := map[string]any{"on": a.On, "addrs": append([]string{}, a.Addrs...), "me": me, "open": s.cfg.OpenAccess, "name": s.cfg.Install.Name}
	// Роутер подменяет адреса: с любого устройства контейнер видит один и тот же, и список не различит их.
	if s.cfg.Router != nil {
		if ip := s.cfg.Router.RouterIP(r.Context()); ip.IsValid() && ip.String() == me {
			v["masked"] = true
		}
	}
	return v
}

func (s *Server) handleGetAccess(w http.ResponseWriter, r *http.Request, _ string) {
	writeJSON(w, http.StatusOK, s.accessView(r))
}

func (s *Server) handlePutAccess(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		On    bool     `json:"on"`
		Addrs []string `json:"addrs"`
	}
	if !decode(w, r, &in, 16<<10) {
		return
	}
	me, _ := netip.ParseAddr(s.clientIP(r))
	a, err := store.NewAccess(in.On, in.Addrs, me)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cfg.Store.Update(func(st *store.State) error { st.Access = a; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cfg.Logf("WebUI access: only from the list: %v, addresses: %v, changed from %s", a.On, a.Addrs, me)
	writeJSON(w, http.StatusOK, s.accessView(r))
}

// handlePutDown — что делать с трафиком из правил, пока VPN не работает.
func (s *Server) handlePutDown(w http.ResponseWriter, r *http.Request, _ string) {
	var in store.VPNDown
	if !decode(w, r, &in, 16<<10) {
		return
	}
	known := map[string]bool{}
	for _, d := range s.cfg.Store.Snapshot().Devices {
		known[d.ID] = true
	}
	d := store.VPNDown{Direct: in.Direct}
	for _, id := range in.Except {
		if !known[id] {
			writeErr(w, http.StatusBadRequest, "такого устройства нет в справочнике")
			return
		}
		known[id] = false // повтор
		d.Except = append(d.Except, id)
	}
	s.remember("router", "")
	if err := s.cfg.Store.Update(func(st *store.State) error { st.VPNDown = &d; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.cfg.Router != nil {
		s.cfg.Router.Wake()
	}
	s.cfg.Logf("without the VPN: direct=%v, exceptions: %d", d.Direct, len(d.Except))
	writeJSON(w, http.StatusOK, s.routerView(r))
}

// handleCheckRouter сверяет правила роутера с тем, что ставит установка. Ничего не меняет.
func (s *Server) handleCheckRouter(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Router == nil {
		writeErr(w, http.StatusNotImplemented, "интеграция не запущена")
		return
	}
	ctx, cancel := timeout(r, 60*time.Second)
	defer cancel()
	list, err := s.cfg.Router.Check(ctx)
	s.writeChecks(w, list, 0, err)
}

// handleFixRouter исправляет строки, которые человек видел: код строки и обещанное изменение.
func (s *Server) handleFixRouter(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		Items map[string]string `json:"items"`
	}
	if !decode(w, r, &in, 64<<10) {
		return
	}
	if s.cfg.Router == nil {
		writeErr(w, http.StatusNotImplemented, "интеграция не запущена")
		return
	}
	ctx, cancel := timeout(r, 85*time.Second)
	defer cancel()
	list, done, err := s.cfg.Router.Fix(ctx, in.Items)
	s.writeChecks(w, list, done, err)
}

func (s *Server) writeChecks(w http.ResponseWriter, list []ros.Check, done int, err error) {
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"at": time.Now(), "checks": list, "fixed": done})
}
