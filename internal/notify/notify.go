// Package notify отправляет уведомления о событиях (туннель упал или вернулся,
// переключился основной, нет исправных туннелей, сбой подписки или баз geo)
// исходящим HTTP POST на адрес, который задал администратор.
//
// Только исходящие запросы и только по событиям: ни входящих команд, ни
// постоянного опроса. Telegram работает через метод sendMessage (токен бота и
// чат), остальное — через произвольный URL (JSON или простой текст: ntfy,
// Gotify, Home Assistant, Slack, Discord и т. п.). Токен и URL — секреты, через
// API не отдаются. Защита от SSRF — та же, что у подписок (subfetch): loopback и
// link-local адреса запрещены, проверка идёт по реальному адресу соединения.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"awg31/internal/english"
	"awg31/internal/store"
	"awg31/internal/subfetch"
)

// Типы событий.
const (
	TunnelDown          = "tunnel_down"          // туннель перестал работать (достигнут порог неудач)
	TunnelUp            = "tunnel_up"            // туннель снова работает
	FailoverSwitch      = "failover_switch"      // основной туннель переключён
	NoTunnels           = "no_tunnels"           // не осталось исправных туннелей
	SubscriptionError   = "subscription_error"   // подписка перестала обновляться
	SubscriptionTraffic = "subscription_traffic" // трафик подписки на исходе или кончился
	SubscriptionExpiry  = "subscription_expiry"  // срок подписки подходит к концу или истёк
	GeoError            = "geo_error"            // базы geo не обновились
	NewVersion          = "new_version"          // вышла новая версия awg31
	LoginNew            = "login_new"            // вход в консоль с адреса, с которого раньше не входили
	LoginBrute          = "login_brute"          // пароль подбирают: адрес заблокирован
	Test                = "test"                 // проверка из интерфейса (не отключается)
)

// Types — типы событий, о которых можно просить или не просить.
var Types = []string{TunnelDown, TunnelUp, FailoverSwitch, NoTunnels, SubscriptionError, SubscriptionTraffic, SubscriptionExpiry, GeoError, NewVersion, LoginNew, LoginBrute}

// Виды получателей.
const (
	KindTelegram = "telegram"
	KindJSON     = "json"
	KindText     = "text"
)

const (
	telegramBase = "https://api.telegram.org"
	maxURLLen    = 2048
	maxDetail    = 300
	maxName      = 40
)

var (
	reToken = regexp.MustCompile(`^[0-9]{5,}:[A-Za-z0-9_-]{20,}$`)
	reChat  = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$`)
)

// Event — событие для отправки.
type Event struct {
	Type        string
	Subject     string    // имя туннеля или профиля
	Detail      string    // причина или текст ошибки
	Via         string    // login_*: туннель, через который пришли
	From        string    // failover_switch: прежний основной
	To          string    // failover_switch: новый основной
	Left, Total int64     // subscription_traffic: остаток и лимит, байты
	Until       time.Time // subscription_expiry: конец срока
	Time        time.Time
	// Suppressed — сколько событий перед этим не отправлено из-за ограничения частоты.
	Suppressed int
}

// ValidType сообщает, что t — тип события, о котором можно просить.
func ValidType(t string) bool {
	for _, x := range Types {
		if x == t {
			return true
		}
	}
	return false
}

// ValidateURL проверяет адрес приёма уведомлений. https:// — для любых адресов;
// http:// — только для IP-адресов частных сетей (LAN: ntfy, Home Assistant): в
// адресе бывает токен, и по открытой сети через интернет он уйти не должен.
func ValidateURL(raw string, allowLoopback bool) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("не указан адрес для уведомлений")
	}
	if len(raw) > maxURLLen {
		return nil, fmt.Errorf("адрес длиннее %d символов", maxURLLen)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("некорректный адрес для уведомлений")
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("в адресе не указан хост")
	}
	if u.User != nil {
		return nil, errors.New("логин и пароль в адресе не поддерживаются: токен кладут в путь или параметр адреса")
	}
	ip, ipErr := netip.ParseAddr(u.Hostname())
	if ipErr == nil && subfetch.AddrForbidden(ip, allowLoopback) {
		return nil, fmt.Errorf("адрес %s запрещён для уведомлений (loopback и link-local не допускаются)", ip)
	}
	switch u.Scheme {
	case "https":
	case "http":
		private := ipErr == nil && (ip.Unmap().IsPrivate() || (allowLoopback && ip.IsLoopback()))
		if !private {
			return nil, errors.New("http:// допустим только для IP-адреса локальной сети (например http://192.168.1.10:8080/…); для остальных адресов нужен https://")
		}
	default:
		return nil, errors.New("допустимы схемы https:// и (для локальной сети) http://")
	}
	return u, nil
}

// Validate проверяет настройки. Поля получателя проверяются, когда уведомления
// включены (выключенные можно сохранить недозаполненными).
func Validate(c store.Notify, allowLoopback bool) error {
	switch c.Kind {
	case KindTelegram, KindJSON, KindText:
	default:
		return errors.New("вид уведомлений: telegram, json или text")
	}
	switch c.Lang {
	case "", "ru", "en":
	default:
		return errors.New("язык уведомлений: ru или en")
	}
	if utf8.RuneCountInString(c.Name) > maxName || strings.ContainsFunc(c.Name, unicode.IsControl) {
		return fmt.Errorf("подпись: до %d символов, без управляющих", maxName)
	}
	if len(c.Token) > 200 || len(c.ChatID) > 64 || len(c.URL) > maxURLLen {
		return errors.New("слишком длинное значение токена, чата или адреса")
	}
	if len(c.Mute) > len(Types) {
		return errors.New("слишком длинный список отключённых событий")
	}
	for _, m := range c.Mute {
		if !ValidType(m) {
			return fmt.Errorf("неизвестный тип события «%s»", m)
		}
	}
	if !c.Enabled {
		return nil
	}
	if c.Kind == KindTelegram {
		if !reToken.MatchString(c.Token) {
			return errors.New("токен бота Telegram: вид 123456789:AA… (его выдаёт @BotFather)")
		}
		if !reChat.MatchString(c.ChatID) {
			return errors.New("чат Telegram: число (для групп со знаком минус) или @имя_канала")
		}
		return nil
	}
	_, err := ValidateURL(c.URL, allowLoopback)
	return err
}

// ---------- текст сообщений ----------

var texts = map[string]map[string]string{
	"ru": {
		TunnelDown:          "⚠ Туннель %s не работает%s",
		TunnelUp:            "✅ Туннель %s снова работает",
		FailoverSwitch:      "🔀 Основной туннель: %s → %s%s",
		NoTunnels:           "🛑 Нет исправных туннелей%s",
		SubscriptionError:   "⚠ Подписка %s: %s",
		SubscriptionTraffic: "📉 Подписка %s: осталось %s из %s",
		SubscriptionExpiry:  "📅 Подписка %s заканчивается %s",
		"traffic_out":       "🛑 Подписка %s: трафик закончился (лимит %s)",
		"expired":           "🛑 Подписка %s: срок истёк %s",
		GeoError:            "⚠ Базы geo не обновились: %s",
		NewVersion:          "⬆ Вышла версия awg31 %s (сейчас %s)",
		LoginNew:            "🔑 Вход в консоль с нового адреса: %s%s",
		LoginBrute:          "⛔ Подбор пароля: 5 неверных попыток с %s%s, вход с этого адреса закрыт на время",
		"via":               " (туннель %s)",
		Test:                "Проверка уведомлений: всё работает",
		"suppressed":        " (ещё %d событий не отправлено: слишком часто)",
	},
	"en": {
		TunnelDown:          "⚠ Tunnel %s is down%s",
		TunnelUp:            "✅ Tunnel %s is working again",
		FailoverSwitch:      "🔀 Primary tunnel: %s → %s%s",
		NoTunnels:           "🛑 No healthy tunnels%s",
		SubscriptionError:   "⚠ Subscription %s: %s",
		SubscriptionTraffic: "📉 Subscription %s: %s of %s left",
		SubscriptionExpiry:  "📅 Subscription %s ends on %s",
		"traffic_out":       "🛑 Subscription %s: no traffic left (limit %s)",
		"expired":           "🛑 Subscription %s expired on %s",
		GeoError:            "⚠ Geo databases were not updated: %s",
		NewVersion:          "⬆ awg31 %s is out (running %s)",
		LoginNew:            "🔑 Console sign-in from a new address: %s%s",
		LoginBrute:          "⛔ Password guessing: 5 wrong attempts from %s%s, sign-in from this address is blocked for a while",
		"via":               " (tunnel %s)",
		Test:                "Notification test: everything works",
		"suppressed":        " (%d more events were not sent: too frequent)",
	},
}

// clean убирает управляющие символы и обрезает строку: детали приходят из
// ответов чужих серверов и ошибок сети.
func clean(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > limit {
		r := []rune(s)
		s = string(r[:limit]) + "…"
	}
	return s
}

func suffix(prefix, detail string) string {
	if detail == "" {
		return ""
	}
	return prefix + detail
}

// detailText — причина события, очищенная и (для английских уведомлений)
// переведённая: причины приходят из пакетов по-русски (english.Text).
func detailText(c store.Notify, ev Event) string {
	d := ev.Detail
	if c.Lang == "en" {
		d = english.Text(d)
	}
	return clean(d, maxDetail)
}

// size — объём трафика в тех же единицах, что в консоли.
func size(n int64, lang string) string {
	units := []string{"МиБ", "ГиБ", "ТиБ"}
	if lang == "en" {
		units = []string{"MiB", "GiB", "TiB"}
	}
	v, i := float64(n)/(1<<20), 0
	for v >= 1024 && i < len(units)-1 {
		v, i = v/1024, i+1
	}
	s := strconv.FormatFloat(v, 'f', 1, 64)
	if s = strings.TrimSuffix(s, ".0"); lang != "en" {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s + " " + units[i]
}

// Format строит текст сообщения.
func Format(c store.Notify, ev Event) string {
	lang := c.Lang
	if lang != "en" {
		lang = "ru"
	}
	tpl := texts[lang]
	subj, detail := clean(ev.Subject, 64), detailText(c, ev)
	dash := func(s string) string {
		if s = clean(s, 64); s == "" {
			return "—"
		}
		return s
	}
	var text string
	switch ev.Type {
	case TunnelDown:
		text = fmt.Sprintf(tpl[ev.Type], subj, suffix(": ", detail))
	case TunnelUp:
		text = fmt.Sprintf(tpl[ev.Type], subj)
	case FailoverSwitch:
		why := ""
		if detail != "" {
			why = " (" + detail + ")"
		}
		text = fmt.Sprintf(tpl[ev.Type], dash(ev.From), dash(ev.To), why)
	case NoTunnels:
		text = fmt.Sprintf(tpl[ev.Type], suffix(": ", detail))
	case SubscriptionError:
		text = fmt.Sprintf(tpl[ev.Type], subj, detail)
	case SubscriptionTraffic:
		if ev.Left <= 0 {
			text = fmt.Sprintf(tpl["traffic_out"], subj, size(ev.Total, lang))
		} else {
			text = fmt.Sprintf(tpl[ev.Type], subj, size(ev.Left, lang), size(ev.Total, lang))
		}
	case SubscriptionExpiry:
		key, day := ev.Type, "02.01.2006"
		if !ev.Until.After(ev.Time) {
			key = "expired"
		}
		if lang == "en" {
			day = "2006-01-02"
		}
		text = fmt.Sprintf(tpl[key], subj, ev.Until.Format(day))
	case GeoError:
		text = fmt.Sprintf(tpl[ev.Type], detail)
	case NewVersion:
		text = fmt.Sprintf(tpl[ev.Type], dash(ev.To), dash(ev.From))
	case LoginNew, LoginBrute:
		via := ""
		if v := clean(ev.Via, 64); v != "" {
			via = fmt.Sprintf(tpl["via"], v)
		}
		if ev.Type == LoginNew {
			via += suffix(", ", detail)
		}
		text = fmt.Sprintf(tpl[ev.Type], subj, via)
	case Test:
		text = tpl[Test]
	default:
		text = clean(ev.Type+" "+subj+" "+detail, maxDetail)
	}
	if ev.Suppressed > 0 {
		text += fmt.Sprintf(tpl["suppressed"], ev.Suppressed)
	}
	if name := clean(c.Name, maxName); name != "" {
		text = "[" + name + "] " + text
	}
	return text
}

// ---------- отправка ----------

// Status — состояние отправки для интерфейса.
type Status struct {
	LastAttempt time.Time `json:"last_attempt,omitempty"`
	LastOK      time.Time `json:"last_ok,omitempty"`
	LastEvent   string    `json:"last_event,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
	Sent        int       `json:"sent"`
	Failed      int       `json:"failed"`
	Dropped     int       `json:"dropped"`    // очередь переполнена
	Suppressed  int       `json:"suppressed"` // не отправлено из-за ограничения частоты
}

// Notifier отправляет уведомления. Notify не блокирует: событие попадает в
// небольшую очередь, а отправляет её Run. Частота ограничена (всплеск Burst
// сообщений, затем по одному в Refill), чтобы сбойный туннель не засыпал чат.
type Notifier struct {
	Store *store.Store
	Logf  func(format string, args ...any)

	// Настройки ниже необязательны; нули означают значения по умолчанию.
	Burst      int           // 10
	Refill     time.Duration // 30 с на одно сообщение
	Timeout    time.Duration // 15 с на попытку
	RetryDelay time.Duration // 3 с до повторной попытки

	// AllowLoopback и TelegramBase нужны только тестам.
	AllowLoopback bool
	TelegramBase  string
	Now           func() time.Time

	once       sync.Once
	queue      chan Event
	mu         sync.Mutex
	tokens     float64
	last       time.Time
	suppressed int
	st         Status
}

func (n *Notifier) init() {
	n.once.Do(func() {
		n.queue = make(chan Event, 64)
		if n.Burst <= 0 {
			n.Burst = 10
		}
		if n.Refill <= 0 {
			n.Refill = 30 * time.Second
		}
		if n.Timeout <= 0 {
			n.Timeout = 15 * time.Second
		}
		if n.RetryDelay <= 0 {
			n.RetryDelay = 3 * time.Second
		}
		if n.Now == nil {
			n.Now = time.Now
		}
		n.tokens = float64(n.Burst)
		n.last = n.Now()
	})
}

func (n *Notifier) logf(format string, args ...any) {
	if n.Logf != nil {
		n.Logf(format, args...)
	}
}

func muted(c store.Notify, t string) bool {
	for _, m := range c.Mute {
		if m == t {
			return true
		}
	}
	return false
}

// Notify ставит событие в очередь, если уведомления включены, тип события не
// отключён и лимит частоты не исчерпан. Не блокирует и не возвращает ошибок.
func (n *Notifier) Notify(ev Event) {
	if n == nil {
		return
	}
	n.init()
	cfg := n.Store.Snapshot().NotifySettings()
	if !cfg.Enabled || ev.Type == Test || muted(cfg, ev.Type) {
		return
	}
	now := n.Now()
	if ev.Time.IsZero() {
		ev.Time = now
	}
	n.mu.Lock()
	n.tokens = min(float64(n.Burst), n.tokens+float64(now.Sub(n.last))/float64(n.Refill))
	n.last = now
	if n.tokens < 1 {
		n.suppressed++
		n.st.Suppressed++
		n.mu.Unlock()
		return
	}
	n.tokens--
	ev.Suppressed, n.suppressed = n.suppressed, 0
	n.mu.Unlock()
	select {
	case n.queue <- ev:
	default:
		n.mu.Lock()
		n.st.Dropped++
		n.suppressed += ev.Suppressed
		n.mu.Unlock()
	}
}

// Run отправляет события из очереди, пока ctx не отменён.
func (n *Notifier) Run(ctx context.Context) {
	n.init()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-n.queue:
			n.deliver(ctx, ev)
		}
	}
}

func (n *Notifier) deliver(ctx context.Context, ev Event) {
	cfg := n.Store.Snapshot().NotifySettings()
	if !cfg.Enabled {
		return // настройки изменили, пока событие ждало
	}
	err := n.attempt(ctx, cfg, ev)
	if err != nil && retryable(err) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(n.RetryDelay):
			err = n.attempt(ctx, cfg, ev)
		}
	}
	if err != nil {
		n.logf("notify: %s not sent: %v", ev.Type, err)
	}
}

// attempt — одна попытка с записью результата в состояние.
func (n *Notifier) attempt(ctx context.Context, cfg store.Notify, ev Event) error {
	err := n.Send(ctx, cfg, ev)
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.Now()
	n.st.LastAttempt, n.st.LastEvent = now, ev.Type
	if err != nil {
		n.st.Failed++
		n.st.LastError = err.Error()
		return err
	}
	n.st.Sent++
	n.st.LastOK, n.st.LastError = now, ""
	return nil
}

// SendTest отправляет проверочное сообщение с этими настройками и записывает
// результат в состояние (кнопка «Проверить» в интерфейсе).
func (n *Notifier) SendTest(ctx context.Context, cfg store.Notify) error {
	n.init()
	return n.attempt(ctx, cfg, Event{Type: Test, Time: n.Now()})
}

// Status возвращает состояние отправки.
func (n *Notifier) Status() Status {
	n.init()
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.st
}

// httpError — ответ получателя с неуспешным кодом.
type httpError struct {
	code int
	msg  string
}

func (e *httpError) Error() string {
	if e.msg != "" {
		return fmt.Sprintf("HTTP %d: %s", e.code, e.msg)
	}
	return fmt.Sprintf("HTTP %d", e.code)
}

func retryable(err error) bool {
	var he *httpError
	if errors.As(err, &he) {
		return he.code >= 500 || he.code == http.StatusTooManyRequests
	}
	return !errors.Is(err, context.Canceled)
}

type jsonPayload struct {
	Event      string `json:"event"`
	Subject    string `json:"subject,omitempty"`
	Detail     string `json:"detail,omitempty"`
	From       string `json:"from,omitempty"`
	To         string `json:"to,omitempty"`
	Host       string `json:"host,omitempty"`
	Time       string `json:"time"`
	Suppressed int    `json:"suppressed,omitempty"`
	// text — для Slack, Mattermost, Google Chat; content — для Discord.
	Text    string `json:"text"`
	Content string `json:"content"`
}

// build собирает запрос; host — имя сервера для сообщений об ошибках.
func (n *Notifier) build(ctx context.Context, cfg store.Notify, ev Event) (req *http.Request, host string, err error) {
	text := Format(cfg, ev)
	var target string
	var body []byte
	ctype := "application/json"
	switch cfg.Kind {
	case KindTelegram:
		base := n.TelegramBase
		if base == "" {
			base = telegramBase
		}
		target = base + "/bot" + cfg.Token + "/sendMessage"
		body, err = json.Marshal(map[string]any{"chat_id": cfg.ChatID, "text": text, "disable_web_page_preview": true})
	case KindJSON:
		target = cfg.URL
		ts := ev.Time
		if ts.IsZero() {
			ts = n.Now()
		}
		body, err = json.Marshal(jsonPayload{Event: ev.Type, Subject: clean(ev.Subject, 64), Detail: detailText(cfg, ev),
			From: clean(ev.From, 64), To: clean(ev.To, 64), Host: clean(cfg.Name, maxName), Time: ts.UTC().Format(time.RFC3339),
			Suppressed: ev.Suppressed, Text: text, Content: text})
	case KindText:
		target, body, ctype = cfg.URL, []byte(text), "text/plain; charset=utf-8"
	default:
		return nil, "", errors.New("неизвестный вид уведомлений")
	}
	if err != nil {
		return nil, "", err
	}
	if cfg.Kind != KindTelegram {
		if _, err := ValidateURL(target, n.AllowLoopback); err != nil {
			return nil, "", err
		}
	}
	u, err := url.Parse(target)
	if err != nil {
		return nil, "", errors.New("некорректный адрес для уведомлений")
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, "", errors.New("некорректный адрес для уведомлений")
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("User-Agent", "awg31")
	return req, u.Host, nil
}

// Send отправляет одно сообщение (одна попытка). Ошибка не содержит ни URL, ни токена.
func (n *Notifier) Send(ctx context.Context, cfg store.Notify, ev Event) error {
	n.init()
	req, host, err := n.build(ctx, cfg, ev)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: n.Timeout,
		Transport: &http.Transport{
			DialContext:         subfetch.GuardedDialer(n.AllowLoopback, "уведомлений").DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
			DisableKeepAlives:   true,
			Proxy:               nil,
		},
		// POST с перенаправлением ушёл бы на адрес, которого администратор не вводил
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return subfetch.ExplainNet(host, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	he := &httpError{code: resp.StatusCode}
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		he.msg = "перенаправления не выполняются, укажите конечный адрес"
	case cfg.Kind == KindTelegram:
		// Telegram объясняет отказ в поле description («chat not found», «Unauthorized»)
		var r struct {
			Description string `json:"description"`
		}
		if json.Unmarshal(raw, &r) == nil {
			he.msg = clean(r.Description, 120)
		}
	}
	return fmt.Errorf("сервер %s: %w", host, he)
}
