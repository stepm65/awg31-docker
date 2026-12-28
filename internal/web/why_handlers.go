package web

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"

	"awg31/internal/english"
	"awg31/internal/failover"
	"awg31/internal/policy"
	"awg31/internal/store"
	"awg31/internal/subfetch"
)

// Check — один шаг пути до сайта. Текст по коду Key собирает интерфейс.
type Check struct {
	ID    string         `json:"id"`    // dns | rule | list | tunnel | site | device
	State string         `json:"state"` // ok | bad | warn | skip
	Key   string         `json:"key"`
	Args  map[string]any `json:"args,omitempty"`
}

type whyReply struct {
	testReply
	Checks []Check `json:"checks"`
}

const whyAddrs = 8 // столько адресов сайта проверяется

// handleWhy проходит путь до сайта так же, как запрос устройства, и говорит, где он обрывается. В
// отличие от проверки правил, обращается к DNS, к роутеру и к самому сайту.
func (s *Server) handleWhy(w http.ResponseWriter, r *http.Request, _ string) {
	q, ok := s.readTest(w, r)
	if !ok {
		return
	}
	ctx, cancel := timeout(r, 60*time.Second)
	defer cancel()
	rep := whyReply{testReply: s.explain(q)}
	add := func(id, state, key string, args map[string]any) {
		for k, v := range args {
			if e, ok := v.(error); ok { // причина — на языке интерфейса
				if v = e.Error(); isEnglish(w) {
					v = english.Text(e.Error())
				}
				args[k] = v
			}
		}
		rep.Checks = append(rep.Checks, Check{id, state, key, args})
	}
	proxy := rep.Action == policy.Proxy
	addrs := s.whyDNS(ctx, q, proxy, add)
	s.whyRule(rep, addrs, add)
	if rep.Action != policy.Drop {
		if proxy {
			s.whyList(ctx, rep, addrs, add)
		}
		via, up := "", true
		if proxy {
			via, up = s.whyTunnel(rep.Exit, add)
		}
		if up {
			s.whySite(ctx, q, addrs, via, add)
		}
		s.whyDevice(ctx, q, addrs, add)
	}
	writeJSON(w, http.StatusOK, rep)
}

type addCheck func(id, state, key string, args map[string]any)

func (s *Server) whyDNS(ctx context.Context, q testQuery, proxy bool, add addCheck) []netip.Addr {
	if a, err := netip.ParseAddr(q.name); err == nil {
		add("dns", "skip", "dnsIP", nil)
		return []netip.Addr{a.Unmap()}
	}
	if s.cfg.DNS == nil {
		add("dns", "skip", "dnsOff", nil)
		return nil
	}
	c, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	found, err := s.cfg.DNS.Lookup(c, policy.NormalizeHost(q.name), proxy)
	if len(found) == 0 {
		if err != nil {
			add("dns", "bad", "dnsErr", map[string]any{"err": err})
		} else {
			add("dns", "bad", "dnsNone", nil)
		}
		return nil
	}
	if len(found) > whyAddrs {
		found = found[:whyAddrs]
	}
	add("dns", "ok", "dnsOk", map[string]any{"ip": found[0].String(), "n": len(found)})
	return found
}

func (s *Server) whyRule(rep whyReply, addrs []netip.Addr, add addCheck) {
	args := map[string]any{"rule": rep.Rule, "by": rep.By}
	switch rep.Action {
	case policy.Drop:
		add("rule", "bad", "ruleDrop", args)
		return
	case policy.Direct:
		key := "ruleDirect"
		if rep.By == policy.ByPause {
			key = "rulePause"
		} else if rep.By == policy.ByDevice {
			key = "ruleDevDirect"
		}
		add("rule", "ok", key, args)
		return
	}
	// Ядро решает по адресу, а не по имени: адрес должен быть уже известен правилам.
	if rep.By == policy.ByDevice {
		add("rule", "ok", "ruleDevice", nil)
		return
	}
	if !s.cfg.Policy.Enabled() {
		add("rule", "ok", "ruleOff", nil)
		return
	}
	known := 0
	for _, a := range addrs {
		if act, _, _ := s.cfg.Policy.MatchIP(a); act == policy.Proxy {
			known++
		}
	}
	if len(addrs) > 0 && known == 0 {
		args["ip"] = addrs[0].String()
		add("rule", "bad", "ruleNoIP", args)
		return
	}
	add("rule", "ok", "ruleProxy", args)
}

func (s *Server) whyList(ctx context.Context, rep whyReply, addrs []netip.Addr, add addCheck) {
	if s.cfg.Router == nil {
		return
	}
	set, st := s.cfg.Store.Snapshot().RouterSettings(), s.cfg.Router.Status()
	// весь трафик устройства или сети роутер отдаёт по другим правилам: список адресов ни при чём
	if m, whole := st.Marks, s.cfg.Store.Snapshot().PolicyAt(time.Now()).WholeLAN(); m != nil && (rep.By == policy.ByDevice || whole) {
		switch {
		case m.Whole, rep.By == policy.ByDevice && m.Dev, whole && m.All && m.Empty == "":
			add("list", "ok", "listWhole", nil)
		default:
			add("list", "bad", "listOld", nil)
		}
		return
	}
	switch {
	case set.Mode == store.RouterBGP:
		if st.BGP.State == "established" {
			add("list", "ok", "listBGP", map[string]any{"n": st.BGP.Announced})
		} else {
			add("list", "bad", "listBGPDown", nil)
		}
		return
	case set.Mode != store.RouterAddressList || set.Pass == "":
		add("list", "skip", "listOff", nil)
		return
	case len(addrs) == 0:
		return
	}
	c, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	in, err := s.cfg.Router.Listed(c, addrs)
	args := map[string]any{"ip": addrs[0].String(), "list": set.AddressList, "n": in, "all": len(addrs)}
	switch {
	case err != nil:
		add("list", "bad", "listErr", map[string]any{"err": err})
	case in == len(addrs):
		add("list", "ok", "listOk", args)
	case in > 0:
		add("list", "warn", "listPart", args)
	case st.Fill != nil:
		args["a"], args["b"] = st.Fill.Done, st.Fill.Total
		add("list", "warn", "listFill", args)
	case st.Dropped > 0:
		args["dropped"], args["limit"] = st.Dropped, st.Limit
		add("list", "bad", "listLimit", args)
	default:
		add("list", "bad", "listNo", args)
	}
}

// whyTunnel выбирает туннель, через который пойдёт сайт; у группы — первого исправного участника.
func (s *Server) whyTunnel(x policy.Exit, add addCheck) (via string, up bool) {
	args := map[string]any{"name": x.Name}
	switch x.Kind {
	case "tunnel", "group":
	case "blocked":
		add("tunnel", "bad", "tunBlocked", args)
		return "", false
	default:
		add("tunnel", "bad", "tunNone", args)
		return "", false
	}
	names := []string{x.Name}
	if x.Kind == "group" {
		for _, g := range s.cfg.Store.Snapshot().Groups {
			if g.Name == x.Name {
				names = names[:0]
				for _, m := range g.Members {
					names = append(names, m.Name)
				}
			}
		}
	}
	health := map[string]failover.Health{}
	if s.cfg.Failover != nil {
		for _, h := range s.cfg.Failover.Status().Tunnels {
			health[h.Name] = h
		}
	}
	for _, n := range names {
		if h := health[n]; h.Up && h.State == failover.StateHealthy {
			add("tunnel", "ok", "tunOk", map[string]any{"name": n, "ms": h.ProbeMs, "hs": h.HandshakeAge})
			return n, true
		}
	}
	h := health[names[0]]
	args["name"] = names[0]
	if h.Reason != "" {
		args["err"] = errors.New(h.Reason)
		add("tunnel", "bad", "tunErr", args)
	} else {
		add("tunnel", "warn", "tunUnknown", args)
	}
	return names[0], s.cfg.Tunnels.Table(names[0]) != 0
}

// whySite соединяется с сайтом той же дорогой: через туннель via или, если он пуст, напрямую.
func (s *Server) whySite(ctx context.Context, q testQuery, addrs []netip.Addr, via string, add addCheck) {
	port := q.port
	if port == 0 {
		port = 443
	}
	if q.proto == "udp" {
		add("site", "skip", "siteUDP", nil)
		return
	}
	var dst netip.Addr
	for _, a := range addrs {
		if a.Is4() { // внутри туннеля IPv6 есть не у всех серверов
			dst = a
			break
		}
	}
	if !dst.IsValid() {
		return
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	check := func(a string) error { return subfetch.CheckAddr(a, false, "проверки") }
	target, start := net.JoinHostPort(dst.String(), strconv.Itoa(int(port))), time.Now()
	var conn net.Conn
	var err error
	if via != "" {
		conn, err = s.cfg.Tunnels.DialVia(c, via, target, check)
	} else {
		d := net.Dialer{Control: func(_, a string, _ syscall.RawConn) error { return check(a) }}
		conn, err = d.DialContext(c, "tcp4", target)
	}
	args := map[string]any{"via": via, "port": port, "ip": dst.String()}
	if err != nil {
		key := "siteFail"
		if errors.Is(err, syscall.ECONNREFUSED) {
			key = "siteRefused"
		}
		add("site", "bad", key, args)
		return
	}
	defer conn.Close()
	args["ms"] = max(1, time.Since(start).Milliseconds())
	if _, e := netip.ParseAddr(q.name); e == nil || port != 443 {
		add("site", "ok", "siteOpen", args)
		return
	}
	if err := tls.Client(conn, &tls.Config{ServerName: policy.NormalizeHost(q.name)}).HandshakeContext(c); err != nil {
		var bad *tls.CertificateVerificationError
		var host x509.HostnameError
		if errors.As(err, &bad) || errors.As(err, &host) {
			add("site", "bad", "siteCert", args)
		} else {
			add("site", "bad", "siteCut", args) // соединение есть, а шифрование обрывают
		}
		return
	}
	add("site", "ok", "siteOk", args)
}

func (s *Server) whyDevice(ctx context.Context, q testQuery, addrs []netip.Addr, add addCheck) {
	if s.cfg.Monitor == nil || len(addrs) == 0 {
		return
	}
	snap := s.cfg.Monitor.Flows(ctx)
	if snap.Source == "none" {
		return
	}
	want, n, who := map[string]bool{}, 0, ""
	for _, a := range addrs {
		want[a.String()] = true
	}
	for _, c := range snap.Conns {
		if (want[c.Dst] || (c.Host != "" && c.Host == q.name)) && (!q.src.IsValid() || c.Src == q.src.String()) {
			n, who = n+1, c.Device
		}
	}
	if n > 0 {
		add("device", "ok", "devYes", map[string]any{"n": n, "who": who})
	} else {
		add("device", "skip", "devNo", nil)
	}
}
