// Команда awgd — управляющий демон AmneziaWG 3.1 в контейнере: WebUI, профили,
// подписки и пробы здоровья.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"awg31/internal/auth"
	"awg31/internal/bgpfeed"
	"awg31/internal/conf"
	"awg31/internal/dns"
	"awg31/internal/failover"
	"awg31/internal/geo"
	"awg31/internal/group"
	"awg31/internal/journal"
	"awg31/internal/monitor"
	"awg31/internal/notify"
	"awg31/internal/policy"
	"awg31/internal/ros"
	"awg31/internal/store"
	"awg31/internal/subfetch"
	"awg31/internal/subsync"
	"awg31/internal/tlsutil"
	"awg31/internal/tunnel"
	"awg31/internal/update"
	"awg31/internal/usage"
	"awg31/internal/version"
	"awg31/internal/web"
)

func main() {
	// Журнал контейнера RouterOS и терминалы не показывают UTF-8: см. asciiWriter.
	log.SetOutput(asciiWriter{os.Stderr})
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(); err != nil {
			fmt.Fprintln(asciiWriter{os.Stderr}, err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		log.Printf("ERROR: %v", err)
		os.Exit(1)
	}
}

// healthURL — адрес /healthz на loopback с тем же портом и схемой, что у WebUI.
func healthURL() string {
	port := "8443"
	if _, p, err := net.SplitHostPort(env("UI_LISTEN", ":8443")); err == nil && p != "" {
		port = p
	}
	scheme := "https"
	if strings.ToLower(env("UI_TLS", "auto")) == "off" {
		scheme = "http"
	}
	return scheme + "://127.0.0.1:" + port + "/healthz"
}

// healthcheck — для HEALTHCHECK в Dockerfile: не требует wget и принимает
// самоподписанный сертификат, потому что ходит только на 127.0.0.1.
func healthcheck() error {
	client := &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // только loopback
		},
	}
	resp, err := client.Get(healthURL())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: HTTP %d", resp.StatusCode)
	}
	return nil
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	switch strings.ToLower(env(key, "")) {
	case "1", "on", "true", "yes":
		return true
	case "0", "off", "false", "no":
		return false
	}
	return def
}

// setLocalZone задаёт время журнала: таблиц часовых поясов в образе нет, поэтому установщик передаёт
// смещение роутера (/system/clock get gmt-offset). RouterOS отдаёт его секундами (отрицательное — как
// беззнаковое 32-битное число) или строкой «+07:00».
func setLocalZone(v string) {
	if sec, ok := parseOffset(strings.TrimSpace(v)); ok {
		time.Local = time.FixedZone("", sec)
	}
}

func parseOffset(v string) (int, bool) {
	const day = 24 * 3600
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		if n > 1<<31 {
			n -= 1 << 32
		}
		return int(n), n > -day && n < day
	}
	sign := 1
	switch {
	case strings.HasPrefix(v, "-"):
		sign, v = -1, v[1:]
	case strings.HasPrefix(v, "+"):
		v = v[1:]
	}
	p := strings.Split(v, ":")
	if len(p) < 2 || len(p) > 3 {
		return 0, false
	}
	h, err1 := strconv.Atoi(p[0])
	m, err2 := strconv.Atoi(p[1])
	if err1 != nil || err2 != nil || h < 0 || h > 14 || m < 0 || m > 59 {
		return 0, false
	}
	return sign * (h*3600 + m*60), true
}

// parseCacheSize разбирает DNS_CACHE_SIZE: число записей кэша ответов DNS
// (пусто — значение по умолчанию, 0 — кэш выключен).
func parseCacheSize(v string) (int, error) {
	if v == "" {
		return dns.DefaultCacheSize, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 65536 {
		return 0, fmt.Errorf("DNS_CACHE_SIZE: expected a number from 0 to 65536, got %q", v)
	}
	return n, nil
}

// parsePrefixes разбирает список «10.0.0.0/8, 192.168.1.1»; одиночный адрес — это /32 (/128).
func parsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if p, err := netip.ParsePrefix(item); err == nil {
			out = append(out, p)
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("%q: ожидался IP или CIDR", item)
		}
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// adminPassword читает пароль из ADMIN_PASSWORD_FILE (предпочтительно, docker secrets) или ADMIN_PASSWORD.
func adminPassword() (string, error) {
	if path := env("ADMIN_PASSWORD_FILE", ""); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("ADMIN_PASSWORD_FILE: %w", err)
		}
		return strings.TrimRight(string(raw), "\r\n"), nil
	}
	return os.Getenv("ADMIN_PASSWORD"), nil
}

// jrnl — последние сообщения для страницы «Журнал»: туда строки идут в UTF-8, а в журнал
// контейнера (stdout/stderr) — транслитом.
var jrnl = journal.New(3000)

func run() error {
	setLocalZone(os.Getenv("TZ_OFFSET"))
	log.SetOutput(io.MultiWriter(asciiWriter{os.Stderr}, &journal.Writer{J: jrnl}))
	importEntrypointLog(jrnl, env("RUN_DIR", "/run/awg31"))
	logf := log.New(io.MultiWriter(asciiWriter{os.Stdout}, &journal.Writer{J: jrnl}), "", log.LstdFlags).Printf
	logf("awg31 %s", version.Version)

	dataDir := env("DATA_DIR", "/data")
	st, err := store.Open(dataDir)
	if err != nil {
		return err
	}
	if lost := st.LostSecrets(); len(lost) > 0 {
		logf("WARNING: could not decrypt saved secrets (%s): secret.key is missing or belongs to another installation; enter the router password, notification settings and subscription tokens again", strings.Join(lost, ", "))
	}

	// Имена из меню установки. Начало комментариев может кончаться пробелом, поэтому берём как есть.
	inst := store.NewInstall(os.Getenv("ROUTER_CONTAINER"), os.Getenv("ROUTER_LIST"), os.Getenv("ROUTER_PREFIX"), os.Getenv("ROUTER_TABLE"))
	oldList := ""
	if next := st.Snapshot(); os.Getenv("ROUTER_LIST") != "" {
		if oldList = next.SetInstallList(inst.List); next.InstallList != st.Snapshot().InstallList {
			if err := st.Update(func(s *store.State) error { s.SetInstallList(inst.List); return nil }); err != nil {
				return err
			}
		}
		if oldList != "" {
			logf("RouterOS: the address list is now %q, as chosen during the installation (it was %q)", inst.List, oldList)
		}
	}

	// Пароль администратора из окружения: один раз при первом запуске.
	if !st.Snapshot().Configured() {
		pw, err := adminPassword()
		if err != nil {
			return err
		}
		if pw != "" {
			user := env("ADMIN_USER", "admin")
			if err := auth.ValidatePassword(pw); err != nil {
				return fmt.Errorf("ADMIN_PASSWORD: %w", err)
			}
			hash, err := auth.HashPassword(pw)
			if err != nil {
				return err
			}
			if err := st.Update(func(s *store.State) error { s.User, s.PassHash = user, hash; return nil }); err != nil {
				return err
			}
			logf("administrator password for %q is set from the environment; change it only through the WebUI from now on", user)
		}
	}

	runner := tunnel.ExecRunner{Timeout: 45 * time.Second}
	topts, err := networkOptions(context.Background(), runner, logf)
	if err != nil {
		return err
	}
	topts.Inbound = func(name string) bool { return st.Snapshot().Inbound[name] }
	topts.InboundCon = func(name string) bool { return st.Snapshot().InboundConsole(name) }
	topts.InboundNet = func(name string) bool { return st.Snapshot().InboundNet[name] }
	if topts.AutoRoute && topts.AllowInbound {
		logf("AWG_TUNNEL_INBOUND: new connections from all tunnels to the console and the LAN are allowed")
		if topts.InboundAll {
			logf("WARNING: AWG_TUNNEL_INBOUND=all: the other side of the tunnel can also reach the internet through the home connection")
		}
	}
	tm := tunnel.New(runner, topts)
	if err := tm.EnsureRouting(context.Background()); err != nil {
		logf("WARNING: %v", err)
	}
	nt := &notify.Notifier{Store: st, Logf: logf}
	subs := &subsync.Service{Store: st, Tunnels: tm, AllowHTTP: envBool("ALLOW_INSECURE_SUBSCRIPTIONS", false), Logf: logf,
		OnFail: func(name string, err error) {
			nt.Notify(notify.Event{Type: notify.SubscriptionError, Subject: name, Detail: err.Error()})
		},
		OnWarn: func(name string, w subsync.Warning) {
			ev := notify.Event{Type: notify.SubscriptionTraffic, Subject: name, Left: w.Left, Total: w.Total}
			if w.Expire != 0 {
				ev.Type, ev.Until = notify.SubscriptionExpiry, time.Unix(w.Expire, 0)
			}
			nt.Notify(ev)
		}}
	if subs.AllowHTTP {
		logf("WARNING: ALLOW_INSECURE_SUBSCRIPTIONS=on: subscriptions over plain HTTP are allowed")
	}

	proxies, err := parsePrefixes(env("TRUSTED_PROXIES", ""))
	if err != nil {
		return fmt.Errorf("TRUSTED_PROXIES: %w", err)
	}

	var setupToken string
	if !st.Snapshot().Configured() {
		if setupToken, err = auth.NewToken(); err != nil {
			return err
		}
		logf("================ FIRST-TIME SETUP ================")
		logf("Open the WebUI and enter the setup token (SETUP TOKEN): %s", setupToken)
		logf("The token is single-use and valid until the container restarts.")
		logf("=====================================================")
	}

	tlsMode := strings.ToLower(env("UI_TLS", "auto"))
	gateway := topts.AutoRoute && topts.LanIface != ""
	hs, _ := strconv.Atoi(env("HEALTH_MAX_HANDSHAKE_SEC", "0"))
	maxHS := time.Duration(hs) * time.Second
	fo := &failover.Monitor{Store: st, Tunnels: tm, Gateway: gateway, Logf: logf, Exclude: func(name string) bool {
		raw, err := st.ReadProfile(name)
		if err != nil {
			return false
		}
		cfg, err := conf.Parse(raw)
		return err == nil && cfg.IsServer() // сервер не бывает основным туннелем
	}}
	grp := &group.Manager{Store: st, Tunnels: tm, Runner: runner, Logf: logf, IPv6Balance: envBool("AWG_GROUP_IPV6_BALANCE", false)}
	tm.SetGroups(grp)
	router := group.Router{Manager: tm, G: grp} // туннели и группы под одним именем для политики и DNS
	watcher := &notify.Watcher{N: nt}
	fo.OnHealth = func(ctx context.Context, usable map[string]bool) {
		tunnels, ping := fo.Status().Tunnels, map[string]int64{}
		for _, h := range tunnels {
			ping[h.Name] = h.ProbeMs
		}
		grp.SetPings(ping)
		grp.SetHealth(ctx, usable)
		watcher.Observe(tunnels)
	}
	fo.OnSwitch = func(from, to, reason string) {
		nt.Notify(notify.Event{Type: notify.FailoverSwitch, From: from, To: to, Detail: reason})
	}
	fo.Keep = func(name string) bool { return grp.Members()[name] }
	fo.IsGroup = grp.Has
	geoStore := &geo.Store{Dir: filepath.Join(dataDir, "geo"), CacheDir: env("CACHE_DIR", "")}
	geoStore.PrepareIcons()
	geoStore.Via = geoVia(tm, fo)
	if err := nameGeoTags(st, logf); err != nil {
		return err
	}
	pol := &policy.Engine{Store: st, Geo: geoStore, Tunnels: router, Runner: runner, Dir: topts.RunDir, Logf: logf}
	if err := pol.Reload(); err != nil {
		logf("policy: geo databases: %v", err)
	}
	tm.OnChange(pol.Invalidate) // PROXY@туннель зависит от того, какие туннели подняты, а ядро убирает маршруты исчезнувшего интерфейса
	tm.OnChange(grp.TunnelsChanged)
	grp.OnChange(pol.MarkDirty)
	rosMgr := &ros.Manager{Store: st, Policy: pol, Tunnels: tm, Runner: runner, Logf: logf, Name: inst.Name, Install: inst}
	if oldList != "" {
		rosMgr.Replaces(oldList)
	}
	var dnsSrv *dns.Server
	if gateway && envBool("DNS_ENABLE", true) {
		allow, err := parsePrefixes(env("DNS_ALLOW", ""))
		if err != nil {
			return fmt.Errorf("DNS_ALLOW: %w", err)
		}
		cacheSize, err := parseCacheSize(env("DNS_CACHE_SIZE", ""))
		if err != nil {
			return err
		}
		dnsSrv = &dns.Server{Listen: env("DNS_LISTEN", ":53"), Store: st, Policy: pol, Tunnels: router, Allow: allow, Logf: logf, CacheSize: cacheSize}
		pol.OnTime = dnsSrv.FlushCache // ответы, выданные при прежних правилах, больше не годятся
	}
	var feeds *bgpfeed.Manager
	if gateway {
		feeds = &bgpfeed.Manager{Store: st, Dir: filepath.Join(dataDir, "bgp"), Logf: logf, OnChange: pol.MarkDirty, Dial: feedDialer(tm, fo), Exclude: vpnEndpoints(tm)}
		geoStore.Feeds = feeds.IPs
		feeds.LoadSaved()
	}
	if err := applyFailoverEnv(st); err != nil {
		return err
	}

	mon := &monitor.Monitor{Store: st, Policy: pol, Tunnels: tm, Runner: runner, Logf: logf,
		Ifaces: func() []string { n, _ := st.ListProfiles(); return n }}

	meter := &usage.Meter{Store: st, Runner: runner, Dir: filepath.Join(dataDir, "usage"), IPv6: topts.IPv6, Tunnels: mon.Ifaces, Rules: mon.RuleBytes, Logf: logf}
	if gateway {
		meter.Lan = topts.LanIface
	}

	upd := &update.Checker{Store: st, Current: version.Version, Off: !envBool("UPDATE_CHECK", true), Logf: logf, OnNew: func(v string) {
		nt.Notify(notify.Event{Type: notify.NewVersion, From: version.Version, To: v})
	}}

	openAccess := strings.EqualFold(strings.TrimSpace(env("AWG_UI_ALLOW", "")), "any")
	if a := st.Snapshot().Access; a != nil && a.On {
		if openAccess {
			logf("WebUI: AWG_UI_ALLOW=any, the list of allowed addresses is ignored")
		} else {
			logf("WebUI opens only from: %s. If you lost access, set AWG_UI_ALLOW=any for the container and restart it", strings.Join(a.Addrs, ", "))
		}
	}
	sessions := auth.NewSessions(24*time.Hour, 64)
	sessions.Idle = func() time.Duration { return time.Duration(st.Snapshot().IdleMin) * time.Minute }
	srv := web.New(web.Config{
		Update: upd,
		Store:  st, Tunnels: tm, Subs: subs, Failover: fo, Groups: grp, Policy: pol, Geo: geoStore, Router: rosMgr, Monitor: mon, Journal: jrnl, Notify: nt, DNSEnabled: dnsSrv != nil, DNSCache: dnsCacheStats(dnsSrv), DNS: dnsSrv, BGP: feeds, Usage: meter,
		Install:        inst,
		Autostart:      func(ctx context.Context) { autostart(ctx, st, tm, logf) },
		Sessions:       sessions,
		Limiter:        auth.NewLimiter(5, 2*time.Minute, time.Minute, 4096),
		SetupToken:     setupToken,
		TLS:            tlsMode != "off",
		TrustedProxies: proxies,
		AllowHTTPSubs:  subs.AllowHTTP,
		OpenAccess:     openAccess,
		Logf:           logf,
	})

	httpSrv := &http.Server{
		Addr:              env("UI_LISTEN", ":8443"),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}

	var certFile, keyFile string
	switch tlsMode {
	case "auto":
		sans := tlsutil.DefaultSANs(strings.Split(env("UI_TLS_SANS", ""), ",")...)
		cert, fp, err := tlsutil.LoadOrCreate(filepath.Join(dataDir, "tls"), sans)
		if err != nil {
			return fmt.Errorf("сертификат WebUI: %w", err)
		}
		httpSrv.TLSConfig = tlsutil.ServerConfig(cert)
		logf("WebUI over HTTPS: %s", tlsutil.Describe(fp))
	case "files":
		certFile, keyFile = env("UI_TLS_CERT", ""), env("UI_TLS_KEY", "")
		if certFile == "" || keyFile == "" {
			return errors.New("UI_TLS=files требует UI_TLS_CERT и UI_TLS_KEY")
		}
	case "off":
		logf("WARNING: UI_TLS=off: password and cookie travel in clear text; acceptable only behind a trusted TLS proxy")
	default:
		return fmt.Errorf("UI_TLS: неизвестный режим %q (auto|files|off)", tlsMode)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 2)
	go func() {
		logf("WebUI listening on %s (TLS: %s)", httpSrv.Addr, tlsMode)
		var err error
		if tlsMode == "off" {
			err = httpSrv.ListenAndServe()
		} else {
			err = httpSrv.ListenAndServeTLS(certFile, keyFile)
		}
		if !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	var healthSrv *http.Server
	if addr := env("HEALTH_LISTEN", ""); addr != "" {
		healthSrv = &http.Server{
			Addr:              addr,
			Handler:           web.HealthHandler(tm, maxHS, fo.Dead),
			ReadHeaderTimeout: 5 * time.Second,
			WriteTimeout:      10 * time.Second,
		}
		go func() {
			logf("health probe listening on %s (status code only, no body)", addr)
			if err := healthSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}

	go guardLocalRule(ctx, runner, tm, topts.IPv6, pol.Invalidate, logf)
	go subs.Run(ctx)
	go pol.Run(ctx)
	if feeds != nil {
		go feeds.Run(ctx)
	}
	go mon.Run(ctx)
	go meter.Run(ctx)
	if dnsSrv != nil {
		rosMgr.Ready = pol.Ready()
	}
	rosMgr.Alive = func(ctx context.Context) bool { return web.Alive(ctx, tm, maxHS, fo.Dead) }
	go rosMgr.Run(ctx)
	go nt.Run(ctx)
	go upd.Run(ctx)
	geoStore.OnDone = geoDone(pol, nt, logf)
	geoStore.OnFile = func() { _ = pol.Reload() } // чего ещё не хватает, скажет OnDone
	go geoUpdater(ctx, st, geoStore)
	if dnsSrv != nil {
		dnsSrv.Router = cachedAddr(func() netip.Addr { return rosMgr.RouterIP(ctx) })
		go dnsSrv.Run(ctx, 30*time.Second, func() {
			go pol.RunResolve(ctx, dnsSrv.Lookup, func() bool { return !st.Snapshot().PolicySettings().ResolveOff })
		})
	}
	go func() {
		autostart(ctx, st, tm, logf)
		fo.Run(ctx)
	}()

	select {
	case <-ctx.Done():
		logf("shutdown signal received")
	case err := <-errCh:
		stop()
		logf("server error: %v", err)
		saveUsage(meter)
		shutdown(httpSrv, healthSrv, st, tm, logf)
		return err
	}
	saveUsage(meter)
	shutdown(httpSrv, healthSrv, st, tm, logf)
	return nil
}

// autostart поднимает туннели, которые были подняты до перезапуска контейнера.
func autostart(ctx context.Context, st *store.Store, tm *tunnel.Manager, logf func(string, ...any)) {
	var failed []string
	defer func() {
		if len(failed) > 0 {
			go retryStart(ctx, st, tm, failed, 30*time.Second, logf)
		}
	}()
	snap := st.Snapshot()
	profiles, _ := st.ListProfiles()
	// порядок: сначала список приоритета, потом остальные по имени — так первый
	// поднятый (и ставший основным) туннель предсказуем
	names := failover.Order(snap.Priority, profiles)
	for _, n := range failover.Order(nil, profiles) {
		if !slicesContains(names, n) {
			names = append(names, n)
		}
	}
	for _, name := range names {
		if !snap.Up[name] || ctx.Err() != nil {
			continue
		}
		text, err := st.ReadProfile(name)
		if err != nil {
			logf("autostart %s: %v", name, err)
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		err = tm.Up(cctx, name, text)
		cancel()
		if err != nil && !errors.Is(err, tunnel.ErrAlreadyUp) {
			logf("autostart %s: %v", name, err)
			failed = append(failed, name)
			continue
		}
		logf("autostart: tunnel %s is up", name)
	}
	if p := snap.Primary; p != "" && tm.Primary() != p && (tm.Table(p) != 0 || snap.HasGroup(p)) {
		if err := tm.SetPrimary(ctx, p); err != nil {
			logf("autostart: primary tunnel %s: %v", p, err)
		}
	}
}

// retryStart поднимает туннели, которые не поднялись при старте: после включения роутера ещё нет
// интернета или верного времени (без него не проходит проверка сертификата DNS), и имя сервера VPN
// не находится. Туннель, который тем временем выключили, не трогаем.
func retryStart(ctx context.Context, st *store.Store, tm *tunnel.Manager, names []string, every time.Duration, logf func(string, ...any)) {
	for try := 0; try < 20 && len(names) > 0; try++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		var left []string
		for _, name := range names {
			text, err := st.ReadProfile(name)
			if err != nil || !st.Snapshot().Up[name] {
				continue
			}
			cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			err = tm.Up(cctx, name, text)
			cancel()
			switch {
			case err == nil:
				logf("autostart: tunnel %s is up", name)
			case !errors.Is(err, tunnel.ErrAlreadyUp):
				left = append(left, name)
			}
		}
		names = left
	}
	if len(names) > 0 {
		logf("autostart: gave up on %s", strings.Join(names, ", "))
	}
}

// cachedAddr запоминает ответ f на минуту.
func cachedAddr(f func() netip.Addr) func() netip.Addr {
	var mu sync.Mutex
	var a netip.Addr
	var until time.Time
	return func() netip.Addr {
		mu.Lock()
		defer mu.Unlock()
		if time.Now().After(until) {
			a, until = f(), time.Now().Add(time.Minute)
		}
		return a
	}
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// applyFailoverEnv задаёт настройки резервирования из окружения при первом
// запуске (AWG_FAILOVER_MODE и др.); дальше они меняются в WebUI.
func applyFailoverEnv(st *store.Store) error {
	if st.Snapshot().Failover != nil || env("AWG_FAILOVER_MODE", "") == "" {
		return nil
	}
	f := store.DefaultFailover()
	f.Mode = env("AWG_FAILOVER_MODE", f.Mode)
	f.Trigger = env("AWG_FAILOVER_TRIGGER", f.Trigger)
	f.ProbeTarget = env("AWG_FAILOVER_PROBE", f.ProbeTarget)
	f.Failback = envBool("AWG_FAILOVER_FAILBACK", false)
	if err := f.Validate(); err != nil {
		return fmt.Errorf("AWG_FAILOVER_*: %w", err)
	}
	return st.Update(func(s *store.State) error { s.Failover = &f; return nil })
}

// saveUsage досчитывает и сохраняет расход, пока туннели и правила счёта ещё на месте.
func saveUsage(m *usage.Meter) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	m.Collect(ctx)
	m.Save()
}

// shutdown останавливает серверы и опускает туннели, не меняя сохранённое
// состояние «поднят»: при следующем запуске они поднимутся снова.
func shutdown(web, health *http.Server, st *store.Store, tm *tunnel.Manager, logf func(string, ...any)) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// на остановку RouterOS и Docker дают 10 секунд: открытая страница консоли не должна занять их все
	wctx, wcancel := context.WithTimeout(ctx, 2*time.Second)
	defer wcancel()
	_ = web.Shutdown(wctx)
	if health != nil {
		_ = health.Shutdown(wctx)
	}
	ifaces, _ := tm.Status(ctx)
	for _, i := range ifaces {
		name := i.Name
		if err := tm.Down(ctx, name); err != nil && !errors.Is(err, tunnel.ErrNotUp) {
			logf("stopping %s: %v", name, err)
		}
	}
	logf("stopped")
}

// networkOptions собирает настройки режима шлюза из окружения:
// AWG_AUTO_ROUTE (on), AWG_LAN_IFACE (по маршруту по умолчанию),
// AWG_KILLSWITCH (on), AWG_TUNNEL_INBOUND (не задана — переключатель у каждого туннеля), AWG_ENABLE_IPV6 (on, если IPv6 есть в контейнере).
func networkOptions(ctx context.Context, r tunnel.Runner, logf func(string, ...any)) (tunnel.Options, error) {
	o := tunnel.Options{
		RunDir:    env("RUN_DIR", "/run/awg31"),
		AutoRoute: envBool("AWG_AUTO_ROUTE", true),
		Awg:       env("AWG_BIN", ""),       // по умолчанию /usr/bin/awg
		AwgQuick:  env("AWG_QUICK_BIN", ""), // по умолчанию /usr/bin/awg-quick
		Logf:      logf,
	}
	if !o.AutoRoute {
		logf("gateway mode is off (AWG_AUTO_ROUTE=off): routes as in plain awg-quick")
		return o, nil
	}
	o.KillSwitch = envBool("AWG_KILLSWITCH", true)
	switch v := strings.ToLower(env("AWG_TUNNEL_INBOUND", "")); v {
	case "": // решает переключатель в консоли
	case "block", "allow", "all":
		o.InboundLocked, o.AllowInbound, o.InboundAll = true, v != "block", v == "all"
	default:
		return o, fmt.Errorf("AWG_TUNNEL_INBOUND: expected block, allow or all, got %q", v)
	}
	if envBool("AWG_ENABLE_IPV6", true) {
		if o.IPv6 = tunnel.IPv6Available(); !o.IPv6 {
			logf("IPv6 is unavailable in the container (disable_ipv6=1): the tunnel works over IPv4 only")
		} else if _, err := r.Run(ctx, "ip6tables", "-w", "-S", "FORWARD"); err != nil {
			// без фильтра IPv6 туннель был бы открыт снаружи по IPv6
			o.IPv6 = false
			logf("WARNING: ip6tables does not work here (%v): the tunnel works over IPv4 only", err)
		}
	}
	if v := env("AWG_LAN_IFACE", ""); v != "" {
		if !tunnel.ValidIfaceName(v) {
			return o, fmt.Errorf("AWG_LAN_IFACE: недопустимое имя интерфейса %q", v)
		}
		o.LanIface = v
	} else if v, err := detectLan(ctx, r); err == nil {
		o.LanIface = v
	} else {
		logf("WARNING: LAN interface not found (%v): NAT and MSS clamp only, no LAN routing and no kill switch", err)
	}
	logf("gateway mode: LAN=%s, kill switch=%v, IPv6=%v, table %d", orDash(o.LanIface), o.KillSwitch, o.IPv6, tunnel.RouteTable)
	return o, nil
}

// detectLan ждёт маршрут по умолчанию: сеть контейнера бывает готова на пару секунд позже него.
func detectLan(ctx context.Context, r tunnel.Runner) (string, error) {
	for try := 0; ; try++ {
		v, err := tunnel.DetectLanIface(ctx, r)
		if err == nil || try == 5 {
			return v, err
		}
		time.Sleep(time.Second)
	}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// nameGeoTags один раз дописывает источник тегам geosite/geoip, у которых его нет (так правила
// хранились до 0.9.17): смена источника по умолчанию больше не уводит их к чужому списку.
func nameGeoTags(st *store.Store, logf func(string, ...any)) error {
	p := st.Snapshot().PolicySettings()
	named := geo.NameTags(p.Rules, p.GeoSiteURL, p.GeoIPURL)
	if named == p.Rules {
		return nil
	}
	p.Rules = named
	logf("rules: list categories without a source now name it (geosite:iplist:youtube.com)")
	return st.Update(func(s *store.State) error { s.Policy = &p; return nil })
}

// geoVia — через какой туннель качать списки, если напрямую не получается: основной, если он
// работает, иначе любой работающий.
func geoVia(tm *tunnel.Manager, fo *failover.Monitor) func() *geo.Route {
	return func() *geo.Route {
		fs, name := fo.Status(), ""
		for _, h := range fs.Tunnels {
			if h.Up && h.State == failover.StateHealthy && tm.Table(h.Name) != 0 && (name == "" || h.Name == fs.Primary) {
				name = h.Name
			}
		}
		if name == "" {
			return nil
		}
		return &geo.Route{Name: name, Dial: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return tm.DialVia(ctx, name, addr, func(a string) error { return subfetch.CheckAddr(a, false, "списков") })
		}}
	}
}

// feedDialer соединяет с внешним BGP-сервером: через тот же туннель, что и списки, или напрямую.
func feedDialer(tm *tunnel.Manager, fo *failover.Monitor) bgpfeed.Dialer {
	via := geoVia(tm, fo)
	return func(ctx context.Context, vpn bool, addr string, control func(int) error) (net.Conn, error) {
		if !vpn {
			d := net.Dialer{Timeout: 15 * time.Second, Control: func(_, _ string, c syscall.RawConn) error {
				var serr error
				if control != nil {
					if err := c.Control(func(fd uintptr) { serr = control(int(fd)) }); err != nil {
						return err
					}
				}
				return serr
			}}
			return d.DialContext(ctx, "tcp4", addr)
		}
		name := tm.Primary()
		if r := via(); r != nil {
			name = r.Name
		}
		if name == "" || tm.Table(name) == 0 {
			return nil, bgpfeed.ErrNoVPN
		}
		return tm.DialViaControl(ctx, name, addr, func(string) error { return nil }, control)
	}
}

// vpnEndpoints — адреса серверов VPN: в списках внешнего сервера их быть не должно.
func vpnEndpoints(tm *tunnel.Manager) func(context.Context) []netip.Addr {
	return func(ctx context.Context) []netip.Addr {
		list, err := tm.Status(ctx)
		if err != nil {
			return nil
		}
		seen, out := map[netip.Addr]bool{}, []netip.Addr{}
		for _, i := range list {
			for _, p := range i.Peers {
				if ap, err := netip.ParseAddrPort(p.Endpoint); err == nil && ap.Addr().Unmap().Is4() && !seen[ap.Addr().Unmap()] {
					seen[ap.Addr().Unmap()] = true
					out = append(out, ap.Addr().Unmap())
				}
			}
		}
		return out
	}
}

// geoUpdater раз в час проверяет, не пора ли обновить базы geo (по GeoUpdateHours) и всё ли
// нужное правилам скачано. Само скачивание — в geo.Store: оно общее с кнопками консоли, и каждый
// источник обновляется независимо от других.
func geoUpdater(ctx context.Context, st *store.Store, g *geo.Store) {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if p := st.Snapshot().PolicySettings(); p.Enabled {
				rules, _ := policy.Parse(st.Snapshot().GeoRules(p.Rules))
				policy.PrepareGeo(g, p, rules)
				if req := (geo.Request{MaxAge: time.Duration(p.GeoUpdateHours) * time.Hour}); g.Pending(req) {
					g.Start(req)
				}
			}
			timer.Reset(time.Hour)
		}
	}
}

// geoDone — что делать после скачивания баз: перечитать правила, записать итог в журнал и один раз
// на серию сбоев уведомить.
func geoDone(pol *policy.Engine, nt *notify.Notifier, logf func(string, ...any)) func(int, error) {
	var streak notify.Streak
	return func(done int, err error) {
		if streak.Observe("download", err) {
			nt.Notify(notify.Event{Type: notify.GeoError, Detail: err.Error()})
		}
		if err != nil {
			logf("geo databases: %v", err)
		}
		if done > 0 {
			logf("geo databases updated (files: %d)", done)
			if err := pol.Reload(); err != nil {
				logf("policy: geo databases: %v", err)
			}
		}
	}
}

// guardLocalRule следит, чтобы правило «lookup local» не пропадало (см.
// tunnel.EnsureLocalRule): без него контейнер не отвечает ни роутеру, ни себе. Заодно
// возвращает правила kill switch, если они пропали.
func guardLocalRule(ctx context.Context, r tunnel.Runner, tm *tunnel.Manager, ipv6 bool, onFix func(), logf func(string, ...any)) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	last := tm.RoutingError() // об этом уже написано при запуске
	for {
		if fixed := tunnel.EnsureLocalRule(ctx, r, ipv6); len(fixed) > 0 {
			logf("ip rule 'lookup local' was missing (%s), restored: without it the container does not answer on its own addresses", strings.Join(fixed, " "))
		}
		msg := ""
		if fixed, err := tm.RepairRouting(ctx); err != nil {
			msg = err.Error()
		} else if fixed {
			logf("routing rules of the container (kill switch, DNS) were missing, restored")
			onFix() // вместе с ними могли пропасть и правила политики
		}
		if msg != "" && msg != last {
			logf("WARNING: %s", msg)
		}
		last = msg
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// importEntrypointLog переносит в журнал строки entrypoint.sh: он работает до awgd и пишет
// их ещё и в RUN_DIR/entrypoint.log («<unix-время> <текст>»).
func importEntrypointLog(j *journal.Journal, runDir string) {
	raw, err := os.ReadFile(filepath.Join(runDir, "entrypoint.log"))
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(raw), "\n") {
		ts, text, ok := strings.Cut(line, " ")
		sec, err := strconv.ParseInt(ts, 10, 64)
		if !ok || err != nil {
			continue
		}
		j.AddAt(time.Unix(sec, 0), "[entrypoint] "+text)
	}
}

// dnsCacheStats — состояние кэша DNS для интерфейса (nil, если форвардера нет).
func dnsCacheStats(srv *dns.Server) func() (dns.CacheStats, bool) {
	if srv == nil {
		return nil
	}
	return srv.CacheStats
}
