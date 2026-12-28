package dns

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"awg31/internal/dnswire"
	"awg31/internal/store"
	"awg31/internal/subfetch"
	"awg31/internal/tunnel"
)

// Upstream — сервер DNS: Addr (IP:порт) без шифрования, DoH (https-адрес) или DoT (хост:порт).
type Upstream struct {
	Addr string
	DoH  *url.URL
	DoT  string
	// Pin — отпечаток сертификата: с ним доверие только этому сертификату (свой сервер с
	// самоподписанным сертификатом), без него — обычная проверка цепочки, имени и срока.
	Pin string
}

const pinMark = "sha256="

// Secure — запросы к серверу шифруются.
func (u Upstream) Secure() bool { return u.DoH != nil || u.DoT != "" }

// Host — имя или IP шифрованного сервера.
func (u Upstream) Host() string {
	if u.DoH != nil {
		return u.DoH.Hostname()
	}
	h, _, _ := net.SplitHostPort(u.DoT)
	return h
}

func (u Upstream) String() string {
	pin := ""
	if u.Pin != "" {
		pin = "#" + pinMark + u.Pin
	}
	switch {
	case u.DoH != nil:
		return u.DoH.String() + pin
	case u.DoT != "":
		return "tls://" + strings.TrimSuffix(u.DoT, ":853") + pin
	}
	return u.Addr
}

// ParseUpstreams разбирает список через запятую или пробел: «1.1.1.1», «8.8.8.8:53»,
// «[2606:4700:4700::1111]:53», «https://dns.google/dns-query», «tls://dns.google»; к двум последним
// можно добавить отпечаток сертификата «#sha256=…».
func ParseUpstreams(s string) ([]Upstream, error) {
	var out []Upstream
	for _, item := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == ';' }) {
		low := strings.ToLower(item)
		if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "tls://") {
			u, err := parseSecure(item)
			if err != nil {
				return nil, err
			}
			out = append(out, u)
			continue
		}
		if a, err := netip.ParseAddr(item); err == nil {
			out = append(out, Upstream{Addr: netip.AddrPortFrom(a, 53).String()})
			continue
		}
		ap, err := netip.ParseAddrPort(item)
		if err != nil || ap.Port() == 0 {
			return nil, fmt.Errorf("DNS-сервер «%s»: нужен IP, IP:порт, https://…/dns-query или tls://…", item)
		}
		out = append(out, Upstream{Addr: ap.String()})
	}
	if len(out) == 0 {
		return nil, errors.New("нужен хотя бы один DNS-сервер")
	}
	if len(out) > 8 {
		return nil, errors.New("не больше 8 DNS-серверов")
	}
	return out, nil
}

func parseSecure(item string) (Upstream, error) {
	addr, frag, hasPin := strings.Cut(item, "#")
	u, err := url.Parse(addr)
	bad := err != nil || u.User != nil
	if !bad {
		_, aerr := netip.ParseAddr(u.Hostname())
		bad = aerr != nil && !validName(u.Hostname())
	}
	if !bad && u.Port() != "" {
		n, perr := strconv.ParseUint(u.Port(), 10, 16)
		bad = perr != nil || n == 0
	}
	var out Upstream
	if !bad && strings.EqualFold(u.Scheme, "tls") {
		if (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
			bad = true
		}
		port := u.Port()
		if port == "" {
			port = "853"
		}
		out.DoT = net.JoinHostPort(strings.ToLower(u.Hostname()), port)
	} else if !bad {
		if u.Path == "" {
			u.Path = "/dns-query"
		}
		out.DoH = u
	}
	if bad {
		if strings.HasPrefix(strings.ToLower(item), "tls://") {
			return out, fmt.Errorf("DoT-сервер «%s»: нужен адрес вида tls://хост", item)
		}
		return out, fmt.Errorf("DoH-сервер «%s»: нужен адрес вида https://хост/dns-query", item)
	}
	if hasPin {
		v, ok := strings.CutPrefix(frag, pinMark)
		if !ok || v == "" {
			return out, fmt.Errorf("DNS-сервер «%s»: после # нужен отпечаток сертификата sha256=…", item)
		}
		if out.Pin, err = subfetch.NormalizePin(v); err != nil {
			return out, err
		}
	}
	return out, nil
}

// validName — допустимое имя узла (в том числе из одного слова: nas).
func validName(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, l := range strings.Split(s, ".") {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, c := range l {
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
				return false
			}
		}
	}
	return true
}

// Provider — публичный DNS, который выбирают в консоли из списка.
type Provider struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Plain string `json:"plain"`
	DoH   string `json:"doh"`
	DoT   string `json:"dot"`
	IPs   string `json:"ips"`
}

// Providers — известные публичные серверы. Адреса встроены: шифрованный сервер находится без
// единого открытого запроса. Взяты из документации поставщиков (25.12.2026).
var Providers = []Provider{
	{"cloudflare", "Cloudflare", "1.1.1.1", "https://cloudflare-dns.com/dns-query", "tls://one.one.one.one", "1.1.1.1, 1.0.0.1"},
	{"google", "Google", "8.8.8.8", "https://dns.google/dns-query", "tls://dns.google", "8.8.8.8, 8.8.4.4"},
	{"quad9", "Quad9", "9.9.9.9", "https://dns.quad9.net/dns-query", "tls://dns.quad9.net", "9.9.9.9, 149.112.112.112"},
	{"adguard", "AdGuard DNS", "94.140.14.14", "https://dns.adguard-dns.com/dns-query", "tls://dns.adguard-dns.com", "94.140.14.14, 94.140.15.15"},
	{"yandex", "Yandex", "77.88.8.8", "https://common.dot.dns.yandex.net/dns-query", "tls://common.dot.dns.yandex.net", "77.88.8.8, 77.88.8.1"},
}

// builtinAddrs — адреса встроенного сервера по имени.
func builtinAddrs(host string) []netip.Addr {
	for _, p := range Providers {
		for _, a := range []string{p.DoH, p.DoT} {
			if u, err := url.Parse(a); err == nil && strings.EqualFold(u.Hostname(), host) {
				return parseAddrs(p.IPs)
			}
		}
	}
	return nil
}

func parseAddrs(s string) (out []netip.Addr) {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if a, err := netip.ParseAddr(f); err == nil && a.Zone() == "" {
			out = append(out, a.Unmap())
		}
	}
	return out
}

func hostKey(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")) }

// hostAddrs — адреса имени из статических записей пользователя.
func hostAddrs(hosts []store.DNSHost, name string) []netip.Addr {
	if len(hosts) == 0 {
		return nil
	}
	name = hostKey(name)
	for _, h := range hosts {
		if h.Name == name {
			return parseAddrs(h.IPs)
		}
	}
	return nil
}

// NormalizeHosts проверяет статические записи и приводит их к одному виду.
func NormalizeHosts(in []store.DNSHost) ([]store.DNSHost, error) {
	if len(in) > 200 {
		return nil, errors.New("не больше 200 статических записей")
	}
	var out []store.DNSHost
	seen := map[string]bool{}
	for _, h := range in {
		n := hostKey(h.Name)
		if !validName(n) {
			return nil, fmt.Errorf("статическая запись: недопустимое имя «%s»", h.Name)
		}
		if seen[n] {
			return nil, fmt.Errorf("статическая запись «%s» повторяется: укажите все IP в одной", n)
		}
		seen[n] = true
		var ips []string
		for _, f := range strings.FieldsFunc(h.IPs, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
			a, err := netip.ParseAddr(f)
			if err != nil || a.Zone() != "" || a.IsUnspecified() {
				return nil, fmt.Errorf("статическая запись «%s»: «%s» — не IP-адрес", n, f)
			}
			ips = append(ips, a.Unmap().String())
		}
		if len(ips) == 0 || len(ips) > 8 {
			return nil, fmt.Errorf("статическая запись «%s»: нужен IP-адрес, не больше 8", n)
		}
		out = append(out, store.DNSHost{Name: n, IPs: strings.Join(ips, ", ")})
	}
	return out, nil
}

// NormalizeLocal проверяет список домашних имён.
func NormalizeLocal(s string) (string, error) {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' }) {
		n := hostKey(strings.TrimPrefix(strings.TrimPrefix(f, "*"), "."))
		if !validName(n) {
			return "", fmt.Errorf("домашние имена: недопустимый домен «%s»", f)
		}
		out = append(out, n)
	}
	if len(out) > 20 {
		return "", errors.New("домашние имена: не больше 20 доменов")
	}
	return strings.Join(out, ", "), nil
}

// CheckUpstreams проверяет список серверов настройки. Имя шифрованного сервера обязано иметь адрес
// в статических записях или среди встроенных: искать его открытым запросом контейнер не станет.
// missing — имена без адреса.
func CheckUpstreams(s string, hosts []store.DNSHost) (missing []string, err error) {
	ups, err := ParseUpstreams(s)
	if err != nil {
		return nil, err
	}
	for _, u := range ups {
		h := u.Host()
		if !u.Secure() {
			ap, _ := netip.ParseAddrPort(u.Addr)
			if a := ap.Addr(); a.IsLoopback() || a.IsUnspecified() {
				return nil, fmt.Errorf("DNS-сервер «%s»: это сам контейнер, он спрашивал бы себя по кругу", u.Addr)
			}
			continue
		}
		if a, err := netip.ParseAddr(h); err == nil {
			if a.IsLoopback() || a.IsUnspecified() {
				return nil, fmt.Errorf("DNS-сервер «%s»: это сам контейнер, он спрашивал бы себя по кругу", h)
			}
			continue
		}
		if len(hostAddrs(hosts, h)) == 0 && len(builtinAddrs(h)) == 0 {
			missing = append(missing, hostKey(h))
		}
	}
	return missing, nil
}

// localUps — роутер, если имя домашнее (или это обратный запрос по частному адресу); иначе nil.
func (s *Server) localUps(p store.Policy, name string) []Upstream {
	if p.LocalNames == "" || s.Router == nil {
		return nil
	}
	name = hostKey(name)
	match := privatePTR(name)
	for _, d := range strings.Split(p.LocalNames, ", ") {
		match = match || name == d || strings.HasSuffix(name, "."+d)
	}
	if !match {
		return nil
	}
	a := s.Router()
	if !a.IsValid() {
		return nil
	}
	return []Upstream{{Addr: netip.AddrPortFrom(a, 53).String()}}
}

// Lookup узнаёт адреса имени для правил (policy.Lookup). Спрашивает серверы «мимо VPN»: их ответы
// ближе к тем, что получают клиенты. Если эти серверы без шифрования, имена, которые идут через VPN,
// спрашиваются через VPN: провайдер увидел бы весь список и мог бы подменить ответы.
func (s *Server) Lookup(ctx context.Context, name string, proxy bool) ([]netip.Addr, error) {
	s.init()
	p := s.Store.Snapshot().PolicySettings()
	if a := hostAddrs(p.Hosts, name); len(a) > 0 {
		return a, nil
	}
	if s.localUps(p, name) != nil {
		return nil, nil
	}
	ups, err := ParseUpstreams(p.DirectDNS)
	if err != nil {
		return nil, err
	}
	o, mark := s.Tunnels.Options(), 0
	if proxy && slices.ContainsFunc(ups, func(u Upstream) bool { return !u.Secure() }) {
		if s.Tunnels.Primary() == "" {
			return nil, errors.New("VPN не подключён, а DNS мимо VPN без шифрования")
		}
		if ups, err = ParseUpstreams(p.ProxyDNS); err != nil {
			return nil, err
		}
		if o.AutoRoute && o.LanIface != "" {
			if o.KillSwitch && !s.viaVPN() {
				return nil, errors.New("правила маршрутизации контейнера не на месте: DNS через VPN недоступен")
			}
			mark = tunnel.PrimaryMark
		}
	}
	types := []uint16{dnswire.TypeA}
	if o.IPv6 {
		types = append(types, dnswire.TypeAAAA)
	}
	var out []netip.Addr
	for _, typ := range types {
		q, ok := dnswire.Query(randomID(), name, typ)
		if !ok {
			return nil, nil
		}
		resp, err := s.ask(ctx, q, ups, mark)
		if err != nil {
			return out, errors.New(explain(err))
		}
		for _, a := range dnswire.Answers(resp) {
			out = append(out, a.Addr)
		}
	}
	return out, nil
}

// privatePTR — обратное имя адреса из частной сети (4.3.2.10.in-addr.arpa).
func privatePTR(name string) bool {
	rev, ok := strings.CutSuffix(name, ".in-addr.arpa")
	if !ok {
		return false
	}
	f := strings.Split(rev, ".")
	if len(f) != 4 {
		return false
	}
	a, err := netip.ParseAddr(f[3] + "." + f[2] + "." + f[1] + "." + f[0])
	return err == nil && a.IsPrivate()
}
