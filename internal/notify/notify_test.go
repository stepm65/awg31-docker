package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"awg31/internal/store"
)

const goodToken = "123456789:AAEhBP0av28Gw4gK_xqzTj8h1abcDEFGHIJ"

func newStore(t *testing.T, c store.Notify) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(func(s *store.State) error { s.Notify = &c; return nil }); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestValidateURL(t *testing.T) {
	cases := []struct {
		url   string
		loop  bool
		wantE string // пусто — допустимо
	}{
		{"https://ntfy.sh/awg31-secret", false, ""},
		{"https://hooks.example.com/services/T0/B0/xyz?k=v", false, ""},
		{"http://192.168.1.10:8080/hook", false, ""},
		{"http://10.0.0.5/hook", false, ""},
		{"http://[fd00::5]:8080/hook", false, ""},
		{"https://192.168.1.10/hook", false, ""},
		{"http://example.com/hook", false, "http://"},
		{"http://ntfy.lan/hook", false, "http://"},
		{"http://8.8.8.8/hook", false, "http://"},
		{"https://127.0.0.1/hook", false, "loopback"},
		{"https://[::1]/hook", false, "loopback"},
		{"https://169.254.169.254/latest/meta-data", false, "link-local"},
		{"https://[fe80::1]/x", false, "link-local"},
		{"https://0.0.0.0/x", false, "запрещён"},
		{"https://224.0.0.1/x", false, "запрещён"},
		{"https://[::ffff:127.0.0.1]/x", false, "запрещён"},
		{"http://127.0.0.1:9/x", true, ""}, // только для тестов
		{"https://user:pass@example.com/x", false, "логин"},
		{"ftp://example.com/x", false, "схемы"},
		{"https:///x", false, "хост"},
		{"", false, "не указан"},
		{"https://example.com/" + strings.Repeat("a", 3000), false, "длиннее"},
	}
	for _, c := range cases {
		_, err := ValidateURL(c.url, c.loop)
		switch {
		case c.wantE == "" && err != nil:
			t.Errorf("%q: неожиданная ошибка: %v", c.url, err)
		case c.wantE != "" && err == nil:
			t.Errorf("%q: ожидалась ошибка с «%s»", c.url, c.wantE)
		case c.wantE != "" && !strings.Contains(err.Error(), c.wantE):
			t.Errorf("%q: ошибка %q не содержит «%s»", c.url, err, c.wantE)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := store.Notify{Enabled: true, Kind: KindTelegram, Token: goodToken, ChatID: "-1001234567890", Lang: "ru"}
	if err := Validate(ok, false); err != nil {
		t.Fatal(err)
	}
	mut := func(f func(*store.Notify)) store.Notify { c := ok; f(&c); return c }
	bad := map[string]store.Notify{
		"kind":        mut(func(c *store.Notify) { c.Kind = "sms" }),
		"lang":        mut(func(c *store.Notify) { c.Lang = "de" }),
		"token":       mut(func(c *store.Notify) { c.Token = "abc" }),
		"token-empty": mut(func(c *store.Notify) { c.Token = "" }),
		"chat":        mut(func(c *store.Notify) { c.ChatID = "my chat" }),
		"chat-empty":  mut(func(c *store.Notify) { c.ChatID = "" }),
		"name-ctl":    mut(func(c *store.Notify) { c.Name = "a\nb" }),
		"name-long":   mut(func(c *store.Notify) { c.Name = strings.Repeat("я", 41) }),
		"mute":        mut(func(c *store.Notify) { c.Mute = []string{"nope"} }),
		"mute-test":   mut(func(c *store.Notify) { c.Mute = []string{Test} }),
		"url":         {Enabled: true, Kind: KindJSON, URL: "http://example.com/x"},
		"url-empty":   {Enabled: true, Kind: KindText},
	}
	for name, c := range bad {
		if Validate(c, false) == nil {
			t.Errorf("%s: ожидалась ошибка", name)
		}
	}
	for _, chat := range []string{"123", "-100123456", "@my_channel"} {
		c := ok
		c.ChatID = chat
		if err := Validate(c, false); err != nil {
			t.Errorf("чат %q: %v", chat, err)
		}
	}
	// выключенные настройки можно сохранить недозаполненными, но вид и тип событий проверяются всегда
	if err := Validate(store.Notify{Kind: KindJSON}, false); err != nil {
		t.Errorf("выключенные пустые настройки: %v", err)
	}
	if Validate(store.Notify{Kind: "x"}, false) == nil {
		t.Error("неверный вид должен отклоняться и в выключенных настройках")
	}
}

func TestFormat(t *testing.T) {
	day := time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local)
	ru := store.Notify{Lang: "ru"}
	en := store.Notify{Lang: "en", Name: "NSK-RT-01"}
	cases := []struct {
		c    store.Notify
		ev   Event
		want string
	}{
		{ru, Event{Type: TunnelDown, Subject: "LV", Detail: "нет рукопожатия"}, "⚠ Туннель LV не работает: нет рукопожатия"},
		{ru, Event{Type: TunnelDown, Subject: "LV"}, "⚠ Туннель LV не работает"},
		{ru, Event{Type: TunnelUp, Subject: "LV"}, "✅ Туннель LV снова работает"},
		{ru, Event{Type: FailoverSwitch, From: "LV", To: "DE", Detail: "нет рукопожатия"}, "🔀 Основной туннель: LV → DE (нет рукопожатия)"},
		{ru, Event{Type: FailoverSwitch, To: "DE"}, "🔀 Основной туннель: — → DE"},
		{ru, Event{Type: NoTunnels, Detail: "DE, LV"}, "🛑 Нет исправных туннелей: DE, LV"},
		{ru, Event{Type: SubscriptionTraffic, Subject: "LV", Left: 3 << 29, Total: 100 << 30}, "📉 Подписка LV: осталось 1,5 ГиБ из 100 ГиБ"},
		{ru, Event{Type: SubscriptionTraffic, Subject: "LV", Total: 100 << 30}, "🛑 Подписка LV: трафик закончился (лимит 100 ГиБ)"},
		{ru, Event{Type: SubscriptionExpiry, Subject: "LV", Until: day, Time: day.Add(-time.Hour)}, "📅 Подписка LV заканчивается 31.12.2026"},
		{en, Event{Type: SubscriptionExpiry, Subject: "LV", Until: day, Time: day.Add(time.Hour)}, "[NSK-RT-01] 🛑 Subscription LV expired on 2026-12-31"},
		{ru, Event{Type: SubscriptionError, Subject: "LV", Detail: "HTTP 404"}, "⚠ Подписка LV: HTTP 404"},
		{ru, Event{Type: GeoError, Detail: "таймаут"}, "⚠ Базы geo не обновились: таймаут"},
		{ru, Event{Type: Test}, "Проверка уведомлений: всё работает"},
		{en, Event{Type: TunnelDown, Subject: "LV", Detail: "x"}, "[NSK-RT-01] ⚠ Tunnel LV is down: x"},
		{en, Event{Type: TunnelUp, Subject: "LV"}, "[NSK-RT-01] ✅ Tunnel LV is working again"},
		{en, Event{Type: FailoverSwitch, From: "LV", To: "DE"}, "[NSK-RT-01] 🔀 Primary tunnel: LV → DE"},
		{en, Event{Type: NoTunnels}, "[NSK-RT-01] 🛑 No healthy tunnels"},
		{en, Event{Type: TunnelUp, Subject: "LV", Suppressed: 3}, "[NSK-RT-01] ✅ Tunnel LV is working again (3 more events were not sent: too frequent)"},
		{store.Notify{}, Event{Type: TunnelUp, Subject: "LV"}, "✅ Туннель LV снова работает"}, // язык по умолчанию — русский
		// причина приходит по-русски из пакетов: английскому уведомлению её переводят
		{en, Event{Type: TunnelDown, Subject: "LV", Detail: "нет рукопожатия"}, "[NSK-RT-01] ⚠ Tunnel LV is down: no handshake"},
		{en, Event{Type: FailoverSwitch, From: "LV", To: "DE", Detail: "проба 1.1.1.1:443: timeout"}, "[NSK-RT-01] 🔀 Primary tunnel: LV → DE (probe 1.1.1.1:443: timeout)"},
		{en, Event{Type: SubscriptionError, Subject: "LV", Detail: "сервер h ответил HTTP 500"}, "[NSK-RT-01] ⚠ Subscription LV: server h answered HTTP 500"},
		{en, Event{Type: GeoError, Detail: "уже по-английски"}, "[NSK-RT-01] ⚠ Geo databases were not updated: уже по-английски"}, // чего нет в таблице, остаётся как есть
	}
	for _, c := range cases {
		if got := Format(c.c, c.ev); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.ev.Type, got, c.want)
		}
	}
	// детали приходят от чужих серверов: управляющие символы и длина
	got := Format(ru, Event{Type: SubscriptionError, Subject: "a\nb", Detail: "line1\r\nline2\x00" + strings.Repeat("я", 500)})
	if strings.ContainsAny(got, "\r\n\x00") {
		t.Errorf("в тексте остались управляющие символы: %q", got)
	}
	if n := len([]rune(got)); n > 450 {
		t.Errorf("текст не обрезан: %d символов", n)
	}
}

// receiver — тестовый получатель уведомлений.
type receiver struct {
	mu    sync.Mutex
	reqs  []recv
	codes []int // коды ответов по порядку; после конца — 200
	body  string
}

type recv struct {
	path, query, ctype, auth string
	body                     []byte
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	raw, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.reqs = append(r.reqs, recv{req.URL.Path, req.URL.RawQuery, req.Header.Get("Content-Type"), req.Header.Get("Authorization"), raw})
	code := 200
	if len(r.reqs) <= len(r.codes) {
		code = r.codes[len(r.reqs)-1]
	}
	body := r.body
	r.mu.Unlock()
	w.WriteHeader(code)
	_, _ = io.WriteString(w, body)
}

func (r *receiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reqs)
}

func newNotifier(t *testing.T, c store.Notify, base string) *Notifier {
	t.Helper()
	return &Notifier{Store: newStore(t, c), AllowLoopback: true, TelegramBase: base, RetryDelay: time.Millisecond, Timeout: 3 * time.Second}
}

func TestSendTelegram(t *testing.T) {
	rc := &receiver{}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	cfg := store.Notify{Enabled: true, Kind: KindTelegram, Token: goodToken, ChatID: "-100500", Lang: "en", Name: "R1"}
	n := newNotifier(t, cfg, srv.URL)
	if err := n.Send(context.Background(), cfg, Event{Type: TunnelUp, Subject: "LV"}); err != nil {
		t.Fatal(err)
	}
	if len(rc.reqs) != 1 {
		t.Fatalf("запросов %d", len(rc.reqs))
	}
	r := rc.reqs[0]
	if r.path != "/bot"+goodToken+"/sendMessage" || r.ctype != "application/json" {
		t.Errorf("путь %q, Content-Type %q", r.path, r.ctype)
	}
	var body map[string]any
	if err := json.Unmarshal(r.body, &body); err != nil {
		t.Fatal(err)
	}
	if body["chat_id"] != "-100500" || body["text"] != "[R1] ✅ Tunnel LV is working again" || body["disable_web_page_preview"] != true {
		t.Errorf("тело: %v", body)
	}
}

func TestSendTelegramErrorsHideToken(t *testing.T) {
	rc := &receiver{codes: []int{401}, body: `{"ok":false,"error_code":401,"description":"Unauthorized"}`}
	srv := httptest.NewServer(rc)
	cfg := store.Notify{Enabled: true, Kind: KindTelegram, Token: goodToken, ChatID: "1"}
	n := newNotifier(t, cfg, srv.URL)
	err := n.Send(context.Background(), cfg, Event{Type: Test})
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "Unauthorized") {
		t.Fatalf("ожидалась ошибка 401 Unauthorized, получено %v", err)
	}
	if strings.Contains(err.Error(), goodToken) || strings.Contains(err.Error(), "AAEhBP") {
		t.Errorf("токен попал в текст ошибки: %v", err)
	}
	// сеть: сервер закрыт, ошибка соединения тоже не должна содержать токен
	srv.Close()
	err = n.Send(context.Background(), cfg, Event{Type: Test})
	if err == nil {
		t.Fatal("ожидалась ошибка соединения")
	}
	if strings.Contains(err.Error(), goodToken) || strings.Contains(err.Error(), "AAEhBP") || strings.Contains(err.Error(), "sendMessage") {
		t.Errorf("токен или путь попал в текст ошибки: %v", err)
	}
}

func TestSendJSONAndText(t *testing.T) {
	rc := &receiver{}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	ts := time.Date(2026, 12, 5, 10, 11, 12, 0, time.UTC)

	cfg := store.Notify{Enabled: true, Kind: KindJSON, URL: srv.URL + "/hook?k=secret", Name: "R1", Lang: "ru"}
	n := newNotifier(t, cfg, "")
	if err := n.Send(context.Background(), cfg, Event{Type: FailoverSwitch, From: "LV", To: "DE", Detail: "нет рукопожатия", Time: ts, Suppressed: 2}); err != nil {
		t.Fatal(err)
	}
	r := rc.reqs[0]
	if r.path != "/hook" || r.query != "k=secret" || r.ctype != "application/json" {
		t.Errorf("запрос: %+v", r)
	}
	var p map[string]any
	if err := json.Unmarshal(r.body, &p); err != nil {
		t.Fatal(err)
	}
	want := "[R1] 🔀 Основной туннель: LV → DE (нет рукопожатия) (ещё 2 событий не отправлено: слишком часто)"
	if p["event"] != "failover_switch" || p["from"] != "LV" || p["to"] != "DE" || p["host"] != "R1" || p["time"] != "2026-12-05T10:11:12Z" ||
		p["text"] != want || p["content"] != want || p["suppressed"] != float64(2) {
		t.Errorf("JSON: %v", p)
	}

	cfg = store.Notify{Enabled: true, Kind: KindText, URL: srv.URL + "/topic", Lang: "en"}
	if err := n.Send(context.Background(), cfg, Event{Type: TunnelDown, Subject: "LV", Detail: "no handshake"}); err != nil {
		t.Fatal(err)
	}
	r = rc.reqs[1]
	if r.ctype != "text/plain; charset=utf-8" || string(r.body) != "⚠ Tunnel LV is down: no handshake" {
		t.Errorf("текст: %q %q", r.ctype, r.body)
	}
}

func TestSendRefusesLoopbackAndMetadata(t *testing.T) {
	rc := &receiver{}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	// как в боевой работе: AllowLoopback выключен
	cfgJSON := store.Notify{Enabled: true, Kind: KindJSON, URL: srv.URL + "/x"}
	n := newNotifier(t, cfgJSON, srv.URL)
	n.AllowLoopback = false
	if err := n.Send(context.Background(), cfgJSON, Event{Type: Test}); err == nil {
		t.Error("адрес loopback должен отклоняться до запроса")
	}
	// проверка по реальному адресу соединения (в обход проверки URL): Telegram-база на loopback
	cfgTg := store.Notify{Enabled: true, Kind: KindTelegram, Token: goodToken, ChatID: "1"}
	err := n.Send(context.Background(), cfgTg, Event{Type: Test})
	if err == nil || !strings.Contains(err.Error(), "запрещён для уведомлений") {
		t.Errorf("ожидался отказ dialer для loopback, получено %v", err)
	}
	if rc.count() != 0 {
		t.Errorf("на loopback ушло %d запросов", rc.count())
	}
}

func TestSendDoesNotFollowRedirects(t *testing.T) {
	target := &receiver{}
	tsrv := httptest.NewServer(target)
	defer tsrv.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, tsrv.URL+"/evil", http.StatusTemporaryRedirect)
	}))
	defer redir.Close()
	cfg := store.Notify{Enabled: true, Kind: KindText, URL: redir.URL + "/x"}
	n := newNotifier(t, cfg, "")
	err := n.Send(context.Background(), cfg, Event{Type: Test})
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("ожидалась ошибка 307, получено %v", err)
	}
	if target.count() != 0 {
		t.Error("перенаправление было выполнено")
	}
}

func TestNotifyFilters(t *testing.T) {
	rc := &receiver{}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	cfg := store.Notify{Enabled: false, Kind: KindTelegram, Token: goodToken, ChatID: "1", Mute: []string{TunnelUp}}
	n := newNotifier(t, cfg, srv.URL)
	n.init()
	n.Notify(Event{Type: TunnelDown, Subject: "a"})
	if len(n.queue) != 0 {
		t.Fatal("выключенные уведомления поставили событие в очередь")
	}
	_ = n.Store.Update(func(s *store.State) error { s.Notify.Enabled = true; return nil })
	n.Notify(Event{Type: TunnelUp, Subject: "a"}) // отключён в Mute
	n.Notify(Event{Type: Test})                   // тест идёт только через Send
	if len(n.queue) != 0 {
		t.Fatal("отключённый тип или test попали в очередь")
	}
	n.Notify(Event{Type: TunnelDown, Subject: "a"})
	if len(n.queue) != 1 {
		t.Fatalf("в очереди %d событий, ожидалось 1", len(n.queue))
	}
}

func TestRateLimit(t *testing.T) {
	cfg := store.Notify{Enabled: true, Kind: KindText, URL: "https://example.com/x"}
	n := newNotifier(t, cfg, "")
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	n.Now = func() time.Time { return now }
	n.Burst, n.Refill = 3, time.Minute
	for i := 0; i < 5; i++ {
		n.Notify(Event{Type: TunnelDown, Subject: "a"})
	}
	if len(n.queue) != 3 {
		t.Fatalf("в очереди %d, ожидалось 3 (всплеск)", len(n.queue))
	}
	if s := n.Status(); s.Suppressed != 2 {
		t.Fatalf("подавлено %d, ожидалось 2", s.Suppressed)
	}
	for len(n.queue) > 0 {
		if ev := <-n.queue; ev.Suppressed != 0 {
			t.Fatalf("у принятых событий Suppressed=%d", ev.Suppressed)
		}
	}
	now = now.Add(61 * time.Second) // накопилось одно сообщение
	n.Notify(Event{Type: TunnelUp, Subject: "a"})
	n.Notify(Event{Type: TunnelUp, Subject: "b"}) // снова нет токена
	if len(n.queue) != 1 {
		t.Fatalf("после паузы в очереди %d, ожидалось 1", len(n.queue))
	}
	if ev := <-n.queue; ev.Suppressed != 2 {
		t.Fatalf("первое событие после паузы должно нести счёт пропущенных (2), получено %d", ev.Suppressed)
	}
	if s := n.Status(); s.Suppressed != 3 {
		t.Fatalf("всего подавлено %d, ожидалось 3", s.Suppressed)
	}
	// событие «b» было пропущено уже после отправки «a»: о нём скажет следующее сообщение,
	// а за ним счёт снова пустой (пропущенные сообщаются один раз)
	now = now.Add(61 * time.Second)
	n.Notify(Event{Type: TunnelUp, Subject: "c"})
	if ev := <-n.queue; ev.Suppressed != 1 {
		t.Fatalf("о пропущенном «b» должно сообщить следующее сообщение: Suppressed=%d", ev.Suppressed)
	}
	now = now.Add(61 * time.Second)
	n.Notify(Event{Type: TunnelUp, Subject: "d"})
	if ev := <-n.queue; ev.Suppressed != 0 {
		t.Fatalf("счёт пропущенных повторён в следующем сообщении: %d", ev.Suppressed)
	}
}

func TestQueueFullDropsAndKeepsSuppressedCount(t *testing.T) {
	cfg := store.Notify{Enabled: true, Kind: KindText, URL: "https://example.com/x"}
	n := newNotifier(t, cfg, "")
	n.Burst, n.Refill = 1000, time.Hour
	for i := 0; i < 70; i++ {
		n.Notify(Event{Type: TunnelDown, Subject: "a"})
	}
	if len(n.queue) != 64 {
		t.Fatalf("в очереди %d, ожидалось 64", len(n.queue))
	}
	if s := n.Status(); s.Dropped != 6 {
		t.Fatalf("отброшено %d, ожидалось 6", s.Dropped)
	}
}

func TestRunDeliversRetriesAndReportsStatus(t *testing.T) {
	var logs []string
	var lmu sync.Mutex
	rc := &receiver{codes: []int{500, 200, 403}}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	cfg := store.Notify{Enabled: true, Kind: KindText, URL: srv.URL + "/t"}
	n := newNotifier(t, cfg, "")
	n.Logf = func(f string, a ...any) { lmu.Lock(); logs = append(logs, f); lmu.Unlock() }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx); close(done) }()

	n.Notify(Event{Type: TunnelDown, Subject: "a"}) // 500, повтор, 200
	waitFor(t, func() bool { return n.Status().Sent == 1 })
	if rc.count() != 2 {
		t.Fatalf("запросов %d, ожидалось 2 (повтор после 500)", rc.count())
	}
	if s := n.Status(); s.Failed != 1 || s.LastError != "" || s.LastOK.IsZero() || s.LastEvent != TunnelDown {
		t.Errorf("состояние после успеха: %+v", s)
	}
	n.Notify(Event{Type: TunnelUp, Subject: "a"}) // 403: повторов нет
	waitFor(t, func() bool { return n.Status().Failed == 2 })
	if rc.count() != 3 {
		t.Fatalf("запросов %d, ожидалось 3 (403 не повторяется)", rc.count())
	}
	if s := n.Status(); !strings.Contains(s.LastError, "403") {
		t.Errorf("LastError: %q", s.LastError)
	}
	cancel()
	<-done
	lmu.Lock()
	defer lmu.Unlock()
	if len(logs) != 1 || !strings.Contains(logs[0], "not sent") {
		t.Errorf("журнал: %v", logs)
	}
}

func TestNilNotifierIsSafe(t *testing.T) {
	var n *Notifier
	n.Notify(Event{Type: TunnelDown}) // не должно паниковать
	var w *Watcher
	w.Observe(nil)
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("условие не выполнилось за 5 секунд")
}

func TestJSONPayloadDetailFollowsTheNotificationLanguage(t *testing.T) {
	for lang, want := range map[string]string{"en": "no handshake", "ru": "нет рукопожатия"} {
		rc := &receiver{}
		srv := httptest.NewServer(rc)
		cfg := store.Notify{Enabled: true, Kind: KindJSON, URL: srv.URL + "/x", Lang: lang}
		n := newNotifier(t, cfg, srv.URL)
		if err := n.Send(context.Background(), cfg, Event{Type: TunnelDown, Subject: "LV", Detail: "нет рукопожатия"}); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		var got struct{ Detail, Text string }
		rc.mu.Lock()
		raw := rc.reqs[0].body
		rc.mu.Unlock()
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got.Detail != want || !strings.HasSuffix(got.Text, want) {
			t.Errorf("%s: detail %q, text %q, ожидалось %q", lang, got.Detail, got.Text, want)
		}
	}
}
