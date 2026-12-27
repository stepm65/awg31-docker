package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"awg31/internal/store"
	"awg31/internal/subfetch"
)

// Замер скорости: скачивается до speedBytes через туннель (или напрямую) тремя соединениями, но не
// дольше speedTime. Первые мгновения, пока TCP разгоняется, в расчёт не идут.
const (
	speedBytes   = 25 << 20
	speedTime    = 8 * time.Second
	speedWarm    = time.Second
	speedStreams = 3
)

// speedSource — откуда качать. URL получает число байт; у остальных файл заведомо больше доли потока.
type speedSource struct{ name, url string }

var (
	speedWorld = speedSource{"Cloudflare", "https://speed.cloudflare.com/__down?bytes=%d"}
	speedEU    = speedSource{"wtnet.de", "https://speedtest.wtnet.de/files/1000mb.rbin"}
	speedRU    = speedSource{"Yandex", "https://mirror.yandex.ru/debian/ls-lR.gz"}
	// напрямую зарубежные серверы бывают замедлены: это не скорость линии
	speedVPN    = []speedSource{speedWorld, speedEU}
	speedDirect = []speedSource{speedRU, speedWorld}
)

type speedResult struct {
	Name   string    `json:"name"` // пусто — напрямую
	Bps    float64   `json:"bps"`  // байт в секунду
	PingMs int64     `json:"ping_ms,omitempty"`
	Server string    `json:"server,omitempty"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
}

type speedState struct {
	mu      sync.Mutex
	busy    bool
	running string
	last    map[string]speedResult
	// подменяются в тестах
	vpn, direct []speedSource
	loopback    bool
}

type dialFunc func(ctx context.Context, addr string) (net.Conn, error)

func (s *Server) speedView() map[string]any {
	s.speed.mu.Lock()
	defer s.speed.mu.Unlock()
	out := []speedResult{}
	for _, r := range s.speed.last {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	v := map[string]any{"results": out, "limit": speedBytes}
	if s.speed.busy {
		v["running"] = s.speed.running
	}
	return v
}

func (s *Server) handleGetSpeed(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, http.StatusOK, s.speedView())
}

// handleSpeed измеряет один туннель; «сравнить все» — это несколько запросов подряд.
func (s *Server) handleSpeed(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in, 256) {
		return
	}
	check := func(a string) error { return subfetch.CheckAddr(a, s.speed.loopback, "проверки") }
	dial := func(ctx context.Context, addr string) (net.Conn, error) {
		d := net.Dialer{Timeout: 5 * time.Second, Control: func(_, a string, _ syscall.RawConn) error { return check(a) }}
		return d.DialContext(ctx, "tcp4", addr)
	}
	from := append(append([]speedSource{}, s.speed.direct...), speedDirect...)
	if in.Name != "" {
		if !store.ValidName(in.Name) || s.cfg.Tunnels.Table(in.Name) == 0 {
			writeErr(w, http.StatusConflict, "туннель не поднят")
			return
		}
		dial = func(ctx context.Context, addr string) (net.Conn, error) {
			return s.cfg.Tunnels.DialVia(ctx, in.Name, addr, check)
		}
		from = append(append([]speedSource{}, s.speed.vpn...), speedVPN...)
	}
	s.speed.mu.Lock()
	if s.speed.busy {
		s.speed.mu.Unlock()
		writeErr(w, http.StatusConflict, "проверка скорости уже идёт")
		return
	}
	s.speed.busy, s.speed.running = true, in.Name
	s.speed.mu.Unlock()

	ctx, cancel := timeout(r, 60*time.Second)
	defer cancel()
	res := measureSpeed(ctx, dial, from)
	res.Name, res.At = in.Name, time.Now().UTC()
	s.speed.mu.Lock()
	s.speed.busy = false
	if s.speed.last == nil {
		s.speed.last = map[string]speedResult{}
	}
	if ctx.Err() == nil {
		s.speed.last[in.Name] = res
	}
	s.speed.mu.Unlock()
	if res.Error != "" {
		writeErr(w, http.StatusBadGateway, res.Error)
		return
	}
	writeJSON(w, http.StatusOK, s.speedView())
}

var errSpeed = errors.New("серверы для проверки скорости не ответили")

func measureSpeed(ctx context.Context, dial dialFunc, from []speedSource) speedResult {
	for _, src := range from {
		if ctx.Err() != nil {
			break
		}
		if bps, ping, err := download(ctx, dial, src.url); err == nil {
			return speedResult{Bps: bps, PingMs: ping, Server: src.name}
		}
	}
	return speedResult{Error: errSpeed.Error()}
}

func download(ctx context.Context, dial dialFunc, url string) (bps float64, ping int64, err error) {
	ctx, cancel := context.WithTimeout(ctx, speedTime+12*time.Second)
	defer cancel()
	share := speedBytes / speedStreams
	if strings.Contains(url, "%d") {
		url = fmt.Sprintf(url, share)
	}
	var fastest atomic.Int64
	tr := &http.Transport{Proxy: nil, DisableKeepAlives: true, TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 8 * time.Second,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			start := time.Now()
			c, err := dial(ctx, addr)
			if err == nil {
				ms := max(1, time.Since(start).Milliseconds())
				if old := fastest.Load(); old == 0 || ms < old {
					fastest.Store(ms)
				}
			}
			return c, err
		}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	var got atomic.Int64
	var wg sync.WaitGroup
	fail := make(chan error, speedStreams)
	ready, over := make(chan struct{}, speedStreams), make(chan struct{})
	var ended sync.Once // первое соединение закончило: дальше их меньше, и замер был бы заниженным
	for range speedStreams {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				fail <- err
				return
			}
			req.Header.Set("User-Agent", "awg31")
			req.Header.Set("Accept-Encoding", "identity")
			resp, err := client.Do(req)
			if err != nil {
				fail <- err
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				fail <- fmt.Errorf("HTTP %d", resp.StatusCode)
				return
			}
			ready <- struct{}{}
			_, _ = io.Copy(counter{&got}, io.LimitReader(resp.Body, int64(share)))
			ended.Do(func() { close(over) })
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-ready:
	case <-done:
		if len(ready) == 0 {
			return 0, 0, <-fail
		}
	case <-ctx.Done():
		return 0, 0, ctx.Err()
	}
	start := time.Now()
	type mark struct {
		t time.Duration
		n int64
	}
	marks := []mark{{0, 0}}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
loop:
	for {
		select {
		case <-tick.C:
			marks = append(marks, mark{time.Since(start), got.Load()})
			if time.Since(start) >= speedTime {
				break loop
			}
		case <-over:
			marks = append(marks, mark{time.Since(start), got.Load()})
			break loop
		}
	}
	cancel()
	last := marks[len(marks)-1]
	if last.n < 256<<10 {
		return 0, 0, errSpeed
	}
	first := marks[0]
	if last.t > 2*speedWarm {
		for _, m := range marks {
			if m.t >= speedWarm {
				first = m
				break
			}
		}
	}
	return float64(last.n-first.n) / max((last.t-first.t).Seconds(), 0.001), fastest.Load(), nil
}

type counter struct{ n *atomic.Int64 }

func (c counter) Write(p []byte) (int, error) { c.n.Add(int64(len(p))); return len(p), nil }
