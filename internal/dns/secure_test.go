package dns

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"awg31/internal/dnswire"
	"awg31/internal/store"
)

// testCert — сертификат на имя name со сроком от from до to; доверие к нему задаёт pool.
func testCert(t *testing.T, name string, from, to time.Time) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{Organization: []string{"Test CA"}}, NotBefore: from, NotAfter: to,
		DNSNames: []string{name}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

// dotServer — DoT-сервер: отвечает адресом 203.0.113.9 и считает соединения и запросы.
func dotServer(t *testing.T, cert tls.Certificate, perConn int) (port string, conns, queries *atomic.Int32) {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	conns, queries = &atomic.Int32{}, &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			go func() {
				defer c.Close()
				for n := 0; perConn == 0 || n < perConn; n++ {
					q, err := readTCP(c)
					if err != nil {
						return
					}
					queries.Add(1)
					_ = writeTCP(c, reply(q, "203.0.113.9"))
				}
			}()
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, conns, queries
}

func hostsServer(t *testing.T, pool *x509.CertPool, hosts ...store.DNSHost) *Server {
	t.Helper()
	s, _, _ := setup(t, "PROXY youtube.com\n")
	s.TLSConfig = &tls.Config{RootCAs: pool}
	if err := s.Store.Update(func(st *store.State) error { st.Policy.Hosts = hosts; return nil }); err != nil {
		t.Fatal(err)
	}
	s.init()
	return s
}

func one(t *testing.T, list string) Upstream {
	t.Helper()
	u, err := ParseUpstreams(list)
	if err != nil {
		t.Fatal(err)
	}
	return u[0]
}

func TestParseSecure(t *testing.T) {
	pin := strings.Repeat("ab", 32)
	for in, want := range map[string]string{
		"tls://dns.google":                                         "tls://dns.google",
		"TLS://DNS.Google:853":                                     "tls://dns.google",
		"tls://9.9.9.9:8853":                                       "tls://9.9.9.9:8853",
		"tls://ns.home#sha256=" + pin:                              "tls://ns.home#sha256=" + pin,
		"https://ns.home/q#sha256=" + pin:                          "https://ns.home/q#sha256=" + pin,
		"https://dns.quad9.net/dns-query":                          "https://dns.quad9.net/dns-query",
		"tls://ns.home#sha256=" + strings.Repeat("AB:", 31) + "AB": "tls://ns.home#sha256=" + pin,
	} {
		if got := one(t, in).String(); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	for _, bad := range []string{"tls://", "tls://a/b", "tls://a:0", "tls://a:99999", "tls://a b", "tls://-x", "https://x/#frag", "tls://x#sha256=12", "tls://u@x", "https://"} {
		if u, err := ParseUpstreams(bad); err == nil && bad != "tls://a b" {
			t.Errorf("%q принят: %v", bad, u)
		}
	}
	if m, err := CheckUpstreams("https://dns.google/dns-query, tls://one.one.one.one, https://1.1.1.1/dns-query, tls://ns.home, 8.8.8.8", nil); err != nil || strings.Join(m, " ") != "ns.home" {
		t.Fatalf("без адреса только свой сервер: %v %v", m, err)
	}
	if _, err := CheckUpstreams("127.0.0.1", nil); err == nil {
		t.Fatal("сам себя контейнер спрашивать не может")
	}
	for _, p := range Providers { // встроенный список цел: всё разбирается и у каждого имени есть адреса
		for _, a := range []string{p.Plain, p.DoH, p.DoT} {
			if m, err := CheckUpstreams(a, nil); err != nil || len(m) > 0 {
				t.Errorf("%s: %v %v", a, m, err)
			}
		}
	}
}

func TestDoT(t *testing.T) {
	now := time.Now()
	cert, pool := testCert(t, "ns.home", now.Add(-time.Hour), now.Add(time.Hour))
	port, conns, queries := dotServer(t, cert, 0)
	s := hostsServer(t, pool, store.DNSHost{Name: "ns.home", IPs: "127.0.0.1"})
	up := one(t, "tls://ns.home:"+port)
	q, _ := dnswire.Query(7, "a.example", dnswire.TypeA)
	for range 5 {
		resp, err := s.exchange(context.Background(), q, up, 0)
		if err != nil || len(dnswire.Answers(resp)) != 1 {
			t.Fatal(err)
		}
	}
	if conns.Load() != 1 || queries.Load() != 5 {
		t.Fatalf("соединение одно на все запросы: %d, запросов %d", conns.Load(), queries.Load())
	}
	// сервер закрывает соединение после каждого ответа: следующий запрос идёт по новому
	port, conns, _ = dotServer(t, cert, 1)
	up = one(t, "tls://ns.home:"+port)
	for i := range 3 {
		if _, err := s.exchange(context.Background(), q, up, 0); err != nil {
			t.Fatalf("запрос %d: %v", i, err)
		}
	}
	if conns.Load() != 3 {
		t.Fatalf("соединений %d", conns.Load())
	}
}

// Чужой, просроченный и ещё не действующий сертификат и чужое имя — запрос до сервера не доходит.
func TestCertificateChecks(t *testing.T) {
	now := time.Now()
	good, pool := testCert(t, "ns.home", now.Add(-time.Hour), now.Add(time.Hour))
	expired, poolE := testCert(t, "ns.home", now.Add(-2*time.Hour), now.Add(-time.Hour))
	future, poolF := testCert(t, "ns.home", now.Add(time.Hour), now.Add(2*time.Hour))
	other, poolO := testCert(t, "evil.example", now.Add(-time.Hour), now.Add(time.Hour))
	fp := func(c tls.Certificate) string { x := sha256.Sum256(c.Certificate[0]); return hex.EncodeToString(x[:]) }
	for name, c := range map[string]struct {
		cert tls.Certificate
		pool *x509.CertPool
		pin  string
		want string // "" — принят
	}{
		"верный":           {good, pool, "", ""},
		"недоверенный":     {good, x509.NewCertPool(), "", "недоверенным центром"},
		"просрочен":        {expired, poolE, "", "срок сертификата истёк"},
		"ещё не действует": {future, poolF, "", "ещё не действует"},
		"чужое имя":        {other, poolO, "", "другое имя"},
		"свой отпечаток":   {good, x509.NewCertPool(), fp(good), ""},
		"чужой отпечаток":  {good, pool, fp(other), "не совпадает с отпечатком"},
	} {
		for _, scheme := range []string{"tls", "https"} {
			port, _, queries := dotServer(t, c.cert, 0)
			s := hostsServer(t, c.pool, store.DNSHost{Name: "ns.home", IPs: "127.0.0.1"})
			up := one(t, scheme+"://ns.home:"+port)
			up.Pin = c.pin
			q, _ := dnswire.Query(7, "a.example", dnswire.TypeA)
			_, err := s.exchange(context.Background(), q, up, 0)
			if c.want == "" {
				if v, ok := s.secure.certs.Load(up.String()); !ok || v.(certInfo).issuer != "Test CA" || (scheme == "tls" && err != nil) {
					t.Errorf("%s %s: %v", name, scheme, err)
				}
				continue
			}
			if err == nil || !strings.Contains(explain(err), c.want) {
				t.Errorf("%s %s: %v", name, scheme, err)
			}
			if queries.Load() != 0 {
				t.Errorf("%s %s: запрос ушёл на непроверенный сервер", name, scheme)
			}
			if name == "недоверенный" && fingerprint(err) != fp(good) {
				t.Errorf("отпечаток для сверки: %q", fingerprint(err))
			}
		}
	}
}

func TestStaticAndLocal(t *testing.T) {
	s := hostsServer(t, nil, store.DNSHost{Name: "nas.home", IPs: "192.168.88.20, fd00::20"}, store.DNSHost{Name: "video.youtube.com", IPs: "203.0.113.77"})
	_ = s.Store.Update(func(st *store.State) error { st.Policy.LocalNames = "lan, home.arpa"; return nil })
	s.Router = func() netip.Addr { return netip.MustParseAddr("192.168.253.1") }
	var asked []string
	s.Exchange = func(_ context.Context, q []byte, up Upstream, mark int) ([]byte, error) {
		n, _, _, _ := dnswire.Question(q)
		asked = append(asked, n+"@"+up.Addr)
		return reply(q, "192.0.2.1"), nil
	}
	ask := func(name string, typ uint16, self bool) []dnswire.Answer {
		q, _ := dnswire.Query(9, name, typ)
		r := s.handle(context.Background(), q, self)
		if dnswire.ID(r) != 9 || dnswire.Rcode(r) != 0 {
			t.Fatalf("%s: %x", name, r)
		}
		return dnswire.Answers(r)
	}
	if a := ask("NAS.home", dnswire.TypeA, false); len(a) != 1 || a[0].Addr.String() != "192.168.88.20" {
		t.Fatalf("A: %v", a)
	}
	if a := ask("nas.home", dnswire.TypeAAAA, false); len(a) != 1 || a[0].Addr.String() != "fd00::20" {
		t.Fatalf("AAAA: %v", a)
	}
	if a := ask("nas.home", 65, false); len(a) != 0 || len(asked) != 0 {
		t.Fatalf("статическое имя никого не спрашивает: %v %v", a, asked)
	}
	ask("video.youtube.com", dnswire.TypeA, false)
	ask("printer.lan", dnswire.TypeA, false)
	ask("20.88.168.192.in-addr.arpa", 12, false)
	ask("8.8.8.8.in-addr.arpa", 12, false)
	ask("planet", dnswire.TypeA, false)
	// сам контейнер: и для имени из правила — сервер «мимо VPN»
	ask("vpn.youtube.com", dnswire.TypeA, true)
	want := "printer.lan@192.168.253.1:53 20.88.168.192.in-addr.arpa@192.168.253.1:53 8.8.8.8.in-addr.arpa@192.168.253.1:53 planet@192.168.253.1:53 vpn.youtube.com@192.168.253.1:53"
	if strings.Join(asked, " ") != want {
		t.Fatalf("%v", asked)
	}
}

func TestSlowServerGoesLast(t *testing.T) {
	s, _, _ := setup(t, "PROXY youtube.com\n")
	var asked []string
	s.Exchange = func(_ context.Context, q []byte, up Upstream, _ int) ([]byte, error) {
		asked = append(asked, up.Addr)
		if up.Addr == "10.0.0.53:53" {
			return nil, context.DeadlineExceeded
		}
		return reply(q, "203.0.113.1"), nil
	}
	for range 2 {
		q, _ := dnswire.Query(1, "youtube.com", dnswire.TypeA)
		s.Handle(context.Background(), q)
	}
	if strings.Join(asked, " ") != "10.0.0.53:53 10.0.0.54:53 10.0.0.54:53" {
		t.Fatalf("второй запрос не ждёт молчащий сервер: %v", asked)
	}
	st := s.Status("10.0.0.53, 10.0.0.54")
	if len(st) != 2 || st[0].OK || st[0].Error != "не ответил вовремя" || !st[1].OK {
		t.Fatalf("%+v", st)
	}
}

func TestCheckServers(t *testing.T) {
	now := time.Now()
	cert, pool := testCert(t, "ns.home", now.Add(-time.Hour), now.Add(time.Hour))
	port, _, _ := dotServer(t, cert, 0)
	s, _, ft := setup(t, "")
	s.TLSConfig = &tls.Config{RootCAs: pool}
	hosts := []store.DNSHost{{Name: "ns.home", IPs: "127.0.0.1"}}
	res, err := s.Check(context.Background(), false, "tls://ns.home:"+port+", tls://ns.home:1", hosts)
	if err != nil || len(res) != 2 || !res[0].OK || res[0].CertUntil == nil || res[0].Issuer != "Test CA" || res[1].OK || res[1].Error != "соединение отклонено" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := s.Check(context.Background(), false, "tls://ns.home", nil); err == nil || !strings.Contains(err.Error(), "статическую запись") {
		t.Fatalf("без адреса проверять нечего: %v", err)
	}
	ft.primary = ""
	if _, err := s.Check(context.Background(), true, "1.1.1.1", nil); err == nil {
		t.Fatal("без VPN путь «через VPN» не проверить")
	}
}

func TestNormalizeHosts(t *testing.T) {
	h, err := NormalizeHosts([]store.DNSHost{{Name: " NAS.Home. ", IPs: "192.168.88.20 192.168.88.21"}})
	if err != nil || h[0] != (store.DNSHost{Name: "nas.home", IPs: "192.168.88.20, 192.168.88.21"}) {
		t.Fatalf("%v %v", h, err)
	}
	for _, bad := range [][]store.DNSHost{{{Name: "", IPs: "1.1.1.1"}}, {{Name: "a b", IPs: "1.1.1.1"}}, {{Name: "a", IPs: ""}}, {{Name: "a", IPs: "x"}}, {{Name: "a", IPs: "1.1.1.1"}, {Name: "A.", IPs: "1.1.1.2"}}} {
		if _, err := NormalizeHosts(bad); err == nil {
			t.Errorf("%v принято", bad)
		}
	}
	if l, err := NormalizeLocal(".lan, *.Home.arpa"); err != nil || l != "lan, home.arpa" {
		t.Fatalf("%q %v", l, err)
	}
}

// Адреса для правил: шифрованные серверы «мимо VPN»; без шифрования имена PROXY — только через VPN.
func TestLookupPath(t *testing.T) {
	s, _, ft := setup(t, "PROXY youtube.com\n")
	var asked []string
	s.Exchange = func(_ context.Context, q []byte, up Upstream, mark int) ([]byte, error) {
		asked = append(asked, fmt.Sprintf("%s/%t", up.String(), mark != 0))
		return reply(q, "203.0.113.1"), nil
	}
	look := func(proxy bool) error {
		a, err := s.Lookup(context.Background(), "youtube.com", proxy)
		if err == nil && len(a) != 1 {
			t.Fatalf("%v", a)
		}
		return err
	}
	_, _ = look(true), look(false)
	ft.primary = ""
	if look(true) == nil {
		t.Fatal("VPN нет, а DNS мимо VPN открытый: спрашивать нельзя")
	}
	_ = s.Store.Update(func(st *store.State) error { st.Policy.DirectDNS = "https://dns.google/dns-query"; return nil })
	if err := look(true); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(asked, " "); got != "10.0.0.53:53/true 192.168.253.1:53/false https://dns.google/dns-query/false" {
		t.Fatal(got)
	}
}
