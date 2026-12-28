// Package dns — DNS-форвардер для клиентов LAN (этап 3). Каждый запрос
// проверяется правилами политики: DROP — NXDOMAIN; DIRECT — к серверам «мимо
// VPN»; PROXY — к серверам «через VPN», и сам запрос уходит через основной
// (или указанный в правиле) туннель по метке SO_MARK. Поддерживаются обычный
// DNS (UDP с переходом на TCP), DNS-over-HTTPS (RFC 8484) и DNS-over-TLS (RFC 7858). Адреса из ответов
// для доменных правил передаются политике, чтобы трафик к ним шёл тем же путём.
package dns

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"awg31/internal/dnswire"
	"awg31/internal/policy"
	"awg31/internal/store"
	"awg31/internal/tunnel"
)

// DefaultAllow — от кого принимаются запросы: частные сети и loopback.
// Форвардер не должен становиться открытым резолвером.
var DefaultAllow = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("::1/128"),
}

// Tunnels — что нужно от tunnel.Manager.
type Tunnels interface {
	Primary() string
	Table(name string) int
	Options() tunnel.Options
}

// Exchanger отправляет запрос серверу (подменяется в тестах).
type Exchanger func(ctx context.Context, query []byte, up Upstream, mark int) ([]byte, error)

// Server — форвардер.
type Server struct {
	bindErr atomic.Pointer[string]

	Listen  string // адрес, например ":53"
	Store   *store.Store
	Policy  *policy.Engine
	Tunnels Tunnels
	Allow   []netip.Prefix
	Logf    func(format string, args ...any)
	// Exchange по умолчанию — настоящий обмен по сети (UDP/TCP/DoH).
	Exchange Exchanger
	// Router — адрес роутера: он знает «домашние имена» (nil — неизвестен).
	Router func() netip.Addr
	// TLSConfig для DoH и DoT (nil — системные корневые сертификаты; задаётся в тестах).
	TLSConfig *tls.Config
	// CacheSize — сколько ответов хранить в кэше (0 — кэша нет).
	CacheSize int
	// Now — часы кэша (в тестах подменяются).
	Now func() time.Time

	sem chan struct{}
	// tcpSem — соединения TCP отдельно: простаивающие соединения одного устройства не должны
	// занимать места, нужные обычным запросам по UDP.
	tcpSem chan struct{}
	once   sync.Once
	secure *secure
	status sync.Map // адрес сервера -> UpStatus
	cache  *cache
}

func (s *Server) init() {
	s.once.Do(func() {
		s.sem = make(chan struct{}, 256)
		s.tcpSem = make(chan struct{}, 64)
		if s.Allow == nil {
			s.Allow = DefaultAllow
		}
		s.secure = newSecure(s.TLSConfig, s.staticHosts, s.rememberHost)
		if s.Exchange == nil {
			s.Exchange = s.exchange
		}
		if s.CacheSize > 0 {
			s.cache = newCache(s.CacheSize, s.Now)
		}
	})
}

// CacheStats — состояние кэша ответов (ok=false, если кэш выключен).
func (s *Server) CacheStats() (CacheStats, bool) {
	s.init()
	if s.cache == nil {
		return CacheStats{}, false
	}
	return s.cache.stats(), true
}

// FlushCache сбрасывает кэш ответов.
func (s *Server) FlushCache() {
	s.init()
	if s.cache != nil {
		s.cache.flush()
	}
}

// routeKey — путь запроса в виде строки для ключа кэша. Метка основного туннеля
// одна на все его варианты, поэтому к ней добавляется имя того, кто сейчас основной.
func (s *Server) routeKey(r Route) string {
	via := r.Target
	if via == "" && r.Mark == tunnel.PrimaryMark {
		via = s.Tunnels.Primary()
	}
	return routeKey(r.Mark, via, r.Ups)
}

func (s *Server) logf(f string, a ...any) {
	if s.Logf != nil {
		s.Logf(f, a...)
	}
}

func (s *Server) allowed(a netip.Addr) bool {
	s.init()
	a = a.Unmap()
	for _, p := range s.Allow {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Route — решение по запросу (для тестов и журнала).
type Route struct {
	Action policy.Action
	Target string
	By     string
	Mark   int
	Ups    []Upstream
	Refuse byte // ненулевой rcode — ответить сразу
}

// Decide выбирает путь для имени.
func (s *Server) Decide(name string) Route {
	s.init()
	p := s.Store.Snapshot().PolicySettings()
	r := Route{Action: policy.Proxy, By: "default"}
	if s.Policy != nil {
		if on, _ := s.Policy.Paused(); on { // VPN может и не работать: спрашиваем мимо него
			r.Action = policy.Direct
			r.Ups, _ = ParseUpstreams(p.DirectDNS)
			return r
		}
	}
	if s.Policy != nil && s.Policy.Enabled() {
		r.Action, r.Target, r.By = s.Policy.MatchDomain(name)
	}
	o := s.Tunnels.Options()
	gateway := o.AutoRoute && o.LanIface != ""
	switch r.Action {
	case policy.Drop:
		r.Refuse = dnswire.RcodeNXDomain
		return r
	case policy.Direct:
		r.Ups, _ = ParseUpstreams(p.DirectDNS)
		return r
	}
	r.Ups, _ = ParseUpstreams(p.ProxyDNS)
	if !gateway {
		return r // без режима шлюза туннели не привязаны к таблицам: обычный маршрут
	}
	if r.Target != "" {
		if t := s.Tunnels.Table(r.Target); t != 0 {
			r.Mark = tunnel.ProbeMark(t)
			return r
		}
		if o.KillSwitch {
			r.Refuse = dnswire.RcodeServFail // туннеля нет — запрос не уходит мимо VPN
			return r
		}
	}
	// основной туннель: метка ведёт в таблицу 103, где при kill switch без
	// туннеля только blackhole — запрос не уйдёт мимо VPN
	if o.KillSwitch && !s.viaVPN() {
		r.Refuse = dnswire.RcodeServFail // правило метки не встало: запрос ушёл бы мимо VPN
		return r
	}
	r.Mark = tunnel.PrimaryMark
	return r
}

// Handle отвечает на один запрос клиента.
func (s *Server) Handle(ctx context.Context, query []byte) []byte { return s.handle(ctx, query, false) }

// handle отвечает на запрос; self — спрашивает сам контейнер (запрос с loopback).
func (s *Server) handle(ctx context.Context, query []byte, self bool) []byte {
	s.init()
	name, qtype, _, ok := dnswire.Question(query)
	if !ok {
		return dnswire.ErrorReply(query, 1) // FORMERR
	}
	p := s.Store.Snapshot().PolicySettings()
	if addrs := hostAddrs(p.Hosts, name); len(addrs) > 0 {
		resp := dnswire.AddrReply(query, qtype, addrs, staticTTL)
		if !self {
			if r := s.Decide(name); r.Refuse == 0 {
				s.observe(name, r, resp) // адрес может быть и публичным: правило по имени действует
			}
		}
		return resp
	}
	var r Route
	switch ups := s.localUps(p, name); {
	case ups != nil:
		r = Route{Action: policy.Direct, By: "default", Ups: ups}
	case self:
		// Имена серверов VPN и списков нужны до туннелей: правила к ним не применяются
		r = Route{Action: policy.Direct, By: "default"}
		r.Ups, _ = ParseUpstreams(p.DirectDNS)
	default:
		r = s.Decide(name)
		if s.Policy != nil {
			s.Policy.Note(r.Action)
		}
	}
	if r.Refuse != 0 {
		return dnswire.ErrorReply(query, r.Refuse)
	}
	var (
		ck        cacheKey
		qi        dnswire.Simple
		cacheable bool
	)
	if s.cache != nil {
		if qi, cacheable = dnswire.ParseQuery(query); cacheable {
			ck = makeKey(qi, s.routeKey(r))
			if resp, ok := s.cache.get(ck, query, qi.End); ok {
				s.observe(name, r, resp) // адреса для правил продлеваются и по кэшу
				return resp
			}
		}
	}
	resp, err := s.ask(ctx, query, r.Ups, r.Mark)
	if err != nil {
		s.logf("DNS %s (%s): %v", name, r.Action, err)
		return dnswire.ErrorReply(query, dnswire.RcodeServFail)
	}
	if cacheable {
		s.cache.put(ck, qi, query, resp)
	}
	s.observe(name, r, resp)
	return resp
}

// ask спрашивает серверы по очереди, пока один не ответит.
func (s *Server) ask(ctx context.Context, query []byte, ups []Upstream, mark int) ([]byte, error) {
	// Наружу уходит свой случайный ID, а не ID клиента: угадать его для подмены ответа труднее.
	id := dnswire.ID(query)
	_, _, qEnd, _ := dnswire.Question(query)
	out := append([]byte(nil), query...)
	dnswire.SetID(out, randomID())
	lastErr := errors.New("нужен хотя бы один DNS-сервер")
	for _, up := range s.order(ups) {
		qctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		start := time.Now()
		resp, err := s.Exchange(qctx, out, up, mark)
		cancel()
		if ctx.Err() == nil {
			s.note(up, time.Since(start), err)
		}
		if err != nil {
			lastErr = err
			continue
		}
		if !answers(out, resp, qEnd) {
			lastErr = errors.New("ответ не на этот запрос")
			continue
		}
		dnswire.SetID(resp, id)
		return resp, nil
	}
	return nil, lastErr
}

// observe передаёт политике адреса из ответа: они нужны доменным правилам и
// мониторингу. Вызывается и для ответов из кэша (с оставшимся TTL).
func (s *Server) observe(name string, r Route, resp []byte) {
	if s.Policy == nil {
		return
	}
	ans := dnswire.Answers(resp)
	addrs := make([]netip.Addr, 0, len(ans))
	ttl := uint32(0)
	for i, a := range ans {
		addrs = append(addrs, a.Addr)
		if i == 0 || a.TTL < ttl {
			ttl = a.TTL
		}
	}
	d := time.Duration(ttl) * time.Second
	if s.Policy.Enabled() {
		if r.By != "default" {
			s.Policy.Learn(r.Action, r.Target, r.By, addrs, d)
		}
		// правила с устройствами и портами учатся отдельно: у них свои таблицы
		s.Policy.LearnScoped(name, addrs, d)
	}
	s.Policy.NoteNames(name, addrs, d) // для мониторинга
}

// ListenAndServe слушает UDP и TCP до отмены ctx.
func (s *Server) ListenAndServe(ctx context.Context) error {
	serve, err := s.Bind(ctx)
	if err != nil {
		return err
	}
	serve()
	return nil
}

// Run открывает порт и обслуживает запросы; порт занят — повторяет каждые retry, причина видна в
// BindError. up вызывается один раз, когда порт открылся.
func (s *Server) Run(ctx context.Context, retry time.Duration, up func()) {
	for {
		serve, err := s.Bind(ctx)
		if err == nil {
			s.bindErr.Store(nil)
			s.logf("DNS forwarder: %s (UDP/TCP)", s.Listen)
			up()
			serve()
			return
		}
		msg := err.Error()
		if old := s.bindErr.Swap(&msg); old == nil || *old != msg {
			s.logf("WARNING: DNS forwarder not started: %v (needs NET_BIND_SERVICE for port 53, or DNS_LISTEN with a port above 1024)", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retry):
		}
	}
}

// BindError — почему форвардер не слушает порт ("" — слушает или ещё запускается).
func (s *Server) BindError() string {
	if e := s.bindErr.Load(); e != nil {
		return *e
	}
	return ""
}

// viaVPN — правила, ведущие запросы с меткой в туннель, на месте.
func (s *Server) viaVPN() bool {
	v, ok := s.Tunnels.(interface{ DNSViaVPN() bool })
	return !ok || v.DNSViaVPN()
}

// Bind занимает порты и возвращает функцию обслуживания. Отдельно от неё — чтобы контейнер, который
// сам спрашивает этот форвардер (dns=127.0.0.1), не начал искать имена раньше, чем порт открыт.
func (s *Server) Bind(ctx context.Context) (func(), error) {
	s.init()
	pc, err := net.ListenPacket("udp", s.Listen)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", s.Listen)
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	go func() {
		<-ctx.Done()
		_ = pc.Close()
		_ = ln.Close()
	}()
	return func() {
		go s.serveTCP(ctx, ln)
		s.serveUDP(ctx, pc)
	}, nil
}

func (s *Server) serveUDP(ctx context.Context, pc net.PacketConn) {
	buf := make([]byte, 4096)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		ua, ok := addr.(*net.UDPAddr)
		if !ok || !s.allowed(ua.AddrPort().Addr()) || n < 12 {
			continue
		}
		q := append([]byte(nil), buf[:n]...)
		select {
		case s.sem <- struct{}{}:
		default:
			continue // перегрузка: клиент повторит
		}
		go func() {
			defer func() { <-s.sem }()
			resp := s.handle(ctx, q, ua.AddrPort().Addr().Unmap().IsLoopback())
			if len(resp) > 512 && !hasEDNS(q) {
				resp = truncated(q)
			}
			_, _ = pc.WriteTo(resp, addr)
		}()
	}
}

// hasEDNS — в запросе есть OPT-запись (клиент принимает ответы длиннее 512 байт).
func hasEDNS(q []byte) bool { return len(q) >= 12 && binary.BigEndian.Uint16(q[10:12]) > 0 }

// truncated — ответ с флагом TC: клиент повторит запрос по TCP.
func truncated(q []byte) []byte {
	r := dnswire.ErrorReply(q, 0)
	if len(r) >= 3 {
		r[2] |= 0x02
	}
	return r
}

func (s *Server) serveTCP(ctx context.Context, ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		ta, ok := c.RemoteAddr().(*net.TCPAddr)
		if !ok || !s.allowed(ta.AddrPort().Addr()) {
			_ = c.Close()
			continue
		}
		select {
		case s.tcpSem <- struct{}{}:
		default:
			_ = c.Close()
			continue
		}
		go func() {
			defer func() { <-s.tcpSem }()
			defer c.Close()
			for i := 0; i < 16; i++ {
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				q, err := readTCP(c)
				if err != nil {
					return
				}
				if err := writeTCP(c, s.handle(ctx, q, ta.AddrPort().Addr().Unmap().IsLoopback())); err != nil {
					return
				}
			}
		}()
	}
}

func readTCP(r io.Reader) ([]byte, error) {
	var l [2]byte
	if _, err := io.ReadFull(r, l[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(l[:]))
	if n < 12 {
		return nil, errors.New("короткое сообщение")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func writeTCP(w io.Writer, msg []byte) error {
	if len(msg) > 0xFFFF {
		return errors.New("слишком длинный ответ")
	}
	b := make([]byte, 2+len(msg))
	binary.BigEndian.PutUint16(b, uint16(len(msg)))
	copy(b[2:], msg)
	_, err := w.Write(b)
	return err
}

// --- обмен с серверами ---

// randomID — непредсказуемый ID запроса.
func randomID() uint16 {
	var b [2]byte
	_, _ = rand.Read(b[:]) // crypto/rand в Go ошибок не возвращает
	return binary.BigEndian.Uint16(b[:])
}

// answers — ответ на этот запрос: тот же ID и тот же вопрос. Ответ с ошибкой может прийти без
// вопроса, адресов в нём нет.
func answers(q, resp []byte, qEnd int) bool {
	if !dnswire.IsResponseTo(resp, dnswire.ID(q)) {
		return false
	}
	if binary.BigEndian.Uint16(resp[4:6]) == 0 && dnswire.Rcode(resp) != 0 {
		return binary.BigEndian.Uint16(resp[6:8]) == 0
	}
	return dnswire.SameQuestion(q, resp, qEnd)
}

func dialer(mark int) *net.Dialer {
	d := &net.Dialer{Timeout: 4 * time.Second}
	if mark != 0 {
		d.Control = func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) { serr = setMark(int(fd), mark) }); err != nil {
				return err
			}
			return serr
		}
	}
	return d
}

func (s *Server) exchange(ctx context.Context, q []byte, up Upstream, mark int) ([]byte, error) {
	if up.Secure() {
		return s.secure.exchange(ctx, q, up, mark)
	}
	resp, err := exchangeUDP(ctx, q, up.Addr, mark)
	if err == nil && len(resp) > 2 && resp[2]&0x02 != 0 { // TC: повтор по TCP
		return exchangeTCP(ctx, q, up.Addr, mark)
	}
	return resp, err
}

func exchangeUDP(ctx context.Context, q []byte, addr string, mark int) ([]byte, error) {
	c, err := dialer(mark).DialContext(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	if _, err := c.Write(q); err != nil {
		return nil, err
	}
	_, _, qEnd, _ := dnswire.Question(q)
	buf := make([]byte, 65535)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return nil, err
		}
		if answers(q, buf[:n], qEnd) {
			return append([]byte(nil), buf[:n]...), nil
		}
	}
}

func exchangeTCP(ctx context.Context, q []byte, addr string, mark int) ([]byte, error) {
	c, err := dialer(mark).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	if err := writeTCP(c, q); err != nil {
		return nil, err
	}
	return readTCP(c)
}
