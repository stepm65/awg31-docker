package web

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"awg31/internal/store"
	"awg31/internal/version"
	"awg31/routeros"
)

// Скрипт router-setup.rsc отдаёт сам контейнер: роутер выполняет
//
//	/tool/fetch url="https://<адрес контейнера>:8443/router-setup.rsc?all=1" dst-path=...; /import ...
//
// и получает скрипт той же версии, что и образ, уже с нужными настройками. Адрес запроса без входа:
// RouterOS не умеет логиниться в веб-консоль, а в скрипте нет ничего секретного (он лежит в репозитории
// и в релизе). Поэтому защита другая: запрос принимается только с частных адресов, а всё, что попадает
// в скрипт из строки запроса, проверяется по жёсткому шаблону (имя списка, булевы флаги) — подставить
// в скрипт, который администратор выполнит на роутере, постороннюю команду нельзя.

var (
	setupList = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,63}$`)
	setupIIF  = regexp.MustCompile(`^!?[A-Za-z0-9_.-]{1,63}$`) // «!WAN» — любой интерфейс, кроме WAN
)

// setupParams — настройки скрипта: те же :global, что описаны в шапке router-setup.rsc.
type setupParams struct {
	Hint netip.Addr // адрес контейнера, каким его видит роутер (AWG31IPHINT)
	All  bool       // AWG31ALL: весь интернет-трафик LAN
	List string     // AWG31LIST: имя address-list ("" — awg31)
	IIF  string     // AWG31IIFLIST: список интерфейсов-источников ("" — по умолчанию)
	Last bool       // AWG31LAST: правила в конце цепочки mangle
	// Plain — только сам скрипт, без строк с настройками: install-container.rsc сверяет его с
	// контрольной суммой, а настройки задаёт на роутере сам.
	Plain bool
}

// parseSetupQuery разбирает строку запроса строго: лишние и повторяющиеся ключи — ошибка,
// так опечатка в параметре не превращается молча в «настройка по умолчанию».
func parseSetupQuery(q url.Values) (setupParams, error) {
	var p setupParams
	for key, vals := range q {
		if len(vals) != 1 {
			return p, fmt.Errorf("parameter %q given more than once", key)
		}
		val := vals[0]
		switch key {
		case "v": // произвольная метка версии: чтобы адрес не кэшировался
		case "all", "last", "plain":
			var b bool
			switch strings.ToLower(val) {
			case "1", "true", "yes", "on":
				b = true
			case "", "0", "false", "no", "off":
			default:
				return p, fmt.Errorf("parameter %q must be 1 or 0", key)
			}
			switch key {
			case "all":
				p.All = b
			case "last":
				p.Last = b
			default:
				p.Plain = b
			}
		case "list":
			if val != "" && !setupList.MatchString(val) {
				return p, fmt.Errorf("parameter list: latin letters, digits, _ . - only, up to 63 characters")
			}
			p.List = val
		case "iif":
			if val != "" && !setupIIF.MatchString(val) {
				return p, fmt.Errorf("parameter iif: an interface list name, or !name; latin letters, digits, _ . - only")
			}
			p.IIF = val
		default:
			return p, fmt.Errorf("unknown parameter %q", key)
		}
	}
	return p, nil
}

func rosBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// routerSetupScript — настройки (:global) и сам скрипт. Все значения уже проверены по шаблонам
// выше или сформированы здесь, так что кавычка или перевод строки в них не попадёт.
func routerSetupScript(p setupParams, in store.Install) string {
	if p.Plain {
		return routeros.RouterSetup
	}
	hint := ""
	if p.Hint.IsValid() && p.Hint.Is4() {
		hint = p.Hint.String()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# awg31 %s: router-setup.rsc from the container; the settings below come from the request\n", version.Version)
	fmt.Fprintf(&b, ":global AWG31IPHINT %q\n", hint)
	fmt.Fprintf(&b, ":global AWG31ALL %s\n", rosBool(p.All))
	fmt.Fprintf(&b, ":global AWG31LIST %q\n", p.List)
	fmt.Fprintf(&b, ":global AWG31IIFLIST %q\n", p.IIF)
	fmt.Fprintf(&b, ":global AWG31LAST %s\n", rosBool(p.Last))
	// Имена из установки: без сохранённых ответов меню скрипт завёл бы второй набор правил с обычными.
	for _, x := range [][3]string{{"NAME", in.Name, "awg31"}, {"TABLE", in.Table, "awg31"}, {"PREFIX", in.Prefix, "awg31_"}} {
		if x[1] != "" && x[1] != x[2] {
			fmt.Fprintf(&b, ":global AWG31%s %q\n", x[0], x[1])
		}
	}
	b.WriteString(routeros.RouterSetup)
	return b.String()
}

// localAddr — адрес, на который пришёл запрос: для контейнера за роутером это его собственный адрес
// на veth (dst-nat и /tool/fetch приходят именно на него).
func localAddr(r *http.Request) netip.AddrPort {
	la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok || la == nil {
		return netip.AddrPort{}
	}
	ap, err := netip.ParseAddrPort(la.String())
	if err != nil {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
}

// setupEndpoint — схема и адрес:порт контейнера для строки `/tool/fetch` на странице «RouterOS».
// Пусто, если запрос пришёл по loopback или адрес неизвестен.
func setupEndpoint(r *http.Request) (scheme, addr string) {
	ap := localAddr(r)
	if !ap.IsValid() || !ap.Addr().Is4() || ap.Addr().IsLoopback() || ap.Addr().IsUnspecified() {
		return "", ""
	}
	scheme = "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme, ap.String()
}

// privateClient — запрос пришёл из частной сети или с самого контейнера.
func (s *Server) privateClient(r *http.Request) bool {
	a, err := netip.ParseAddr(s.clientIP(r))
	if err != nil {
		return false
	}
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast()
}

func (s *Server) handleRouterSetup(w http.ResponseWriter, r *http.Request) {
	if !s.privateClient(r) {
		http.Error(w, "forbidden: the router script is served to private networks only", http.StatusForbidden)
		return
	}
	p, err := parseSetupQuery(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if ap := localAddr(r); ap.IsValid() && ap.Addr().Is4() && !ap.Addr().IsLoopback() && !ap.Addr().IsUnspecified() {
		p.Hint = ap.Addr()
	}
	s.cfg.Logf("router-setup.rsc is served to %s (all=%v list=%q iif=%q)", s.clientIP(r), p.All, p.List, p.IIF)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, routerSetupScript(p, s.cfg.Install))
}
