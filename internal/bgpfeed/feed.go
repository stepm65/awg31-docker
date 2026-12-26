package bgpfeed

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"awg31/internal/geo"
	"awg31/internal/ros"
	"awg31/internal/store"
)

const holdTime = 240 // так советуют публичные серверы: сеанс переживает короткие обрывы

// Времена работы; в тестах короче.
type tuning struct {
	quiet, idle, tick, saveEvery time.Duration
	backoff, backoffMax          time.Duration
}

var tune = tuning{
	quiet: 5 * time.Second, idle: 20 * time.Second, tick: time.Second, saveEvery: 30 * time.Minute,
	backoff: 10 * time.Second, backoffMax: 5 * time.Minute,
}

// Dialer соединяется с сервером: vpn — через туннель. control настраивает сокет до соединения.
type Dialer func(ctx context.Context, vpn bool, addr string, control func(fd int) error) (net.Conn, error)

// ListInfo — список сервера: метка и число сетей.
type ListInfo struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// Status — состояние сервера для консоли.
type Status struct {
	ID        string     `json:"id"`
	State     string     `json:"state"` // idle | connecting | established | error
	Via       string     `json:"via,omitempty"`
	Routes    int        `json:"routes"`
	Dropped   int        `json:"dropped"` // не вошло в предел
	Refused   int        `json:"refused"` // частные, служебные, маршрут по умолчанию
	Lists     []ListInfo `json:"lists"`
	Since     *time.Time `json:"since,omitempty"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	LastError string     `json:"last_error,omitempty"`
}

// table — сети и номер набора меток каждой; наборов мало, поэтому они хранятся отдельно.
type table struct {
	nets map[netip.Prefix]uint32
	sets []string // «65432-100 65432-500»
	idx  map[string]uint32
}

func newTable() *table {
	return &table{nets: map[netip.Prefix]uint32{}, sets: []string{""}, idx: map[string]uint32{"": 0}}
}

func (t *table) set(tags string) uint32 {
	if i, ok := t.idx[tags]; ok {
		return i
	}
	i := uint32(len(t.sets))
	t.sets, t.idx[tags] = append(t.sets, tags), i
	return i
}

func (t *table) clone() *table {
	c := &table{nets: make(map[netip.Prefix]uint32, len(t.nets)), sets: append([]string(nil), t.sets...), idx: t.idx}
	for p, s := range t.nets {
		c.nets[p] = s
	}
	return c
}

func (t *table) sum() uint64 {
	var x uint64
	for p, s := range t.nets {
		h := fnv.New64a()
		_, _ = io.WriteString(h, p.String()+" "+t.sets[s])
		x ^= h.Sum64()
	}
	return x
}

// feed — один сервер.
type feed struct {
	cfg    store.BGPFeed
	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	st     Status
	pub    *table // то, чем пользуются правила
	hash   uint64
	saved  uint64
	saveAt time.Time
	cache  map[string]*geo.IP // собранные списки; сбрасываются с новой таблицей
}

// Manager держит соединения с серверами.
type Manager struct {
	Store    *store.Store
	Dir      string // где лежат последние списки
	Dial     Dialer
	Logf     func(format string, args ...any)
	OnChange func()                                 // список изменился
	Exclude  func(ctx context.Context) []netip.Addr // адреса серверов VPN

	mu      sync.Mutex
	feeds   map[string]*feed
	exclude []netip.Addr
	wake    chan struct{}
	once    sync.Once
}

func (m *Manager) init() {
	m.once.Do(func() { m.feeds, m.wake = map[string]*feed{}, make(chan struct{}, 1) })
}

func (m *Manager) logf(f string, a ...any) {
	if m.Logf != nil {
		m.Logf(f, a...)
	}
}

// Wake просит перечитать настройки.
func (m *Manager) Wake() {
	m.init()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// LoadSaved читает сохранённые списки: правила работают сразу после старта, до соединения.
func (m *Manager) LoadSaved() {
	m.init()
	m.apply(nil)
}

// Run держит соединения до отмены ctx.
func (m *Manager) Run(ctx context.Context) {
	m.init()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if m.Exclude != nil {
			m.setExclude(m.Exclude(ctx))
		}
		m.apply(ctx)
		select {
		case <-ctx.Done():
			m.mu.Lock()
			list := make([]*feed, 0, len(m.feeds))
			for _, f := range m.feeds {
				list = append(list, f)
			}
			m.mu.Unlock()
			for _, f := range list {
				f.stop()
				m.save(f, true)
			}
			return
		case <-m.wake:
		case <-t.C:
		}
	}
}

func (m *Manager) setExclude(a []netip.Addr) {
	sort.Slice(a, func(i, j int) bool { return a[i].Less(a[j]) })
	m.mu.Lock()
	same := len(a) == len(m.exclude)
	for i := 0; same && i < len(a); i++ {
		same = a[i] == m.exclude[i]
	}
	m.exclude = a
	feeds := m.feeds
	if !same {
		for _, f := range feeds {
			f.mu.Lock()
			f.cache = nil
			f.mu.Unlock()
		}
	}
	m.mu.Unlock()
	if !same && len(feeds) > 0 && m.OnChange != nil {
		m.OnChange()
	}
}

// apply приводит соединения к настройкам; ctx == nil — только загрузить сохранённое.
func (m *Manager) apply(ctx context.Context) {
	want := map[string]store.BGPFeed{}
	for _, c := range m.Store.Snapshot().BGPFeeds {
		want[c.ID] = c
	}
	var stop []*feed
	m.mu.Lock()
	for id, f := range m.feeds {
		if c, ok := want[id]; !ok || c != f.cfg {
			stop = append(stop, f)
			if !ok {
				delete(m.feeds, id)
				_ = os.Remove(m.path(id))
			}
		}
	}
	m.mu.Unlock()
	for _, f := range stop {
		f.stop()
	}
	for id, c := range want {
		m.mu.Lock()
		f := m.feeds[id]
		if f == nil {
			f = &feed{pub: newTable(), st: Status{ID: id, State: "idle"}}
			m.feeds[id] = f
			m.load(id, f)
		}
		start := ctx != nil && f.cancel == nil && !c.Off
		f.cfg = c
		if start {
			var fctx context.Context
			fctx, f.cancel = context.WithCancel(ctx)
			f.done = make(chan struct{})
			go m.run(fctx, f, c)
		} else if c.Off {
			f.status(func(s *Status) { s.State, s.LastError, s.Since = "idle", "", nil })
		}
		m.mu.Unlock()
	}
	if len(stop) > 0 && m.OnChange != nil {
		m.OnChange()
	}
}

func (f *feed) stop() {
	if f.cancel != nil {
		f.cancel()
		<-f.done
		f.cancel = nil
	}
}

func (f *feed) status(fn func(*Status)) {
	f.mu.Lock()
	fn(&f.st)
	f.mu.Unlock()
}

// Status — состояние всех серверов по порядку настроек.
func (m *Manager) Status() []Status {
	m.init()
	out := []Status{}
	for _, c := range m.Store.Snapshot().BGPFeeds {
		m.mu.Lock()
		f := m.feeds[c.ID]
		m.mu.Unlock()
		if f == nil {
			out = append(out, Status{ID: c.ID, State: "idle", Lists: []ListInfo{}})
			continue
		}
		f.mu.Lock()
		s := f.st
		s.Lists = append([]ListInfo{}, f.st.Lists...)
		f.mu.Unlock()
		out = append(out, s)
	}
	return out
}

// Tags — имена списков всех серверов: «сервер:список».
func (m *Manager) Tags() []string {
	var out []string
	for _, s := range m.Status() {
		for _, l := range s.Lists {
			out = append(out, s.ID+":"+l.Tag)
		}
	}
	return out
}

// IPs — сети списка «сервер:список»; nil — такого нет.
func (m *Manager) IPs(cat string) *geo.IP {
	m.init()
	id, tag, _ := strings.Cut(cat, ":")
	m.mu.Lock()
	f, skip := m.feeds[id], m.exclude
	m.mu.Unlock()
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.cache[tag]; ok {
		return v
	}
	match := make([]bool, len(f.pub.sets))
	for i, s := range f.pub.sets {
		match[i] = tag == All || hasTag(s, tag)
	}
	var nets []netip.Prefix
	for p, s := range f.pub.nets {
		if match[s] {
			nets = append(nets, p)
		}
	}
	var v *geo.IP
	if len(nets) > 0 {
		v = &geo.IP{Prefixes: exclude(Aggregate(nets), skip)}
	}
	if f.cache == nil {
		f.cache = map[string]*geo.IP{}
	}
	f.cache[tag] = v
	return v
}

func hasTag(set, tag string) bool {
	for _, t := range strings.Fields(set) {
		if t == tag {
			return true
		}
	}
	return false
}

// publish делает таблицу рабочей. Возвращает false, если ничего не изменилось.
func (m *Manager) publish(f *feed, t *table) bool {
	h := t.sum()
	f.mu.Lock()
	if h == f.hash && len(t.nets) == len(f.pub.nets) {
		f.mu.Unlock()
		return false
	}
	f.pub, f.hash, f.cache = t.clone(), h, nil
	now := time.Now()
	f.st.Routes, f.st.Lists, f.st.ChangedAt = len(t.nets), lists(t), &now
	f.mu.Unlock()
	if m.OnChange != nil {
		m.OnChange()
	}
	return true
}

func lists(t *table) []ListInfo {
	per := make([]int, len(t.sets))
	for _, s := range t.nets {
		per[s]++
	}
	n := map[string]int{}
	for i, s := range t.sets {
		if per[i] > 0 {
			for _, tag := range strings.Fields(s) {
				n[tag] += per[i]
			}
		}
	}
	out := []ListInfo{}
	for tag, c := range n {
		out = append(out, ListInfo{tag, c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Tag < out[j].Tag
	})
	if len(out) > maxLists {
		out = out[:maxLists]
	}
	if len(t.nets) > 0 {
		out = append([]ListInfo{{All, len(t.nets)}}, out...)
	}
	return out
}

// --- хранение ---

func (m *Manager) path(id string) string { return filepath.Join(m.Dir, "bgp-"+id+".gz") }

// save пишет список на диск: не чаще saveEvery, чтобы не изнашивать флеш-память роутера.
func (m *Manager) save(f *feed, force bool) {
	f.mu.Lock()
	t, h := f.pub, f.hash
	if m.Dir == "" || h == f.saved || len(t.nets) == 0 || (!force && time.Since(f.saveAt) < tune.saveEvery) {
		f.mu.Unlock()
		return
	}
	f.saved, f.saveAt = h, time.Now()
	id := f.st.ID
	f.mu.Unlock()
	if err := writeTable(m.path(id), t); err != nil {
		m.logf("BGP server %s: the list is not saved: %v", id, err)
	}
}

func writeTable(path string, t *table) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".bgp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	z := gzip.NewWriter(tmp)
	w := bufio.NewWriter(z)
	for p, s := range t.nets {
		_, _ = w.WriteString(p.String() + " " + t.sets[s] + "\n")
	}
	err = errors.Join(w.Flush(), z.Close(), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (m *Manager) load(id string, f *feed) {
	if m.Dir == "" {
		return
	}
	file, err := os.Open(m.path(id))
	if err != nil {
		return
	}
	defer file.Close()
	z, err := gzip.NewReader(file)
	if err != nil {
		return
	}
	t := newTable()
	sc := bufio.NewScanner(io.LimitReader(z, 64<<20))
	for sc.Scan() && len(t.nets) < MaxLimit {
		net, tags, _ := strings.Cut(sc.Text(), " ")
		if p, err := netip.ParsePrefix(net); err == nil && acceptable(p) {
			t.nets[p.Masked()] = t.set(tags)
		}
	}
	f.pub, f.hash = t, t.sum()
	f.saved, f.saveAt = f.hash, time.Now()
	f.st.Routes, f.st.Lists = len(t.nets), lists(t)
	if fi, err := file.Stat(); err == nil && len(t.nets) > 0 {
		at := fi.ModTime()
		f.st.ChangedAt = &at
	}
}

// --- соединение ---

func (m *Manager) run(ctx context.Context, f *feed, c store.BGPFeed) {
	defer close(f.done)
	wait, fails := tune.backoff, 0
	for ctx.Err() == nil {
		vpn := c.Via != ViaDirect
		if c.Via == ViaAuto && fails%2 == 1 {
			vpn = false
		}
		f.status(func(s *Status) {
			s.State, s.Since, s.Via = "connecting", nil, map[bool]string{true: ViaVPN, false: ViaDirect}[vpn]
		})
		start := time.Now()
		err := m.session(ctx, f, c, vpn)
		if ctx.Err() != nil {
			break
		}
		text := explain(err)
		f.status(func(s *Status) { s.State, s.LastError, s.Since = "error", text, nil })
		m.logf("BGP server %s: %s", c.ID, text)
		m.save(f, false)
		if time.Since(start) > time.Minute {
			wait, fails = tune.backoff, 0
		} else {
			fails++
		}
		pause := wait
		if c.Via == ViaAuto && vpn && fails == 1 {
			pause = time.Second // сразу пробуем напрямую
		} else {
			wait = min(wait*2, tune.backoffMax)
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	f.status(func(s *Status) { s.State, s.Since = "idle", nil })
}

// open соединяется и обменивается OPEN: общая часть работы и проверки из консоли.
func (m *Manager) open(ctx context.Context, c store.BGPFeed, vpn bool) (net.Conn, ros.PeerOpen, error) {
	var peer ros.PeerOpen
	ap, err := ParseAddr(c.Addr)
	if err != nil {
		return nil, peer, err
	}
	var control func(int) error
	if c.Pass != "" {
		control = func(fd int) error { return setMD5(fd, ap.Addr(), c.Pass) }
	}
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := m.Dial(dctx, vpn, ap.String(), control)
	if err != nil {
		return nil, peer, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	fail := func(err error) (net.Conn, ros.PeerOpen, error) { conn.Close(); return nil, peer, err }
	id, _ := netip.ParseAddr(c.RouterID)
	if _, err := conn.Write(ros.BuildOpen(c.LocalAS, holdTime, id)); err != nil {
		return fail(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	typ, body, err := ros.ReadMessage(conn)
	if err != nil {
		return fail(fmt.Errorf("сервер не ответил на OPEN: %w", err))
	}
	if typ == 3 {
		return fail(refusal(body))
	}
	if typ != 1 {
		return fail(errors.New("это не BGP-сервер"))
	}
	if peer, err = ros.ParseOpen(body); err != nil {
		return fail(err)
	}
	if peer.AS != c.RemoteAS {
		return fail(fmt.Errorf("сервер представился AS %d, а указан %d", peer.AS, c.RemoteAS))
	}
	return conn, peer, nil
}

// refusal — отказ сервера (NOTIFICATION) словами.
func refusal(b []byte) error {
	if len(b) >= 2 && b[0] == 2 && b[1] == 2 {
		return errors.New("сервер не принял AS контейнера: укажите другой")
	}
	if len(b) >= 2 {
		return fmt.Errorf("сервер отказал в сеансе (код %d/%d)", b[0], b[1])
	}
	return errors.New("сервер отказал в сеансе")
}

var keepalive = []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0, 19, 4}

type message struct {
	typ  byte
	body []byte
	err  error
}

func (m *Manager) session(ctx context.Context, f *feed, c store.BGPFeed, vpn bool) error {
	conn, peer, err := m.open(ctx, c, vpn)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	hold := min(uint16(holdTime), peer.Hold)
	if _, err := conn.Write(keepalive); err != nil {
		return err
	}
	msgs, quit := make(chan message, 64), make(chan struct{})
	defer close(quit)
	go func() {
		for {
			_ = conn.SetReadDeadline(time.Time{})
			if hold > 0 {
				_ = conn.SetReadDeadline(time.Now().Add(time.Duration(hold) * time.Second))
			}
			t, b, err := ros.ReadMessage(conn)
			select {
			case msgs <- message{t, b, err}:
			case <-quit:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	every := 80 * time.Second
	if hold > 0 {
		every = time.Duration(max(hold/3, 1)) * time.Second
	}
	keep, tick := time.NewTicker(every), time.NewTicker(tune.tick)
	defer keep.Stop()
	defer tick.Stop()

	// Новая таблица копится отдельно: пока сервер её не прислал, работает прежняя.
	t, up, full, dirty, last := newTable(), time.Time{}, false, false, time.Now()
	dropped, refused := 0, 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-keep.C:
			if _, err := conn.Write(keepalive); err != nil {
				return err
			}
		case <-tick.C:
			idle := time.Since(last)
			switch {
			case up.IsZero():
			case !full && len(t.nets) > 0 && idle >= tune.idle:
				full = true // сервер не сказал, что закончил, но давно молчит
			case full && dirty && idle >= tune.quiet:
				dirty = false
				if len(t.nets) == 0 {
					f.status(func(s *Status) {
						s.LastError = "сервер не прислал ни одной сети, работает прежний список"
					})
					break
				}
				d, r := dropped, refused
				f.status(func(s *Status) { s.Dropped, s.Refused, s.LastError = d, r, "" })
				if m.publish(f, t) {
					m.logf("BGP server %s: %d networks", c.ID, len(t.nets))
				}
			}
			m.save(f, false)
		case x := <-msgs:
			if x.err != nil {
				if errors.Is(x.err, io.EOF) {
					return errors.New("сервер закрыл соединение")
				}
				return x.err
			}
			switch x.typ {
			case 3:
				return refusal(x.body)
			case 4:
				if up.IsZero() {
					up = time.Now()
					f.status(func(s *Status) { s.State, s.Since, s.LastError = "established", &up, "" })
					m.logf("BGP server %s: session established", c.ID)
				}
			case 2:
				gone, nets, attrs, err := ros.ParseUpdate(x.body)
				if err != nil {
					return err
				}
				last = time.Now()
				if len(gone)+len(nets)+len(attrs) == 0 { // End-of-RIB: таблица прислана целиком
					full, dirty = true, true
					last = last.Add(-tune.quiet)
					continue
				}
				for _, p := range gone {
					delete(t.nets, p.Masked())
				}
				if len(nets) > 0 {
					set := t.set(communities(attrs))
					for _, p := range nets {
						p = p.Masked()
						_, have := t.nets[p]
						switch {
						case !acceptable(p):
							refused++
						case !have && len(t.nets) >= c.Limit:
							dropped++
						default:
							t.nets[p] = set
						}
					}
				}
				dirty = true
			}
		}
	}
}

// communities достаёт метки из атрибутов: обычные (тип 8) и большие (тип 32), по порядку.
func communities(a []byte) string {
	var tags []string
	for len(a) >= 3 {
		flags, typ, n, off := a[0], a[1], int(a[2]), 3
		if flags&0x10 != 0 {
			if len(a) < 4 {
				break
			}
			n, off = int(binary.BigEndian.Uint16(a[2:4])), 4
		}
		if off+n > len(a) {
			break
		}
		v := a[off : off+n]
		a = a[off+n:]
		switch typ {
		case 8:
			for ; len(v) >= 4; v = v[4:] {
				tags = append(tags, strconv.Itoa(int(binary.BigEndian.Uint16(v)))+"-"+strconv.Itoa(int(binary.BigEndian.Uint16(v[2:]))))
			}
		case 32:
			for ; len(v) >= 12; v = v[12:] {
				tags = append(tags, fmt.Sprintf("%d-%d-%d", binary.BigEndian.Uint32(v), binary.BigEndian.Uint32(v[4:]), binary.BigEndian.Uint32(v[8:])))
			}
		}
		if len(tags) > 64 {
			tags = tags[:64]
		}
	}
	sort.Strings(tags)
	return strings.Join(tags, " ")
}

// Check проверяет сервер из консоли: соединение и обмен OPEN. Возвращает путь, который сработал.
func (m *Manager) Check(ctx context.Context, c store.BGPFeed) (via string, err error) {
	try := []bool{c.Via != ViaDirect}
	if c.Via == ViaAuto {
		try = []bool{true, false}
	}
	for _, vpn := range try {
		var conn net.Conn
		if conn, _, err = m.open(ctx, c, vpn); err == nil {
			_, _ = conn.Write([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0, 21, 3, 6, 2}) // Cease
			_ = conn.Close()
			return map[bool]string{true: ViaVPN, false: ViaDirect}[vpn], nil
		}
	}
	return "", errors.New(explain(err))
}

// ErrNoVPN — соединение нужно через VPN, а туннеля нет.
var ErrNoVPN = errors.New("VPN не подключён")

func explain(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, errNoMD5):
		return errNoMD5.Error()
	case errors.Is(err, syscall.ECONNREFUSED):
		return "соединение отклонено"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "нет пути до сервера"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "соединение оборвано"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "не ответил вовремя"
	}
	return err.Error()
}
