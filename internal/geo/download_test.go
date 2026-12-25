package geo

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fastTune(t *testing.T) {
	old, oldPace := tune, pacing
	t.Cleanup(func() { tune, pacing = old, oldPace })
	pacing = pace{turn: 20 * time.Millisecond, settle: time.Millisecond, measure: 5 * time.Millisecond, hold: time.Second, share: 1, low: 1 << 30, high: 1 << 30}
	tune = tuning{idle: 300 * time.Millisecond, window: 200 * time.Millisecond, slow: 64 << 10, progress: 1 << 10,
		waits: []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}, retries: []time.Duration{20 * time.Millisecond, 20 * time.Millisecond}}
}

func bigBase() []byte {
	var out []byte
	for i := range 400 {
		out = append(out, site(fmt.Sprintf("cat%03d", i), [2]string{"domain", strings.Repeat("a", 60) + ".example"}, [2]string{"domain", "d" + strconv.Itoa(i) + ".example"})...)
	}
	return out
}

// flaky отдаёт файл кусками по step байт и рвёт соединение. ranges — умеет ли продолжать.
func flaky(t *testing.T, data []byte, step int, ranges, etag bool, hits *atomic.Int32) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(hits.Add(1))
		from := 0
		if etag {
			w.Header().Set("ETag", `"v1"`)
		}
		if v := r.Header.Get("Range"); ranges && v != "" {
			from, _ = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(v, "bytes="), "-"))
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(data)-1, len(data)))
			w.Header().Set("Content-Length", strconv.Itoa(len(data)-from))
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		}
		end := from + step
		if !ranges {
			end = step * n
		}
		if end >= len(data) {
			_, _ = w.Write(data[from:])
			return
		}
		_, _ = w.Write(data[from:end])
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestDownloadContinuesAfterBreaks(t *testing.T) {
	fastTune(t)
	data := bigBase()
	for _, c := range []struct {
		name         string
		ranges, etag bool
	}{{"с Range", true, true}, {"без Range", false, true}, {"без ETag", false, false}} {
		var hits atomic.Int32
		s := &Store{Dir: t.TempDir(), AllowLoopback: true}
		s.SetNeed([]string{"cat399"}, nil)
		step := len(data)/8 + 1
		if !c.etag {
			step = len(data)/3 + 1 // продолжить нельзя: каждый раз сначала, не больше трёх раз
		}
		if err := s.fetch(context.Background(), flaky(t, data, step, c.ranges, c.etag, &hits), s.sitePath(), true); err != nil {
			t.Fatalf("%s: %v (запросов %d)", c.name, err, hits.Load())
		}
		if err := s.Load([]string{"cat399"}, nil); err != nil || !s.MatchSite("cat399", "d399.example") {
			t.Fatalf("%s: файл собран неверно: %v", c.name, err)
		}
		if n := len(s.Categories("geosite")); n != 400 {
			t.Fatalf("%s: категорий %d", c.name, n)
		}
	}
}

// Обрыв называется обрывом, а не «неверным форматом базы»; прежний файл остаётся.
func TestDownloadErrorsNameTheReason(t *testing.T) {
	fastTune(t)
	data := append(bigBase(), site("tail", [2]string{"domain", strings.Repeat("b", 2<<20)})...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path[1:] {
		case "page":
			fmt.Fprint(w, "<!DOCTYPE html><html>заглушка</html>")
		case "cut":
			w.Header().Set("ETag", `"v1"`)
			if r.Header.Get("Range") != "" {
				panic(http.ErrAbortHandler)
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = w.Write(data[:1200<<10])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		case "hang":
			<-r.Context().Done()
		case "bad":
			_, _ = w.Write([]byte{0x0a, 0xff, 0xff, 0xff, 0xff, 0xff, 1, 2, 3})
		}
	}))
	defer srv.Close()
	for _, full := range []bool{false, true} {
		for m, want := range map[string]string{"page": "веб-страницу", "cut": "связь оборвалась на 1 из 2 МБ", "hang": "не отвечает", "bad": "неверный формат"} {
			s := &Store{Dir: t.TempDir(), AllowLoopback: true}
			s.SetKeepFull(full)
			_ = os.WriteFile(s.sitePath(), []byte("прежний"), 0o600)
			err := s.fetch(context.Background(), srv.URL+"/"+m, s.sitePath(), true)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s (целиком: %v): %v", m, full, err)
			}
			if b, _ := os.ReadFile(s.sitePath()); string(b) != "прежний" {
				t.Errorf("%s: прежний файл испорчен", m)
			}
			if left, _ := os.ReadDir(s.Dir); len(left) != 1 {
				t.Errorf("%s: остались временные файлы: %d", m, len(left))
			}
		}
	}
}

// Напрямую не выходит или слишком медленно — файл докачивается через туннель.
func TestDownloadGoesThroughTunnel(t *testing.T) {
	fastTune(t)
	data := append(bigBase(), site("tail", [2]string{"domain", strings.Repeat("b", 1<<20)})...)
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(data)))
	}))
	defer fast.Close()
	for _, m := range []string{"slow", "dead", "blocked"} {
		var used atomic.Int32
		direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch m {
			case "blocked":
				w.WriteHeader(http.StatusForbidden)
			case "dead":
				<-r.Context().Done()
			case "slow":
				w.Header().Set("ETag", `"v1"`)
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				for i := 0; i < len(data) && r.Context().Err() == nil; i += 100 {
					_, _ = w.Write(data[i : i+100])
					w.(http.Flusher).Flush()
					time.Sleep(5 * time.Millisecond)
				}
			}
		}))
		s := &Store{Dir: t.TempDir(), AllowLoopback: true, Via: func() *Route {
			return &Route{Name: "NL", Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				used.Add(1)
				return (&net.Dialer{}).DialContext(ctx, network, strings.TrimPrefix(fast.URL, "http://"))
			}}
		}}
		s.SetNeed([]string{"cat001"}, nil)
		if err := s.fetch(context.Background(), direct.URL, s.sitePath(), true); err != nil || used.Load() == 0 {
			t.Errorf("%s: %v, через туннель %d", m, err, used.Load())
		}
		if n := len(s.Categories("geosite")); n != 401 {
			t.Errorf("%s: категорий %d", m, n)
		}
		direct.Close()
	}
}

// Неудача повторяется сама и только для своего файла.
func TestFailedSourceIsRetried(t *testing.T) {
	fastTune(t)
	tune.retries = []time.Duration{time.Second} // успеть увидеть ошибку до повтора и на медленной машине
	hits := map[string]int{}
	var fails atomic.Int32
	fails.Store(1)
	srv := sourceServer(t, hits, func(p string) bool { return p == "/r/site" && fails.Add(-1) >= 0 })
	fakeSources(t, srv.URL)
	s := &Store{AllowLoopback: true, Dir: t.TempDir()}
	s.SetNeed([]string{"runetfreedom:ru-blocked", "loyalsoldier:google"}, nil)
	done := make(chan struct{}, 8)
	s.OnDone = func(int, error) { done <- struct{}{} }
	s.Start(Request{AllowHTTP: true})
	<-done
	if st := s.Sources()[2]; st.Error == "" || st.RetryAt == nil {
		t.Fatalf("после неудачи нет ошибки или времени повтора: %+v", st)
	}
	<-done
	s.Wait()
	if st := s.Sources()[2]; st.Error != "" || st.RetryAt != nil || !st.Site.Present {
		t.Fatalf("повтор не помог: %+v", st)
	}
	if hits["/r/site"] != 2 || hits["/l/site"] != 1 || hits["/r/ip"] != 0 {
		t.Fatalf("лишние запросы: %v", hits)
	}
}

func TestNameTags(t *testing.T) {
	const run = "https://raw.githubusercontent.com/runetfreedom/russia-v2ray-rules-dat/release/geosite.dat"
	const runIP = "https://raw.githubusercontent.com/runetfreedom/russia-v2ray-rules-dat/release/geoip.dat"
	in := "#@ geosite:x | claude\nPROXY geosite:claude.ai\n# PROXY geoip:youtube.com\nPROXY geosite:youtube\nDIRECT geoip:ru\nPROXY geosite:messengers\nPROXY geosite:my:tag\nPROXY domain:a.b"
	wrong := "PROXY geosite:runetfreedom:youtube.com\nPROXY geoip:loyalsoldier:claude.ai\nPROXY geosite:runetfreedom:ru-blocked"
	right := "PROXY geosite:iplist:youtube.com\nPROXY geoip:iplist:claude.ai\nPROXY geosite:runetfreedom:ru-blocked"
	for _, u := range []string{run, "https://my.example/geosite.dat"} {
		if got := NameTags(wrong, u, runIP); got != right {
			t.Errorf("сайт IPList за чужим источником:\n%s", got)
		}
	}
	want := "#@ geosite:x | claude\nPROXY geosite:iplist:claude.ai\n# PROXY geoip:iplist:youtube.com\nPROXY geosite:runetfreedom:youtube\nDIRECT geoip:runetfreedom:ru\nPROXY geosite:iplist:messengers\nPROXY geosite:my:tag\nPROXY domain:a.b"
	if got := NameTags(in, run, runIP); got != want {
		t.Errorf("runetfreedom:\n%s", got)
	}
	if got := NameTags(want, run, runIP); got != want {
		t.Errorf("второй проход изменил правила:\n%s", got)
	}
	if got := NameTags(in, "https://my.example/geosite.dat", "https://my.example/geoip.dat"); got != in {
		t.Errorf("свои ссылки: правила изменились:\n%s", got)
	}
	if got := NameTags("PROXY geosite:youtube\nDIRECT geoip:ru", builtins[0].site, builtins[0].ip); got != "PROXY geosite:iplist:youtube\nDIRECT geoip:ru" {
		t.Errorf("iplist: %s", got)
	}
}

// Медленный источник не задерживает другой, даже если тот понадобился позже; второй запрос к тому же
// файлу дожидается первого и добирает новую категорию.
func TestSlowSourceDoesNotHoldOthers(t *testing.T) {
	fastTune(t)
	hits, gate := map[string]int{}, make(chan struct{})
	srv := sourceServer(t, hits, func(p string) bool {
		if p == "/r/site" {
			<-gate
		}
		return false
	})
	fakeSources(t, srv.URL)
	tune.idle = time.Minute
	s := &Store{AllowLoopback: true, Dir: t.TempDir()}
	files := make(chan struct{}, 8)
	s.OnFile = func() { files <- struct{}{} }
	s.SetNeed([]string{"runetfreedom:ru-blocked"}, nil)
	s.Start(Request{AllowHTTP: true})
	for !s.Sources()[2].Busy {
		time.Sleep(time.Millisecond)
	}
	s.SetNeed([]string{"runetfreedom:ru-blocked", "runetfreedom:extra-ru-blocked", "loyalsoldier:google"}, nil)
	s.Start(Request{AllowHTTP: true})
	select {
	case <-files:
	case <-time.After(5 * time.Second):
		t.Fatal("Loyalsoldier ждёт runetfreedom")
	}
	if st := s.Sources(); !st[1].Site.Present || st[1].Busy || !st[2].Busy {
		t.Fatalf("состояние: %+v", st)
	}
	close(gate)
	s.Wait()
	need := []string{"runetfreedom:ru-blocked", "runetfreedom:extra-ru-blocked", "loyalsoldier:google"}
	if err := s.Load(need, nil); err != nil || hits["/l/site"] != 1 || hits["/r/site"] > 2 {
		t.Fatalf("%v, запросы %v", err, hits)
	}
}

// Лимитер занимает часть канала: после замера скорость ниже измеренной в share раз.
func TestLimiterLeavesRoom(t *testing.T) {
	var l limiter
	now, start, link := time.Unix(0, 0), time.Unix(0, 0), 125_000.0 // канал 1 Мбит/с
	bytes := 0.0
	for now.Sub(start) < 50*time.Second {
		n := 16 << 10
		now = now.Add(time.Duration(float64(n) / link * float64(time.Second)))
		wait := l.took(n, now)
		now = now.Add(wait)
		if now.Sub(start) > 5*time.Second {
			bytes += float64(n)
		}
	}
	if got := bytes / 45 / link; got < 0.5 || got > 0.7 {
		t.Errorf("занято %.0f%% канала", got*100)
	}
	l = limiter{}
	now, bytes = start, 0
	for now.Sub(start) < 20*time.Second { // быстрый канал: не выше предела
		now = now.Add(time.Millisecond + l.took(64<<10, now))
		bytes += 64 << 10
	}
	if got := bytes / 20; got > pacing.high*1.1 || got < pacing.high*0.5 {
		t.Errorf("быстрый канал: %.0f КБ/с", got/1024)
	}
}

// Сразу качается один файл, но большой не задерживает маленький.
func TestDownloadsTakeTurns(t *testing.T) {
	fastTune(t)
	pacing.turn = 50 * time.Millisecond
	tune.idle, tune.window = 5*time.Second, time.Hour
	big, small := append(bigBase(), site("tail", [2]string{"domain", strings.Repeat("b", 8<<20)})...), bigBase()
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/small" {
			_, _ = w.Write(small)
			return
		}
		for i := 0; i < len(big); i += 32 << 10 {
			_, _ = w.Write(big[i:min(i+32<<10, len(big))])
			w.(http.Flusher).Flush()
			select {
			case <-stop:
			case <-time.After(10 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	s := &Store{Dir: t.TempDir(), AllowLoopback: true}
	done := make(chan error, 1)
	go func() { done <- s.fetch(context.Background(), srv.URL+"/big", s.Dir+"/big", true) }()
	time.Sleep(100 * time.Millisecond)
	if err := s.fetch(context.Background(), srv.URL+"/small", s.Dir+"/small", true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("маленький файл ждал большого")
	default:
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(s.queue()) != 0 {
		t.Error("очередь не освобождена")
	}
}

// Слишком большая категория не портит остальной файл и не заставляет качать его снова.
func TestHugeCategoryIsSkipped(t *testing.T) {
	fastTune(t)
	data := append(site("ok", [2]string{"domain", "ok.example"}), site("huge", [2]string{"domain", strings.Repeat("b", maxEntry)})...)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1); _, _ = w.Write(data) }))
	defer srv.Close()
	for _, full := range []bool{false, true} {
		s := &Store{Dir: t.TempDir(), AllowLoopback: true}
		s.SetKeepFull(full)
		s.SetNeed([]string{"ok", "huge"}, nil)
		if err := s.fetch(context.Background(), srv.URL, s.sitePath(), true); err != nil {
			t.Fatal(err)
		}
		if err := s.Load([]string{"ok", "huge"}, nil); err != nil || !s.MatchSite("ok", "ok.example") {
			t.Fatalf("целиком %v: %v", full, err)
		}
		if st := s.Status(); len(st.Missing) != 1 || st.Missing[0] != "geosite:huge" {
			t.Errorf("о пропущенной категории не сказано: %v", st.Missing)
		}
		if s.stale(s.sitePath()) {
			t.Error("файл будет качаться снова")
		}
	}
}

// Негодный файл сам по себе заново не качается, только по кнопке.
func TestBadFileIsNotRetried(t *testing.T) {
	fastTune(t)
	hits := map[string]int{}
	var badHits atomic.Int32
	srv := sourceServer(t, hits, func(string) bool { return false })
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badHits.Add(1)
		_, _ = w.Write([]byte{0x0a, 0xff, 0xff, 0xff, 0xff, 0xff, 1, 2, 3})
	}))
	defer bad.Close()
	fakeSources(t, srv.URL)
	for i := range builtins {
		if builtins[i].tag == "runetfreedom" {
			builtins[i].site = bad.URL
		}
	}
	s := &Store{AllowLoopback: true, Dir: t.TempDir()}
	s.SetNeed([]string{"runetfreedom:ru-blocked"}, nil)
	s.Start(Request{AllowHTTP: true})
	s.Wait()
	time.Sleep(100 * time.Millisecond)
	s.Wait()
	if s.Pending(Request{}) || badHits.Load() != 1 {
		t.Fatalf("негодный файл качается снова: %d", badHits.Load())
	}
	s.Start(Request{Tag: "runetfreedom", AllowHTTP: true})
	s.Wait()
	if badHits.Load() != 2 {
		t.Fatalf("кнопка не сработала: %d", badHits.Load())
	}
}
