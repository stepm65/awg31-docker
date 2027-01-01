package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"awg31/internal/ros"
	"awg31/internal/store"
)

// routerSettingsView — настройки без пароля.
type routerSettingsView struct {
	store.Router
	Pass    string `json:"pass"`
	PassSet bool   `json:"pass_set"`
}

func (s *Server) routerView(req *http.Request) map[string]any {
	st := s.cfg.Store.Snapshot()
	r := st.RouterSettings()
	v := map[string]any{"settings": routerSettingsView{Router: r, PassSet: r.Pass != ""}, "undo": !st.NoUndo, "install": s.cfg.Install}
	down := store.VPNDown{Except: []string{}}
	if st.VPNDown != nil {
		down.Direct, down.Except = st.VPNDown.Direct, append(down.Except, st.VPNDown.Except...)
	}
	v["down"] = map[string]any{"direct": down.Direct, "except": down.Except}
	if s.cfg.Router != nil {
		v["status"] = s.cfg.Router.Status()
		if ip := s.cfg.Router.RouterIP(req.Context()); ip.IsValid() {
			v["router_ip"] = ip.String()
		}
	}
	o := s.cfg.Tunnels.Options()
	v["gateway"] = o.AutoRoute && o.LanIface != ""
	// Адрес контейнера, каким его видит роутер, для строки /tool/fetch (см. routersetup.go).
	if scheme, addr := setupEndpoint(req); addr != "" {
		v["setup"] = map[string]string{"scheme": scheme, "addr": addr}
	}
	return v
}

// sameOrigin — тот же сервер: схема, имя и порт. Сохранённый пароль или токен вводили для
// прежнего сервера, и на новый адрес он сам собой уходить не должен.
func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return ua.Scheme == ub.Scheme && strings.EqualFold(ua.Hostname(), ub.Hostname()) && port(ua) == port(ub)
}

// mergeRouter принимает настройки из запроса: пустой пароль — оставить прежний.
func (s *Server) mergeRouter(w http.ResponseWriter, r *http.Request) (store.Router, bool) {
	var in store.Router
	if !decode(w, r, &in, 16<<10) {
		return in, false
	}
	in.Mode, in.URL = strings.TrimSpace(in.Mode), strings.TrimSpace(in.URL)
	if in.Pass == "" {
		cur := s.cfg.Store.Snapshot().RouterSettings()
		_, urlErr := ros.ValidateURL(in.URL)
		if cur.Pass != "" && cur.URL != "" && urlErr == nil && !sameOrigin(in.URL, cur.URL) {
			writeErr(w, http.StatusBadRequest, "адрес роутера изменился: введите пароль заново")
			return in, false
		}
		in.Pass = cur.Pass
	}
	if errs := ros.Validate(in); len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": errs[0], "errors": errs})
		return in, false
	}
	return in, true
}

func (s *Server) handleGetRouter(w http.ResponseWriter, r *http.Request, _ string) {
	writeJSON(w, http.StatusOK, s.routerView(r))
}

func (s *Server) handlePutRouter(w http.ResponseWriter, r *http.Request, _ string) {
	in, ok := s.mergeRouter(w, r)
	if !ok {
		return
	}
	if in.Mode != store.RouterOff {
		if o := s.cfg.Tunnels.Options(); !o.AutoRoute || o.LanIface == "" {
			writeErr(w, http.StatusConflict, "интеграция с RouterOS работает только в режиме шлюза")
			return
		}
	}
	s.remember("router", "")
	if err := s.cfg.Store.Update(func(st *store.State) error { st.Router = &in; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.cfg.Router != nil {
		s.cfg.Router.Wake()
	}
	s.cfg.Logf("RouterOS: mode %s, address %s", in.Mode, in.URL)
	writeJSON(w, http.StatusOK, s.routerView(r))
}

// handlePutUndo — переключатель автоотмены: выключать ли правила роутера, если после установки через
// меню install.rsc никто не ответил.
func (s *Server) handlePutUndo(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		On *bool `json:"on"`
	}
	if !decode(w, r, &in, 1024) {
		return
	}
	if in.On == nil {
		writeErr(w, http.StatusBadRequest, "нужно поле on")
		return
	}
	s.remember("router", "")
	if err := s.cfg.Store.Update(func(st *store.State) error { st.NoUndo = !*in.On; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cfg.Logf("automatic undo after the installation: %v", *in.On)
	writeJSON(w, http.StatusOK, s.routerView(r))
}

// handleRouterUndo отвечает меню install.rsc: "on" или "off". Входа у роутера нет, секрета тут тоже.
func (s *Server) handleRouterUndo(w http.ResponseWriter, r *http.Request) {
	if !s.privateClient(r) {
		http.Error(w, "forbidden: private networks only", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	ans := "on"
	if s.cfg.Store.Snapshot().NoUndo {
		ans = "off"
	}
	_, _ = io.WriteString(w, ans)
}

// handleRouterPin узнаёт отпечаток сертификата роутера для мастера настройки.
func (s *Server) handleRouterPin(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		URL string `json:"url"`
	}
	if !decode(w, r, &in, 4096) {
		return
	}
	ctx, cancel := timeout(r, 10*time.Second)
	defer cancel()
	pin, err := ros.LearnPin(ctx, strings.TrimSpace(in.URL))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"pin": pin})
}

func (s *Server) handleTestRouter(w http.ResponseWriter, r *http.Request, _ string) {
	in, ok := s.mergeRouter(w, r)
	if !ok || s.cfg.Router == nil {
		return
	}
	ctx, cancel := timeout(r, 30*time.Second)
	defer cancel()
	who, err := s.cfg.Router.Test(ctx, in)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"router": who})
}

func (s *Server) handleSyncRouter(w http.ResponseWriter, r *http.Request, _ string) {
	if s.cfg.Router == nil {
		writeErr(w, http.StatusNotImplemented, "интеграция не запущена")
		return
	}
	ctx, cancel := timeout(r, 85*time.Second)
	defer cancel()
	if err := s.cfg.Router.SyncNow(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.routerView(r))
}
