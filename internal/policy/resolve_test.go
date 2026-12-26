package policy

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"awg31/internal/store"
)

type fakeDNS struct {
	mu    sync.Mutex
	addr  map[string]string
	asked map[string]bool // имя -> через VPN
	fail  bool
}

func (f *fakeDNS) look(_ context.Context, n string, proxy bool) ([]netip.Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.asked == nil {
		f.asked = map[string]bool{}
	}
	f.asked[n] = proxy
	if f.fail {
		return nil, errors.New("нет ответа")
	}
	var out []netip.Addr
	for _, a := range strings.Fields(f.addr[n]) {
		out = append(out, netip.MustParseAddr(a))
	}
	return out, nil
}

func resolveEngine(t *testing.T, def, rules string) *Engine {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{Store: st}
	setRules(t, e, def, rules)
	return e
}

func setRules(t *testing.T, e *Engine, def, rules string) {
	t.Helper()
	p := store.DefaultPolicy()
	p.Enabled, p.DefaultAction, p.Rules = true, def, rules
	if err := e.Store.Update(func(s *store.State) error { s.Policy = &p; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := e.Reload(); err != nil {
		t.Fatal(err)
	}
}

func exported(e *Engine) string {
	var out []string
	for _, l := range e.Export(0, 0).Learned {
		out = append(out, l.Addr.String())
	}
	return strings.Join(out, " ")
}

func TestResolveFillsList(t *testing.T) {
	d := &fakeDNS{addr: map[string]string{"site.com": "203.0.113.1", "www.site.com": "203.0.113.2 192.168.1.5", "a.b.org": "203.0.113.3", "ru.example": "203.0.113.4", "ads.example": "203.0.113.5", "pc.example": "203.0.113.6"}}
	e := resolveEngine(t, "direct", "PROXY site.com\nPROXY full:a.b.org\nDIRECT ru.example\nDROP ads.example\nPROXY pc.example src=192.168.88.10\n")
	if !e.resolvePass(context.Background(), d.look) {
		t.Fatal("проход удался")
	}
	if got := exported(e); got != "203.0.113.1 203.0.113.2 203.0.113.3 203.0.113.6" {
		t.Fatalf("в списке роутера: %s", got)
	}
	if _, ok := d.asked["www.a.b.org"]; ok || d.asked["ads.example"] {
		t.Fatalf("лишние запросы: %v", d.asked)
	}
	if _, ok := d.asked["ru.example"]; ok {
		t.Fatal("DIRECT не нужен, когда остальное и так идёт напрямую")
	}
	if s := e.Stats().Resolve; !s.On || s.Names != 3 || s.Addrs != 3 {
		t.Fatalf("%+v", s)
	}
	// короткий TTL ответа клиенту не сокращает срок, а правило удалили — адреса забыты сразу
	e.Learn(Proxy, "", "domain:site.com", []netip.Addr{netip.MustParseAddr("203.0.113.1")}, time.Minute)
	if l := e.learned[netip.MustParseAddr("203.0.113.1")]; time.Until(l.expires) < 23*time.Hour {
		t.Fatalf("срок: %v", time.Until(l.expires))
	}
	setRules(t, e, "direct", "PROXY full:a.b.org\n")
	if got := exported(e); got != "203.0.113.3" {
		t.Fatalf("после удаления правила: %s", got)
	}
	setRules(t, e, "direct", "DIRECT full:a.b.org\n")
	if got := exported(e); got != "" || e.selfCount != 0 {
		t.Fatalf("действие сменилось: %s, счётчик %d", got, e.selfCount)
	}
	setRules(t, e, "proxy", "DIRECT ru.example\n")
	e.resolvePass(context.Background(), d.look)
	if a, _, _ := e.MatchIP(netip.MustParseAddr("203.0.113.4")); a != Direct {
		t.Fatal("DIRECT узнаётся, когда остальное идёт в VPN")
	}
}

// Адрес, который клиент получил для другого правила, контейнер не отбирает.
func TestResolveKeepsClientAnswer(t *testing.T) {
	d := &fakeDNS{addr: map[string]string{"site.com": "203.0.113.1"}}
	e := resolveEngine(t, "proxy", "PROXY site.com\nDIRECT home.org\n")
	e.Learn(Direct, "", "domain:home.org", []netip.Addr{netip.MustParseAddr("203.0.113.1")}, time.Hour)
	e.resolvePass(context.Background(), d.look)
	if a, _, _ := e.MatchIP(netip.MustParseAddr("203.0.113.1")); a != Direct {
		t.Fatal("общий адрес остался за правилом из запроса клиента")
	}
}

func TestResolveLimitIsShared(t *testing.T) {
	var b strings.Builder
	for i := range 30 {
		fmt.Fprintf(&b, "PROXY d%02d.example\n", i)
	}
	e := resolveEngine(t, "direct", b.String())
	if n, s := e.resolveNames(10); len(n) != 10 || s != 20 {
		t.Fatalf("%d, пропущено %d", len(n), s)
	}
}

func TestResolveNoDNS(t *testing.T) {
	d := &fakeDNS{fail: true}
	var b strings.Builder
	for i := range 200 {
		fmt.Fprintf(&b, "PROXY d%03d.example\n", i)
	}
	e := resolveEngine(t, "direct", b.String())
	if e.resolvePass(context.Background(), d.look) || e.Stats().Resolve.Error == "" {
		t.Fatal("DNS не отвечал")
	}
	if n := len(d.asked); n > resolveFails+2*resolveJobs {
		t.Fatalf("после %d неудач проход прерывается, спрошено %d", resolveFails, n)
	}
}

func TestRunResolve(t *testing.T) {
	d := &fakeDNS{addr: map[string]string{"site.com": "203.0.113.1", "new.org": "203.0.113.9"}}
	e := resolveEngine(t, "direct", "PROXY site.com\n")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.RunResolve(ctx, d.look, func() bool { return true }); close(done) }()
	select {
	case <-e.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("первый проход не закончился")
	}
	setRules(t, e, "direct", "PROXY site.com\nPROXY new.org\n") // смена правил — новый проход сразу
	for i := 0; exported(e) != "203.0.113.1 203.0.113.9"; i++ {
		if i > 200 {
			t.Fatalf("новое правило не подхвачено: %s", exported(e))
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestCoverAndClientDNS(t *testing.T) {
	e, _, _, _ := env(t, "PROXY geosite:youtube\n", "direct")
	e.resolveNames(1)
	if c := e.Cover()["geosite:youtube"]; c.Names != 0 {
		t.Fatal("ключ — тег без вида")
	}
	if c := e.Cover()["youtube"]; c.Names != 2 || c.Taken != 1 || c.Hard {
		t.Fatalf("%+v", c)
	}
	now := time.Now()
	e.Now = func() time.Time { return now }
	for range 29 {
		e.Note(Proxy)
	}
	if e.Stats().ClientDNS {
		t.Fatal("несколько запросов — это проба, а не DNS дома")
	}
	e.Note(Proxy)
	if !e.Stats().ClientDNS {
		t.Fatal("DNS устройств идёт через контейнер")
	}
	now = now.Add(31 * time.Minute)
	if e.Stats().ClientDNS {
		t.Fatal("запросов давно нет")
	}
}
