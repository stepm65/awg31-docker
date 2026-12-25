package dns

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"awg31/internal/dnswire"
	"awg31/internal/store"
	"awg31/internal/subfetch"
	"awg31/internal/tunnel"
)

const (
	staticTTL = 300              // срок ответа из статической записи, с
	dotIdle   = 20 * time.Second // сколько ждать следующего запроса в открытом соединении DoT
	dotKeep   = 4                // свободных соединений DoT на сервер
	failHold  = 30 * time.Second // сколько не отвечавший сервер стоит последним в очереди
)

var errPin = errors.New("сертификат сервера не совпадает с отпечатком")

// certInfo — сертификат, который сервер предъявил и который прошёл проверку.
type certInfo struct {
	until  time.Time
	issuer string
}

// secure — соединения с шифрованными серверами. Сертификат проверяется всегда: цепочка, имя и срок,
// либо отпечаток, если он задан. Адрес сервера берётся из статических записей и встроенного списка.
type secure struct {
	tls      *tls.Config
	hosts    func() []store.DNSHost
	remember func(host string, a netip.Addr)

	mu    sync.Mutex
	doh   map[secureKey]*http.Client
	dot   map[secureKey]*dotPool
	certs sync.Map // адрес сервера -> certInfo
}

// secureKey — у каждой метки (пути), сервера и набора адресов свои соединения: сменили запись —
// старые соединения больше не используются.
type secureKey struct {
	mark    int
	up, ips string
}

func newSecure(t *tls.Config, hosts func() []store.DNSHost, remember func(string, netip.Addr)) *secure {
	return &secure{tls: t, hosts: hosts, remember: remember, doh: map[secureKey]*http.Client{}, dot: map[secureKey]*dotPool{}}
}

func (s *Server) staticHosts() []store.DNSHost { return s.Store.Snapshot().PolicySettings().Hosts }

// rememberHost сохраняет адрес сервера, вписанного по имени до появления статических записей.
func (s *Server) rememberHost(host string, a netip.Addr) {
	err := s.Store.Update(func(st *store.State) error {
		p := st.PolicySettings()
		if len(hostAddrs(p.Hosts, host)) > 0 {
			return nil
		}
		p.Hosts = append(append([]store.DNSHost(nil), p.Hosts...), store.DNSHost{Name: hostKey(host), IPs: a.String()})
		st.Policy = &p
		return nil
	})
	if err != nil {
		s.logf("DNS: static record for %s is not saved: %v", host, err)
		return
	}
	s.logf("DNS: address of server %s is saved as a static record: %s", host, a)
}

func (c *secure) exchange(ctx context.Context, q []byte, up Upstream, mark int) ([]byte, error) {
	ips, err := c.lookup(ctx, up.Host(), mark)
	if err != nil {
		return nil, err
	}
	if up.DoH != nil {
		return exchangeDoH(ctx, c.dohClient(up, mark, ips), q, up.DoH)
	}
	return c.dotPool(up, mark, ips).exchange(ctx, q)
}

// lookup находит адреса сервера без запросов к DNS.
func (c *secure) lookup(ctx context.Context, host string, mark int) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a}, nil
	}
	if c.hosts != nil {
		if ips := hostAddrs(c.hosts(), host); len(ips) > 0 {
			return ips, nil
		}
	}
	if ips := builtinAddrs(host); len(ips) > 0 {
		return ips, nil
	}
	if c.remember == nil {
		return nil, fmt.Errorf("нет IP сервера %s: добавьте статическую запись", host)
	}
	return c.adopt(ctx, host, mark)
}

// adopt — один раз для настроек прежних версий: сервер вписан по имени, а записи с его адресом ещё
// нет (новые настройки без неё не сохраняются). Адрес сразу становится статической записью.
func (c *secure) adopt(ctx context.Context, host string, mark int) ([]netip.Addr, error) {
	q, ok := dnswire.Query(randomID(), host, dnswire.TypeA)
	if !ok {
		return nil, fmt.Errorf("недопустимое имя DNS-сервера %q", host)
	}
	var lastErr error
	for _, boot := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		resp, err := exchangeUDP(ctx, q, boot, mark)
		if err != nil {
			lastErr = err
			continue
		}
		for _, a := range dnswire.Answers(resp) {
			if a.Addr.Is4() {
				c.remember(host, a.Addr)
				return []netip.Addr{a.Addr}, nil
			}
		}
		lastErr = fmt.Errorf("нет адреса для %s", host)
	}
	return nil, lastErr
}

func (c *secure) tlsConfig(up Upstream) *tls.Config {
	t := &tls.Config{}
	if c.tls != nil {
		t = c.tls.Clone()
	}
	t.MinVersion = tls.VersionTLS12
	t.ServerName = up.Host()
	t.ClientSessionCache = tls.NewLRUClientSessionCache(4)
	name, pin := up.String(), up.Pin
	// с отпечатком цепочка не проверяется, но сертификат обязан с ним совпасть
	t.InsecureSkipVerify = pin != "" //nolint:gosec // проверка ниже, в VerifyConnection
	t.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errPin
		}
		leaf := cs.PeerCertificates[0]
		if pin != "" && !subfetch.PinMatches(pin, leaf) {
			return errPin
		}
		c.certs.Store(name, certInfo{until: leaf.NotAfter, issuer: issuerName(leaf)})
		return nil
	}
	return t
}

func issuerName(c *x509.Certificate) string {
	if len(c.Issuer.Organization) > 0 {
		return c.Issuer.Organization[0]
	}
	return c.Issuer.CommonName
}

func ipsKey(ips []netip.Addr) string {
	var b strings.Builder
	for _, a := range ips {
		b.WriteString(a.String())
		b.WriteByte(' ')
	}
	return b.String()
}

// dialAny соединяется с первым ответившим адресом сервера.
func dialAny(ctx context.Context, ips []netip.Addr, port string, mark int) (net.Conn, error) {
	var lastErr error
	for i, a := range ips {
		d := dialer(mark)
		if i < len(ips)-1 {
			d.Timeout = 1500 * time.Millisecond // у сервера есть ещё адреса: не ждём первый долго
		}
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(a.String(), port))
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// --- DNS-over-HTTPS ---

func (c *secure) dohClient(up Upstream, mark int, ips []netip.Addr) *http.Client {
	k := secureKey{mark, up.String(), ipsKey(ips)}
	c.mu.Lock()
	defer c.mu.Unlock()
	if h := c.doh[k]; h != nil {
		return h
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			return dialAny(ctx, ips, port, mark)
		},
		TLSClientConfig:     c.tlsConfig(up),
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        8,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 4 * time.Second,
		// Туннель переключился — старое соединение молчит. Проверка замечает это за секунды, а не
		// когда истечёт срок TCP.
		HTTP2: &http.HTTP2Config{SendPingTimeout: 10 * time.Second, PingTimeout: 3 * time.Second},
	}
	h := &http.Client{Transport: tr, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c.doh[k] = h
	return h
}

func exchangeDoH(ctx context.Context, h *http.Client, q []byte, u *url.URL) ([]byte, error) {
	// RFC 8484: ID = 0 повышает попадания в кэш; вернём исходный ID в ответе
	id := dnswire.ID(q)
	body := append([]byte(nil), q...)
	body[0], body[1] = 0, 0
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	resp, err := h.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DoH: ответ %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/dns-message") {
		return nil, fmt.Errorf("DoH: неожиданный тип %q", ct)
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil {
		return nil, err
	}
	if len(out) < 12 {
		return nil, errors.New("DoH: короткий ответ")
	}
	binary.BigEndian.PutUint16(out[0:2], id)
	return out, nil
}

// --- DNS-over-TLS ---

// dotPool держит несколько открытых соединений: рукопожатие TLS на каждый запрос было бы заметно.
type dotPool struct {
	dial func(ctx context.Context) (net.Conn, error)
	mu   sync.Mutex
	idle []dotConn
}

type dotConn struct {
	net.Conn
	used time.Time
}

func (c *secure) dotPool(up Upstream, mark int, ips []netip.Addr) *dotPool {
	k := secureKey{mark, up.String(), ipsKey(ips)}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.dot[k]; p != nil {
		return p
	}
	cfg := c.tlsConfig(up)
	_, port, _ := net.SplitHostPort(up.DoT)
	p := &dotPool{dial: func(ctx context.Context) (net.Conn, error) {
		raw, err := dialAny(ctx, ips, port, mark)
		if err != nil {
			return nil, err
		}
		t := tls.Client(raw, cfg)
		if err := t.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, err
		}
		return t, nil
	}}
	c.dot[k] = p
	return p
}

// take берёт свободное соединение; простоявшие слишком долго закрываются.
func (p *dotPool) take() net.Conn {
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.idle) > 0 {
		c := p.idle[len(p.idle)-1]
		p.idle = p.idle[:len(p.idle)-1]
		if time.Since(c.used) < dotIdle {
			return c.Conn
		}
		_ = c.Close()
	}
	return nil
}

func (p *dotPool) put(c net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.idle) >= dotKeep {
		_ = p.idle[0].Close()
		p.idle = p.idle[1:]
	}
	p.idle = append(p.idle, dotConn{c, time.Now()})
}

func (p *dotPool) exchange(ctx context.Context, q []byte) ([]byte, error) {
	if c := p.take(); c != nil {
		// соединение могло умереть, пока стояло: на него — часть времени, потом новое
		half := time.Now().Add(1500 * time.Millisecond)
		if resp, err := p.ask(ctx, c, q, half); err == nil {
			return resp, nil
		}
	}
	c, err := p.dial(ctx)
	if err != nil {
		return nil, err
	}
	return p.ask(ctx, c, q, time.Time{})
}

func (p *dotPool) ask(ctx context.Context, c net.Conn, q []byte, limit time.Time) ([]byte, error) {
	dl, ok := ctx.Deadline()
	if !ok {
		dl = time.Now().Add(4 * time.Second)
	}
	if !limit.IsZero() && limit.Before(dl) {
		dl = limit
	}
	_ = c.SetDeadline(dl)
	err := writeTCP(c, q)
	var resp []byte
	if err == nil {
		resp, err = readTCP(c)
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	p.put(c)
	return resp, nil
}

// --- состояние серверов и проверка из консоли ---

// UpStatus — как сервер отвечал в последний раз.
type UpStatus struct {
	Server string    `json:"server"`
	OK     bool      `json:"ok"`
	MS     int64     `json:"ms"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
	// Secure — соединение шифруется; CertUntil и Issuer — сертификат, прошедший проверку.
	Secure    bool       `json:"secure"`
	Pinned    bool       `json:"pinned,omitempty"`
	CertUntil *time.Time `json:"cert_until,omitempty"`
	Issuer    string     `json:"issuer,omitempty"`
	// Fingerprint — отпечаток сертификата, которому контейнер не доверяет: его сверяют со своим сервером.
	Fingerprint string `json:"fingerprint,omitempty"`
}

func (s *Server) note(up Upstream, d time.Duration, err error) UpStatus {
	st := UpStatus{Server: up.String(), OK: err == nil, MS: d.Milliseconds(), At: time.Now(), Secure: up.Secure(), Pinned: up.Pin != ""}
	if err != nil {
		st.MS, st.Error, st.Fingerprint = 0, explain(err), fingerprint(err)
	} else if v, ok := s.secure.certs.Load(up.String()); ok && up.Secure() {
		c := v.(certInfo)
		st.CertUntil, st.Issuer = &c.until, c.issuer
	}
	s.status.Store(st.Server, st)
	return st
}

// Status — последнее известное состояние серверов из списка list.
func (s *Server) Status(list string) []UpStatus {
	s.init()
	out := []UpStatus{}
	ups, _ := ParseUpstreams(list)
	for _, u := range ups {
		if v, ok := s.status.Load(u.String()); ok {
			out = append(out, v.(UpStatus))
		}
	}
	return out
}

// order ставит серверы, которые только что не ответили, в конец: иначе каждый запрос ждал бы их.
func (s *Server) order(ups []Upstream) []Upstream {
	if len(ups) < 2 {
		return ups
	}
	good, bad := make([]Upstream, 0, len(ups)), []Upstream(nil)
	for _, u := range ups {
		if v, ok := s.status.Load(u.String()); ok && !v.(UpStatus).OK && time.Since(v.(UpStatus).At) < failHold {
			bad = append(bad, u)
			continue
		}
		good = append(good, u)
	}
	return append(good, bad...)
}

// Check опрашивает серверы списка по пути «через VPN» или «мимо VPN». Соединения новые, время —
// у второго запроса: так видно обычную работу, а не рукопожатие.
func (s *Server) Check(ctx context.Context, viaVPN bool, list string, hosts []store.DNSHost) ([]UpStatus, error) {
	s.init()
	if missing, err := CheckUpstreams(list, hosts); err != nil {
		return nil, err
	} else if len(missing) > 0 {
		return nil, fmt.Errorf("нет IP сервера %s: добавьте статическую запись", missing[0])
	}
	ups, _ := ParseUpstreams(list)
	mark := 0
	if o := s.Tunnels.Options(); viaVPN && o.AutoRoute && o.LanIface != "" {
		if s.Tunnels.Primary() == "" {
			return nil, errors.New("VPN не подключён: проверить этот путь нельзя")
		}
		mark = tunnel.PrimaryMark
	}
	sec := newSecure(s.TLSConfig, func() []store.DNSHost { return hosts }, nil)
	defer sec.close()
	out := make([]UpStatus, len(ups))
	var wg sync.WaitGroup
	for i, up := range ups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var d time.Duration
			var err error
			for range 2 {
				d, err = checkOne(ctx, sec, up, mark)
				if err != nil {
					break
				}
			}
			if v, ok := sec.certs.Load(up.String()); ok {
				s.secure.certs.Store(up.String(), v)
			}
			out[i] = s.note(up, d, err)
		}()
	}
	wg.Wait()
	return out, nil
}

func checkOne(ctx context.Context, sec *secure, up Upstream, mark int) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	q, _ := dnswire.Query(randomID(), "example.com", dnswire.TypeA)
	start := time.Now()
	var resp []byte
	var err error
	if up.Secure() {
		resp, err = sec.exchange(ctx, q, up, mark)
	} else {
		resp, err = exchangeUDP(ctx, q, up.Addr, mark)
	}
	d := time.Since(start)
	if err != nil {
		return d, err
	}
	_, _, end, _ := dnswire.Question(q)
	if !answers(q, resp, end) {
		return d, errors.New("ответ не на этот запрос")
	}
	if rc := dnswire.Rcode(resp); rc != 0 {
		return d, fmt.Errorf("сервер ответил ошибкой DNS %d", rc)
	}
	return d, nil
}

func (c *secure) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range c.doh {
		h.CloseIdleConnections()
	}
	for _, p := range c.dot {
		p.mu.Lock()
		for _, i := range p.idle {
			_ = i.Close()
		}
		p.idle = nil
		p.mu.Unlock()
	}
}

// explain — причина отказа словами, понятными без знания TLS.
func explain(err error) string {
	var inv x509.CertificateInvalidError
	var host x509.HostnameError
	var auth x509.UnknownAuthorityError
	switch {
	case errors.Is(err, errPin):
		return errPin.Error()
	case errors.As(err, &inv) && inv.Reason == x509.Expired:
		if inv.Cert != nil && time.Now().Before(inv.Cert.NotBefore) {
			return "сертификат ещё не действует: проверьте время на роутере (сейчас " + time.Now().Format("02.01.2006 15:04") + ")"
		}
		return "срок сертификата истёк: проверьте время на роутере (сейчас " + time.Now().Format("02.01.2006 15:04") + ")"
	case errors.As(err, &inv):
		return "сертификат не прошёл проверку"
	case errors.As(err, &host):
		return "сертификат выдан на другое имя: возможно, отвечает не тот сервер"
	case errors.As(err, &auth):
		return "сертификат подписан недоверенным центром"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return "не ответил вовремя"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "соединение отклонено"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.EINVAL):
		return "нет пути до сервера"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "соединение оборвано"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "не ответил вовремя"
	}
	return err.Error()
}

func fingerprint(err error) string {
	var auth x509.UnknownAuthorityError
	if !errors.As(err, &auth) {
		return ""
	}
	var ve *tls.CertificateVerificationError
	c := auth.Cert
	if errors.As(err, &ve) && len(ve.UnverifiedCertificates) > 0 {
		c = ve.UnverifiedCertificates[0]
	}
	if c == nil {
		return ""
	}
	sum := sha256.Sum256(c.Raw)
	return hex.EncodeToString(sum[:])
}
