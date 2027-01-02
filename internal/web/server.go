// Package web — HTTP API и встроенный интерфейс управления.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"awg31/internal/auth"
	"awg31/internal/bgpfeed"
	"awg31/internal/dns"
	"awg31/internal/english"
	"awg31/internal/failover"
	"awg31/internal/geo"
	"awg31/internal/group"
	"awg31/internal/journal"
	"awg31/internal/monitor"
	"awg31/internal/notify"
	"awg31/internal/policy"
	"awg31/internal/ros"
	"awg31/internal/store"
	"awg31/internal/subsync"
	"awg31/internal/tunnel"
	"awg31/internal/update"
	"awg31/internal/usage"
)

//go:embed static
var staticFS embed.FS

// Config — зависимости и настройки сервера.
type Config struct {
	Install  store.Install // имена из меню установки на роутере
	Store    *store.Store
	Tunnels  *tunnel.Manager
	Subs     *subsync.Service
	Failover *failover.Monitor
	Groups   *group.Manager
	Policy   *policy.Engine
	Router   *ros.Manager
	Geo      *geo.Store
	Monitor  *monitor.Monitor
	Journal  *journal.Journal // последние сообщения awgd (страница «Журнал»)
	Notify   *notify.Notifier // уведомления о событиях (может быть nil)
	Update   *update.Checker  // проверка новых версий (может быть nil)
	// Autostart поднимает туннели, отмеченные в настройках (после восстановления копии).
	Autostart func(ctx context.Context)
	Sessions  *auth.Sessions
	Limiter   *auth.Limiter

	// SetupToken — одноразовый токен первичной настройки. Пустой, если пароль уже задан.
	SetupToken string
	// TLS — интерфейс отдаётся по HTTPS (включает Secure-cookie и HSTS).
	TLS bool
	// TrustedProxies — прокси, чьему заголовку X-Forwarded-For можно верить.
	TrustedProxies []netip.Prefix
	// OpenAccess — ограничение по адресам не действует (AWG_UI_ALLOW=any): путь назад для того, кто закрыл
	// консоль самому себе.
	OpenAccess bool
	// AllowHTTPSubs разрешает http:// в URL подписок (по умолчанию запрещено).
	AllowHTTPSubs bool
	// DNSEnabled — DNS-форвардер включён в настройках; работает ли он, знает DNS.BindError.
	DNSEnabled bool
	// DNSCache — состояние кэша ответов форвардера (nil — форвардера нет).
	DNSCache func() (dns.CacheStats, bool)
	// DNS — сам форвардер: состояние серверов и их проверка (nil — форвардера нет).
	DNS *dns.Server
	// BGP — внешние BGP-серверы со списками (nil — не запущены).
	BGP *bgpfeed.Manager
	// Usage — расход трафика по дням (может быть nil).
	Usage *usage.Meter
	Logf  func(format string, args ...any)
}

// Server — HTTP-сервер приложения.
type Server struct {
	restoring sync.Mutex // восстановление из файла или копии: одно за раз
	cfg       Config

	mu         sync.Mutex // защищает setupToken и сериализует первичную настройку
	setupToken string

	// pwSem — сколько паролей проверяется одновременно: PBKDF2 дорог, и без предела любой мог бы
	// занять процессор роутера параллельными запросами без входа.
	pwSem   chan struct{}
	pwMu    sync.Mutex
	pwQueue map[string]int // проверки по адресам: идущая и ожидающие

	speed speedState

	bruteMu  sync.Mutex
	bruteAt  time.Time            // когда последний раз сообщали о подборе пароля
	bruteKey map[string]time.Time // и об этом адресе
}

// New создаёт сервер.
func New(cfg Config) *Server {
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	return &Server{cfg: cfg, setupToken: cfg.SetupToken, pwSem: make(chan struct{}, 1), pwQueue: map[string]int{}, bruteKey: map[string]time.Time{}}
}

func (s *Server) cookieName() string {
	if s.cfg.TLS {
		return "__Host-awg_session" // префикс требует Secure, Path=/ и запрещает Domain
	}
	return "awg_session"
}

// Handler собирает маршруты и middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(staticFS, "static")
	files := assets(sub)

	// index.html отдаём напрямую: http.FileServer редиректит любой путь на
	// /index.html в "./", и переписанный «/» зацикливался бы.
	index, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		panic("web: no index.html in the embedded static files: " + err.Error())
	}
	mux.Handle("GET /{$}", assetHandler("index.html", index))
	mux.Handle("GET /app.js", files)
	mux.Handle("GET /app.css", files)
	mux.Handle("GET /chev.svg", files)
	mux.Handle("GET /services.js", files)
	mux.Handle("GET /topics.js", files)
	mux.Handle("GET /rules.js", files)
	mux.Handle("GET /icon.svg", files)
	// Шаблон с одним сегментом: каталог /fonts/ не листается, отдаются только файлы по имени.
	mux.Handle("GET /fonts/{file}", cacheFor(files, "public, max-age=86400"))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		// Без деталей: ни версии, ни имён интерфейсов.
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	// Скрипт для роутера без входа (RouterOS не логинится в консоль): только из частных сетей, см. routersetup.go.
	mux.HandleFunc("GET /router-setup.rsc", s.handleRouterSetup)
	mux.HandleFunc("GET /router-undo", s.handleRouterUndo)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/setup", s.handleSetup)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("POST /api/auth/password", s.requireAuth(s.handlePassword))

	mux.HandleFunc("PUT /api/pause", s.requireAuth(s.handlePause))
	mux.HandleFunc("DELETE /api/pause", s.requireAuth(s.handlePause))
	mux.HandleFunc("GET /api/speed", s.requireAuth(s.handleGetSpeed))
	mux.HandleFunc("POST /api/speed", s.requireAuth(s.handleSpeed))
	mux.HandleFunc("GET /api/sessions", s.requireAuth(s.handleSessions))
	mux.HandleFunc("DELETE /api/sessions", s.requireAuth(s.handleRevokeSession))
	mux.HandleFunc("DELETE /api/sessions/{id}", s.requireAuth(s.handleRevokeSession))
	mux.HandleFunc("GET /api/copies", s.requireAuth(s.handleCopies))
	mux.HandleFunc("GET /api/copies/{id}/plan", s.requireAuth(s.handleCopyPlan))
	mux.HandleFunc("POST /api/copies/{id}/restore", s.requireAuth(s.handleRestoreCopy))
	mux.HandleFunc("POST /api/transfer/export", s.requireAuth(s.handleTransferExport))
	mux.HandleFunc("POST /api/transfer/check", s.requireAuth(s.handleTransferCheck))
	mux.HandleFunc("POST /api/transfer/apply", s.requireAuth(s.handleTransferApply))
	mux.HandleFunc("GET /api/status", s.requireAuth(s.handleStatus))
	mux.HandleFunc("POST /api/config/check", s.requireAuth(s.handleCheckConfig))
	mux.HandleFunc("PUT /api/sessions/idle", s.requireAuth(s.handlePutIdle))
	mux.HandleFunc("PUT /api/profiles/{name}", s.requireAuth(s.handlePutProfile))
	mux.HandleFunc("DELETE /api/profiles/{name}", s.requireAuth(s.handleDeleteProfile))
	mux.HandleFunc("GET /api/groups", s.requireAuth(s.handleGetGroups))
	mux.HandleFunc("PUT /api/groups", s.requireAuth(s.handlePutGroups))
	mux.HandleFunc("POST /api/groups/{name}/primary", s.requireAuth(s.handleGroupPrimary))
	mux.HandleFunc("POST /api/profiles/{name}/up", s.requireAuth(s.handleUp))
	mux.HandleFunc("POST /api/profiles/{name}/down", s.requireAuth(s.handleDown))
	mux.HandleFunc("PUT /api/subscriptions/{name}", s.requireAuth(s.handlePutSub))
	mux.HandleFunc("DELETE /api/subscriptions/{name}", s.requireAuth(s.handleDeleteSub))
	mux.HandleFunc("POST /api/subscriptions/{name}/sync", s.requireAuth(s.handleSyncSub))
	mux.HandleFunc("PUT /api/profiles/{name}/inbound", s.requireAuth(s.handlePutInbound))
	mux.HandleFunc("POST /api/profiles/{name}/primary", s.requireAuth(s.handlePrimary))
	mux.HandleFunc("GET /api/failover", s.requireAuth(s.handleGetFailover))
	mux.HandleFunc("GET /api/policy", s.requireAuth(s.handleGetPolicy))
	mux.HandleFunc("PUT /api/policy", s.requireAuth(s.handlePutPolicy))
	mux.HandleFunc("POST /api/policy/scenario", s.requireAuth(s.handleScenario))
	mux.HandleFunc("GET /api/policy/hints", s.requireAuth(s.handleHints))
	mux.HandleFunc("PUT /api/schedule", s.requireAuth(s.handlePutSchedule))
	mux.HandleFunc("GET /api/traffic", s.requireAuth(s.handleTraffic))
	mux.HandleFunc("POST /api/policy/why", s.requireAuth(s.handleWhy))
	mux.HandleFunc("POST /api/policy/test", s.requireAuth(s.handleTestPolicy))
	mux.HandleFunc("POST /api/dns/check", s.requireAuth(s.handleCheckDNS))
	mux.HandleFunc("GET /api/bgp", s.requireAuth(s.handleGetBGP))
	mux.HandleFunc("PUT /api/bgp", s.requireAuth(s.handlePutBGP))
	mux.HandleFunc("POST /api/bgp/check", s.requireAuth(s.handleCheckBGP))
	mux.HandleFunc("POST /api/geo/update", s.requireAuth(s.handleGeoUpdate))
	mux.HandleFunc("DELETE /api/geo/source/{tag}", s.requireAuth(s.handleGeoRemove))
	mux.HandleFunc("GET /api/geo/categories", s.requireAuth(s.handleGeoCategories))
	mux.HandleFunc("GET /api/geo/icon", s.requireAuth(s.handleGeoIcon))
	mux.HandleFunc("GET /api/monitor", s.requireAuth(s.handleMonitor))
	mux.HandleFunc("GET /api/monitor/flows", s.requireAuth(s.handleMonitorFlows))
	mux.HandleFunc("GET /api/log", s.requireAuth(s.handleLog))
	mux.HandleFunc("GET /api/log/download", s.requireAuth(s.handleLogDownload))
	mux.HandleFunc("GET /api/policy/export", s.requireAuth(s.handleExportRules))
	mux.HandleFunc("POST /api/backup", s.requireAuth(s.handleBackup))
	mux.HandleFunc("POST /api/backup/plan", s.requireAuth(s.handleRestorePlan))
	mux.HandleFunc("POST /api/backup/restore", s.requireAuth(s.handleRestore))
	mux.HandleFunc("GET /api/devices", s.requireAuth(s.handleGetDevices))
	mux.HandleFunc("PUT /api/devices", s.requireAuth(s.handlePutDevices))
	mux.HandleFunc("GET /api/devices/{id}/fate", s.requireAuth(s.handleDeviceFate))
	mux.HandleFunc("GET /api/devices/leases", s.requireAuth(s.handleDeviceLeases))
	mux.HandleFunc("GET /api/router", s.requireAuth(s.handleGetRouter))
	mux.HandleFunc("PUT /api/router", s.requireAuth(s.handlePutRouter))
	mux.HandleFunc("PUT /api/router/undo", s.requireAuth(s.handlePutUndo))
	mux.HandleFunc("PUT /api/router/down", s.requireAuth(s.handlePutDown))
	mux.HandleFunc("POST /api/router/check", s.requireAuth(s.handleCheckRouter))
	mux.HandleFunc("POST /api/router/fix", s.requireAuth(s.handleFixRouter))
	mux.HandleFunc("GET /api/access", s.requireAuth(s.handleGetAccess))
	mux.HandleFunc("PUT /api/access", s.requireAuth(s.handlePutAccess))
	mux.HandleFunc("GET /api/usage/rules", s.requireAuth(s.handleRuleUsage))
	mux.HandleFunc("POST /api/router/pin", s.requireAuth(s.handleRouterPin))
	mux.HandleFunc("POST /api/router/test", s.requireAuth(s.handleTestRouter))
	mux.HandleFunc("POST /api/router/sync", s.requireAuth(s.handleSyncRouter))
	mux.HandleFunc("GET /api/notify", s.requireAuth(s.handleGetNotify))
	mux.HandleFunc("PUT /api/notify", s.requireAuth(s.handlePutNotify))
	mux.HandleFunc("POST /api/notify/test", s.requireAuth(s.handleTestNotify))
	mux.HandleFunc("GET /api/usage/{kind}/{name}", s.requireAuth(s.handleUsage))
	mux.HandleFunc("PUT /api/update", s.requireAuth(s.handlePutUpdate))
	mux.HandleFunc("POST /api/update/check", s.requireAuth(s.handleCheckUpdate))
	mux.HandleFunc("PUT /api/failover", s.requireAuth(s.handlePutFailover))
	mux.HandleFunc("POST /api/failover/check", s.requireAuth(s.handleCheckFailover))

	return replyLanguage(s.allowed(s.securityHeaders(s.csrf(mux))))
}

// ---------- middleware ----------

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		if s.cfg.TLS {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// csrf отвергает изменяющие запросы с чужого origin и формы вместо JSON.
func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			writeErr(w, http.StatusForbidden, "запрос с другого origin заблокирован (защита от CSRF)")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				writeErr(w, http.StatusForbidden, "запрос с другого origin заблокирован (защита от CSRF)")
				return
			}
		}
		if r.ContentLength != 0 {
			ct := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]))
			if ct != "application/json" {
				writeErr(w, http.StatusUnsupportedMediaType, "требуется Content-Type: application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := s.sessionUser(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "требуется вход")
			return
		}
		next(w, r, user)
	}
}

func (s *Server) sessionUser(r *http.Request) (string, bool) {
	c, err := r.Cookie(s.cookieName())
	if err != nil {
		return "", false
	}
	// страница сама говорит, сколько секунд человек ничего не нажимал: она опрашивает сервер и без него
	quiet, _ := strconv.Atoi(r.Header.Get("X-Idle"))
	return s.cfg.Sessions.Validate(c.Value, s.clientIP(r), time.Duration(min(max(quiet, 0), 86400))*time.Second, func() string { return s.tunnelOf(r) })
}

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, user string) error {
	token, err := s.cfg.Sessions.Issue(user, s.client(r))
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: token, Path: "/", MaxAge: 24 * 3600,
		HttpOnly: true, Secure: s.cfg.TLS, SameSite: http.SameSiteStrictMode,
	})
	return nil
}

func (s *Server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.TLS, SameSite: http.SameSiteStrictMode,
	})
}

// clientIP возвращает адрес клиента. X-Forwarded-For учитывается только от
// доверенных прокси и читается справа налево.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || len(s.cfg.TrustedProxies) == 0 || !s.trusted(addr) {
		return host
	}
	parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
		if err != nil {
			continue
		}
		if !s.trusted(a) {
			return a.String()
		}
	}
	return host
}

func (s *Server) trusted(a netip.Addr) bool {
	for _, p := range s.cfg.TrustedProxies {
		if p.Contains(a.Unmap()) {
			return true
		}
	}
	return false
}

// ---------- JSON ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	if isEnglish(w) {
		v = englishMessages(v)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// enWriter помечает ответ на запрос английского интерфейса: страница шлёт
// заголовок X-Lang: en. Тексты ошибок и предупреждений в таких ответах
// переводятся по таблице english; остальным клиентам (curl, скрипты) остаётся
// русский, как раньше.
type enWriter struct{ http.ResponseWriter }

func (e enWriter) Unwrap() http.ResponseWriter { return e.ResponseWriter }

func isEnglish(w http.ResponseWriter) bool {
	_, ok := w.(enWriter)
	return ok
}

func replyLanguage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Lang") == "en" {
			w = enWriter{w}
		}
		next.ServeHTTP(w, r)
	})
}

// englishMessages переводит поля error, errors и warnings верхнего уровня
// ответа. Остальные поля (профили, правила, имена) — данные пользователя и не
// трогаются.
func englishMessages(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return v
	}
	changed := false
	for _, k := range []string{"error", "errors", "warnings"} {
		raw, ok := m[k]
		if !ok {
			continue
		}
		var one string
		var many []string
		var out []byte
		switch {
		case len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &one) == nil:
			out, _ = json.Marshal(english.Text(one))
		case json.Unmarshal(raw, &many) == nil && many != nil:
			out, _ = json.Marshal(english.Lines(many))
		default:
			continue
		}
		m[k], changed = out, true
	}
	// причины отказа DNS-серверов лежат глубже: у каждого сервера своя
	if raw, ok := m["dns_status"]; ok {
		var by map[string][]dns.UpStatus
		if json.Unmarshal(raw, &by) == nil {
			for _, list := range by {
				for i := range list {
					list[i].Error = english.Text(list[i].Error)
				}
			}
			m["dns_status"], _ = json.Marshal(by)
			changed = true
		}
	}
	if raw, ok := m["bgp_status"]; ok {
		var list []bgpfeed.Status
		if json.Unmarshal(raw, &list) == nil {
			for i := range list {
				list[i].LastError = english.Text(list[i].LastError)
			}
			m["bgp_status"], _ = json.Marshal(list)
			changed = true
		}
	}
	if !changed {
		return v
	}
	return m
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// decode читает ровно одно JSON-значение ограниченного размера без неизвестных полей.
func decode(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if big := (*http.MaxBytesError)(nil); errors.As(err, &big) {
			writeErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("файл слишком большой: больше %d КиБ", big.Limit>>10))
			return false
		}
		writeErr(w, http.StatusBadRequest, "некорректный JSON: "+err.Error())
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "после JSON найдены лишние данные")
		return false
	}
	return true
}

func timeout(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}

// cacheFor добавляет Cache-Control к ответам next.
func cacheFor(next http.Handler, value string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", value)
		next.ServeHTTP(w, r)
	})
}
