package bgpfeed

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"awg31/internal/ros"
	"awg31/internal/store"
)

func pfx(s string) []netip.Prefix {
	var out []netip.Prefix
	for _, f := range strings.Fields(s) {
		out = append(out, netip.MustParsePrefix(f))
	}
	return out
}

func text(l []netip.Prefix) string {
	var out []string
	for _, p := range l {
		out = append(out, p.String())
	}
	return strings.Join(out, " ")
}

func TestAggregateAndExclude(t *testing.T) {
	if got := text(Aggregate(pfx("1.0.0.0/25 1.0.0.128/25 1.0.1.0/24 1.0.0.7/32 2.0.0.0/24 2.0.1.0/24 2.0.2.0/24 9.9.9.9/32"))); got != "1.0.0.0/23 2.0.0.0/23 2.0.2.0/24 9.9.9.9/32" {
		t.Fatal(got)
	}
	if got := text(exclude(pfx("5.5.5.0/30 7.7.7.7/32 8.0.0.0/24"), []netip.Addr{netip.MustParseAddr("5.5.5.1"), netip.MustParseAddr("7.7.7.7")})); got != "5.5.5.0/32 5.5.5.2/31 8.0.0.0/24" {
		t.Fatal(got)
	}
	for _, bad := range pfx("0.0.0.0/0 0.0.0.0/1 128.0.0.0/1 10.1.0.0/16 192.168.1.1/32 172.0.0.0/8 100.64.0.1/32 224.0.0.5/32 127.0.0.1/32 8.0.0.0/6") {
		if acceptable(bad) {
			t.Errorf("%s принят", bad)
		}
	}
	if !acceptable(netip.MustParsePrefix("8.8.8.0/24")) {
		t.Fatal("обычная сеть")
	}
}

// server — BGP-сервер для тестов: на каждое соединение отдаёт updates.
type server struct {
	t       *testing.T
	ln      net.Listener
	as      uint32
	mu      sync.Mutex
	updates [][]byte
	conns   atomic.Int32
	last    net.Conn
}

func newServer(t *testing.T, as uint32, updates ...[]byte) *server {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, ln: ln, as: as, updates: updates}
	t.Cleanup(func() { ln.Close(); s.drop() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.conns.Add(1)
			go s.serve(c)
		}
	}()
	return s
}

func (s *server) drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last != nil {
		s.last.Close()
	}
}

func (s *server) serve(c net.Conn) {
	if typ, _, err := ros.ReadMessage(c); err != nil || typ != 1 {
		c.Close()
		return
	}
	_, _ = c.Write(ros.BuildOpen(s.as, 240, netip.MustParseAddr("1.2.3.4")))
	_, _ = c.Write(keepalive)
	s.mu.Lock()
	s.last = c
	for _, u := range s.updates {
		_, _ = c.Write(u)
	}
	s.mu.Unlock()
	for {
		if _, _, err := ros.ReadMessage(c); err != nil {
			return
		}
	}
}

func (s *server) send(u []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.last.Write(u)
}

// update собирает UPDATE с метками comm («65432-100»).
func update(gone, nets string, comm ...uint32) []byte {
	enc := func(l []netip.Prefix) (b []byte) {
		for _, p := range l {
			a := p.Addr().As4()
			b = append(append(b, byte(p.Bits())), a[:(p.Bits()+7)/8]...)
		}
		return b
	}
	w, n := enc(pfx(gone)), enc(pfx(nets))
	var attrs []byte
	if nets != "" {
		attrs = []byte{0x40, 1, 1, 0, 0x40, 3, 4, 1, 2, 3, 4, 0xC0, 8, byte(4 * len(comm))}
		for _, c := range comm {
			attrs = binary.BigEndian.AppendUint32(attrs, c)
		}
	}
	body := binary.BigEndian.AppendUint16(nil, uint16(len(w)))
	body = append(body, w...)
	body = binary.BigEndian.AppendUint16(body, uint16(len(attrs)))
	body = append(append(body, attrs...), n...)
	m := append([]byte(nil), keepalive[:16]...)
	m = binary.BigEndian.AppendUint16(m, uint16(19+len(body)))
	return append(append(m, 2), body...)
}

const as = 65432

func comm(v uint16) uint32 { return as<<16 | uint32(v) }

func fast(t *testing.T) {
	old := tune
	tune = tuning{quiet: 20 * time.Millisecond, idle: 150 * time.Millisecond, tick: 5 * time.Millisecond, saveEvery: 0, backoff: 20 * time.Millisecond, backoffMax: 50 * time.Millisecond}
	t.Cleanup(func() { tune = old })
}

func manager(t *testing.T, dir string, s *server, edit func(*store.BGPFeed)) (*Manager, func()) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := Normalize(store.BGPFeed{ID: "test", Name: "Test", Addr: "192.0.2.1", RemoteAS: as, LocalAS: 64999, Via: ViaDirect})
	if edit != nil {
		edit(&f)
	}
	if err := Validate([]store.BGPFeed{f}); err != nil {
		t.Fatal(err)
	}
	_ = st.Update(func(x *store.State) error { x.BGPFeeds = []store.BGPFeed{f}; return nil })
	m := &Manager{Store: st, Dir: dir, Dial: func(ctx context.Context, vpn bool, _ string, _ func(int) error) (net.Conn, error) {
		if vpn {
			return nil, ErrNoVPN
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", s.ln.Addr().String())
	}}
	m.LoadSaved()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return m, stop
}

func nets(m *Manager, tag string) string {
	v := m.IPs("test:" + tag)
	if v == nil {
		return "—"
	}
	return text(v.Prefixes)
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 600; i++ {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("не дождались: " + what)
}

func TestReceiveUpdateReconnect(t *testing.T) {
	fast(t)
	dir := t.TempDir()
	eor := update("", "")
	s := newServer(t, as, update("", "203.0.113.0/25 203.0.113.128/25 10.0.0.0/8 0.0.0.0/0", comm(100)), update("", "198.51.100.7/32", comm(100), comm(500)), eor)
	m, stop := manager(t, dir, s, nil)
	wait(t, "список", func() bool { return nets(m, "all") == "198.51.100.7/32 203.0.113.0/24" })
	if nets(m, "65432-500") != "198.51.100.7/32" || nets(m, "65432-200") != "—" {
		t.Fatalf("метки: %s / %s", nets(m, "65432-500"), nets(m, "65432-200"))
	}
	st := m.Status()[0]
	if st.State != "established" || st.Routes != 3 || st.Refused != 2 || st.Via != ViaDirect || len(st.Lists) != 3 || st.Lists[0] != (ListInfo{"all", 3}) {
		t.Fatalf("%+v", st)
	}
	if got := strings.Join(m.Tags(), " "); got != "test:all test:65432-100 test:65432-500" {
		t.Fatal(got)
	}
	// отзыв и новая сеть
	s.send(update("198.51.100.7/32", "192.0.2.128/25", comm(500)))
	wait(t, "обновление", func() bool { return nets(m, "65432-500") == "192.0.2.128/25" })
	// адрес сервера VPN из списка вырезается
	m.setExclude([]netip.Addr{netip.MustParseAddr("192.0.2.129")})
	if got := nets(m, "65432-500"); strings.Contains(got, "192.0.2.128/25") || !strings.Contains(got, "192.0.2.128/32") {
		t.Fatal(got)
	}
	m.setExclude(nil)
	// обрыв: пока сервер молчит, работает прежний список; соединение восстанавливается само
	s.mu.Lock()
	s.updates = nil
	s.mu.Unlock()
	n := s.conns.Load()
	s.drop()
	wait(t, "повторное соединение", func() bool { return s.conns.Load() > n && m.Status()[0].State == "established" })
	time.Sleep(50 * time.Millisecond)
	if nets(m, "65432-500") != "192.0.2.128/25" {
		t.Fatal("прежний список пропал")
	}
	s.send(eor)
	wait(t, "пустой ответ", func() bool { return strings.Contains(m.Status()[0].LastError, "ни одной сети") })
	if nets(m, "all") == "—" {
		t.Fatal("пустая таблица не стирает рабочую")
	}
	stop()
	if _, err := os.Stat(m.path("test")); err != nil {
		t.Fatal(err)
	}
	// после перезапуска список доступен до соединения
	st2 := m.Store
	again := &Manager{Store: st2, Dir: dir}
	again.LoadSaved()
	if got := nets(again, "all"); got != "192.0.2.128/25 203.0.113.0/24" {
		t.Fatal(got)
	}
	_ = st2.Update(func(x *store.State) error { x.BGPFeeds = nil; return nil })
	again.LoadSaved()
	if _, err := os.Stat(m.path("test")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("файл удалённого сервера остался")
	}
}

func TestLimitAutoAndErrors(t *testing.T) {
	fast(t)
	s := newServer(t, as, update("", "203.0.113.1/32 203.0.113.3/32 203.0.113.5/32", comm(100)))
	// сервер не присылает End-of-RIB; путь auto: через VPN не вышло — напрямую
	m, _ := manager(t, "", s, func(f *store.BGPFeed) { f.Limit, f.Via = 2, ViaAuto })
	wait(t, "список без End-of-RIB", func() bool { return nets(m, "all") == "203.0.113.1/32 203.0.113.3/32" })
	if st := m.Status()[0]; st.Dropped != 1 || st.Via != ViaDirect {
		t.Fatalf("%+v", st)
	}
	f := m.Store.Snapshot().BGPFeeds[0]
	if via, err := m.Check(context.Background(), f); err != nil || via != ViaDirect {
		t.Fatal(via, err)
	}
	f.Via = ViaVPN
	if _, err := m.Check(context.Background(), f); err == nil || err.Error() != "VPN не подключён" {
		t.Fatal(err)
	}
	f.Via, f.RemoteAS = ViaDirect, 65000
	if _, err := m.Check(context.Background(), f); err == nil || !strings.Contains(err.Error(), "AS 65432") {
		t.Fatal(err)
	}
}

func TestValidateFeeds(t *testing.T) {
	ok := Normalize(store.BGPFeed{ID: "a", Addr: "192.0.2.1:179", RemoteAS: 1, LocalAS: 2})
	if ok.Addr != "192.0.2.1" || ok.Via != ViaVPN || ok.Limit != DefaultLimit || ok.RouterID == "" || Validate([]store.BGPFeed{ok}) != nil {
		t.Fatalf("%+v %v", ok, Validate([]store.BGPFeed{ok}))
	}
	for _, edit := range []func(*store.BGPFeed){
		func(f *store.BGPFeed) { f.ID = "A b" }, func(f *store.BGPFeed) { f.Addr = "127.0.0.1" }, func(f *store.BGPFeed) { f.Addr = "x" },
		func(f *store.BGPFeed) { f.LocalAS = 1 }, func(f *store.BGPFeed) { f.RemoteAS = 0 }, func(f *store.BGPFeed) { f.Via = "x" },
		func(f *store.BGPFeed) { f.Limit = MaxLimit + 1 }, func(f *store.BGPFeed) { f.Pass = strings.Repeat("x", 81) },
	} {
		f := ok
		edit(&f)
		if Validate([]store.BGPFeed{f}) == nil {
			t.Errorf("принято: %+v", f)
		}
	}
	if Validate([]store.BGPFeed{ok, ok}) == nil {
		t.Error("повтор имени")
	}
	for _, p := range Presets {
		if Validate([]store.BGPFeed{Normalize(store.BGPFeed{ID: p.ID, Name: p.Name, Addr: p.Addr, RemoteAS: p.RemoteAS, LocalAS: 64999})}) != nil {
			t.Error(p.ID)
		}
	}
}
