// Package subfetch скачивает конфиг по URL подписки, не позволяя открытый HTTP,
// молчаливое отключение проверки TLS и обращение к loopback/link-local адресам.
package subfetch

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// MaxBody — максимальный размер ответа.
const MaxBody = 1 << 20

// Options — параметры загрузки.
// Usage — заголовок Subscription-Userinfo (и Profile-Title), которым панель
// awg31-installer 1.3+ и другие серверы подписок сообщают трафик, лимит и срок.
type Usage struct {
	Upload, Download, Total, Expire int64
	Title                           string
}

// ParseUsage разбирает «upload=1; download=2; total=0; expire=0». Неизвестные ключи
// пропускаются, отрицательные и нечисловые значения считаются отсутствующими.
// ok=false — заголовка нет или в нём нет ни одного известного ключа.
func ParseUsage(h http.Header) (Usage, bool) {
	var u Usage
	v := h.Get("Subscription-Userinfo")
	if v == "" {
		return u, false
	}
	seen := false
	for _, part := range strings.Split(v, ";") {
		k, val, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
		if err != nil || n < 0 {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "upload":
			u.Upload, seen = n, true
		case "download":
			u.Download, seen = n, true
		case "total":
			u.Total, seen = n, true
		case "expire":
			u.Expire, seen = n, true
		}
	}
	if !seen {
		return Usage{}, false
	}
	t := strings.TrimSpace(h.Get("Profile-Title"))
	if strings.HasPrefix(t, "base64:") { // так его пишут некоторые серверы; для карточки не нужен
		t = ""
	}
	if len(t) > 64 || !utf8.ValidString(t) {
		t = ""
	}
	u.Title = t
	return u, true
}

type Options struct {
	URL   string
	Token string // отправляется как Authorization: Bearer, а не в URL
	// PinSHA256 — отпечаток сервера: либо SHA-256 листового сертификата (64 hex),
	// либо SHA-256 его открытого ключа в формате curl «sha256//base64» (так его
	// выдаёт панель amneziawg31-installer). Если задан, он заменяет проверку
	// цепочки (удобно для самоподписанных сертификатов).
	PinSHA256 string
	// InsecureTLS отключает проверку сертификата. Только явным решением оператора.
	InsecureTLS bool
	// AllowHTTP разрешает схему http:// (только явным решением оператора).
	AllowHTTP bool
	// AllowLoopback разрешает loopback-адреса (нужно только в тестах).
	AllowLoopback bool
	// DeviceID — постоянный идентификатор этого устройства (store.DeviceID). Если
	// задан, в заголовке DeviceHeader уходит не он сам, а его хэш с токеном ссылки
	// (DeviceDigest): панель запоминает хэш у первого забравшего конфиг и отдаёт
	// другим устройствам 409. Пустой — заголовка нет, привязки нет.
	DeviceID string
	Timeout  time.Duration
	// OnUsage вызывается на каждый полученный ответ сервера (любой код): со сведениями
	// из Subscription-Userinfo или с ok=false, если их нет.
	OnUsage func(u Usage, ok bool)
}

// DeviceHeader — заголовок, в котором роутер сообщает панели свой идентификатор
// (так делает и awg-sub.sh панели, начиная с 0.33).
const DeviceHeader = "X-AWG31-Device"

// DeviceDigest — значение заголовка DeviceHeader: SHA-256 от «<ID устройства> <токен>»
// в hex (64 символа). Токен ссылки входит в хэш, чтобы одно устройство не узнавалось
// по заголовку у разных ссылок; берётся последний сегмент пути (у панели это
// /sub/<интерфейс>/<токен>), а не весь URL: смена адреса панели при том же токене
// не должна рвать привязку.
func DeviceDigest(deviceID string, u *url.URL) string {
	salt := strings.Trim(u.Path, "/")
	if i := strings.LastIndex(salt, "/"); i >= 0 {
		salt = salt[i+1:]
	}
	sum := sha256.Sum256([]byte(deviceID + " " + salt))
	return hex.EncodeToString(sum[:])
}

// spkiPrefix — префикс пина открытого ключа, как у curl --pinnedpubkey.
const spkiPrefix = "sha256//"

// NormalizePin приводит отпечаток к каноническому виду: 64 hex-символа в нижнем
// регистре (сертификат) или «sha256//» + base64 от 32 байт (открытый ключ).
func NormalizePin(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if len(s) >= len(spkiPrefix) && strings.EqualFold(s[:len(spkiPrefix)], spkiPrefix) {
		raw, err := base64.StdEncoding.DecodeString(s[len(spkiPrefix):])
		if err != nil || len(raw) != sha256.Size {
			return "", errors.New("пин sha256//… должен содержать base64 от 32 байт (SHA-256 открытого ключа)")
		}
		return spkiPrefix + base64.StdEncoding.EncodeToString(raw), nil
	}
	s = strings.ToLower(strings.NewReplacer(":", "", " ", "", "-", "").Replace(s))
	if len(s) != 64 {
		return "", errors.New("отпечаток SHA-256 должен содержать 64 hex-символа (или иметь вид sha256//base64)")
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", errors.New("отпечаток SHA-256 должен быть шестнадцатеричным")
	}
	return s, nil
}

// pinMatches сверяет сертификат сервера с каноническим пином.
func pinMatches(pin string, cert *x509.Certificate) bool {
	var got string
	if strings.HasPrefix(pin, spkiPrefix) {
		sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
		got = spkiPrefix + base64.StdEncoding.EncodeToString(sum[:])
	} else {
		sum := sha256.Sum256(cert.Raw)
		got = hex.EncodeToString(sum[:])
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(pin)) == 1
}

// MaskURL скрывает секретную часть ссылки подписки: у панели токен лежит прямо в
// пути (/sub/awg0/<токен>), поэтому весь URL — секрет. Остаются схема, хост и
// короткие сегменты пути; длинные сегменты и строка запроса заменяются точками.
func MaskURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	segs := strings.Split(u.Path, "/")
	last := -1
	for i, seg := range segs {
		if seg != "" {
			last = i
		}
	}
	for i, seg := range segs {
		// Токен панели лежит в последнем сегменте пути, каким бы коротким он
		// ни был; длинные сегменты скрываются где бы они ни стояли.
		if i == last || len(seg) >= 16 {
			segs[i] = "••••••"
		}
	}
	out := u.Scheme + "://" + u.Host + strings.Join(segs, "/")
	if u.RawQuery != "" {
		out += "?••••"
	}
	return out
}

// sameServer сообщает, что оба URL ведут на один и тот же сервер: имя (без учёта
// регистра) и порт совпадают, при этом порт по умолчанию для схемы равен явному.
func sameServer(a, b *url.URL) bool {
	hostPort := func(u *url.URL) string {
		port := u.Port()
		if port == "" {
			port = "443"
			if u.Scheme == "http" {
				port = "80"
			}
		}
		return strings.ToLower(u.Hostname()) + ":" + port
	}
	return hostPort(a) == hostPort(b)
}

// StatusError — ответ сервера подписки с неожиданным кодом.
type StatusError struct {
	Code int
	Host string
}

func (e *StatusError) Error() string {
	switch e.Code {
	case http.StatusForbidden:
		return fmt.Sprintf("сервер %s: клиент отключён в панели (HTTP 403)", e.Host)
	case http.StatusNotFound:
		return fmt.Sprintf("сервер %s: ссылка подписки недействительна или перевыпущена (HTTP 404), запросите новую", e.Host)
	case http.StatusConflict:
		return fmt.Sprintf("сервер %s: ссылка привязана к другому устройству (HTTP 409); если это устройство заменено, отвяжите ссылку в панели (страница клиента, «Отвязать») или получите новую", e.Host)
	case http.StatusTooManyRequests:
		return fmt.Sprintf("сервер %s: слишком частые запросы (HTTP 429), повторите позже", e.Host)
	}
	return fmt.Sprintf("сервер %s ответил HTTP %d", e.Host, e.Code)
}

// ValidateURL проверяет URL подписки.
func ValidateURL(raw string, allowHTTP bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("некорректный URL: %w", err)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowHTTP {
			return nil, errors.New("подписки по открытому HTTP запрещены: приватный ключ и токен ушли бы по сети без шифрования (используйте https:// или ALLOW_INSECURE_SUBSCRIPTIONS=on)")
		}
	default:
		return nil, errors.New("допустима только схема https://")
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("в URL не указан хост")
	}
	if u.User != nil {
		return nil, errors.New("логин и пароль в URL не поддерживаются: используйте поле токена")
	}
	return u, nil
}

func forbidden(ip netip.Addr, allowLoopback bool) bool {
	ip = ip.Unmap()
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return true
	}
	return ip.IsLoopback() && !allowLoopback
}

// AddrForbidden сообщает, что исходящие запросы (подписки, уведомления) на этот
// адрес запрещены: loopback, link-local (там же метаданные облака), unspecified и multicast.
func AddrForbidden(ip netip.Addr, allowLoopback bool) bool { return forbidden(ip, allowLoopback) }

// GuardedDialer возвращает dialer, который проверяет реальный адрес соединения
// (после разрешения имени), поэтому подмена DNS (rebinding) запрет не обходит.
// purpose подставляется в сообщение об ошибке («подписок», «уведомлений»).
func GuardedDialer(allowLoopback bool, purpose string) *net.Dialer {
	return &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error { return CheckAddr(address, allowLoopback, purpose) },
	}
}

// ForbiddenError — соединение с этим адресом запрещено: повторять запрос незачем.
type ForbiddenError string

func (e ForbiddenError) Error() string { return string(e) }

// CheckAddr проверяет адрес соединения «IP:порт» (см. GuardedDialer).
func CheckAddr(address string, allowLoopback bool, purpose string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if forbidden(ip, allowLoopback) {
		return ForbiddenError(fmt.Sprintf("адрес %s запрещён для %s", ip, purpose))
	}
	return nil
}

// ExplainNet оформляет сетевую ошибку запроса к host: убирает из неё полный URL
// (в нём может быть токен) и добавляет подсказку, что проверить.
func ExplainNet(host string, err error) error { return explain(host, stripURL(err)) }

// Fetch скачивает конфиг. etag — предыдущий ETag для условного запроса.
// Возвращает тело, новый ETag и признак «не изменилось».
func Fetch(ctx context.Context, o Options, etag string) (body, newETag string, notModified bool, err error) {
	u, err := ValidateURL(o.URL, o.AllowHTTP)
	if err != nil {
		return "", "", false, err
	}
	pin, err := NormalizePin(o.PinSHA256)
	if err != nil {
		return "", "", false, err
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	switch {
	case pin != "":
		tlsCfg.InsecureSkipVerify = true // доверие даёт отпечаток, а не цепочка
		tlsCfg.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("сервер не прислал сертификат")
			}
			if !pinMatches(pin, cs.PeerCertificates[0]) {
				return errors.New("отпечаток сертификата не совпадает с ожидаемым")
			}
			return nil
		}
	case o.InsecureTLS:
		tlsCfg.InsecureSkipVerify = true
	}

	dialer := GuardedDialer(o.AllowLoopback, "подписок")
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:         dialer.DialContext,
			TLSClientConfig:     tlsCfg,
			TLSHandshakeTimeout: 10 * time.Second,
			DisableKeepAlives:   true,
			Proxy:               nil,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("слишком много перенаправлений")
			}
			if req.URL.Scheme != "https" && !o.AllowHTTP {
				return errors.New("перенаправление на открытый HTTP запрещено")
			}
			// Go переносит собственные заголовки на любой хост; хэш устройства
			// предназначен только серверу подписки.
			if !sameServer(req.URL, via[0].URL) {
				req.Header.Del(DeviceHeader)
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", "", false, err
	}
	req.Header.Set("User-Agent", "awg31")
	req.Header.Set("Accept", "text/plain")
	if o.Token != "" {
		req.Header.Set("Authorization", "Bearer "+o.Token)
	}
	if o.DeviceID != "" {
		req.Header.Set(DeviceHeader, DeviceDigest(o.DeviceID, u))
	}
	if e := strings.Trim(strings.TrimSpace(etag), `"`); e != "" {
		req.Header.Set("If-None-Match", `"`+e+`"`)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", "", false, explain(u.Host, stripURL(err))
	}
	defer resp.Body.Close()
	// трафик и срок приходят и с 304, и с 403 (клиент выключен: лимит или срок вышли)
	if o.OnUsage != nil {
		us, ok := ParseUsage(resp.Header)
		o.OnUsage(us, ok)
	}
	// запрос отменили, пока шёл ответ: результат уже никому не нужен, и отмена
	// должна дойти до вызывающего как отмена, а не как «пустой ответ»
	if err := req.Context().Err(); err != nil {
		return "", "", false, err
	}

	if resp.StatusCode == http.StatusNotModified {
		return "", etag, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", false, &StatusError{Code: resp.StatusCode, Host: u.Host}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return "", "", false, fmt.Errorf("ошибка чтения ответа: %w", stripURL(err))
	}
	if len(raw) > MaxBody {
		return "", "", false, fmt.Errorf("ответ больше %d КиБ", MaxBody>>10)
	}
	if err := req.Context().Err(); err != nil {
		return "", "", false, err
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", "", false, errors.New("сервер вернул пустой ответ")
	}
	return text + "\n", strings.Trim(resp.Header.Get("ETag"), `" `), false, nil
}

// explain оформляет сетевую ошибку запроса: к исходному тексту добавляется подсказка,
// что проверить. Сама ошибка остаётся в цепочке (errors.Is/As работают).
func explain(host string, err error) error {
	if h := hint(err); h != "" {
		return fmt.Errorf("запрос к %s не удался: %w (%s)", host, err, h)
	}
	return fmt.Errorf("запрос к %s не удался: %w", host, err)
}

// hint — пояснение к типичным сбоям сети; пустая строка, если добавить нечего.
func hint(err error) string {
	const noNet = "проверьте, что у контейнера есть выход в интернет (на MikroTik — masquerade для адреса контейнера в srcnat) и работает DNS"
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.Canceled):
		return "запрос прерван, не дождавшись ответа: страницу обновили или закрыли, либо контейнер не смог связаться с сервером; " + noNet
	case errors.As(err, &dnsErr):
		return "не удалось найти адрес сервера по имени; " + noNet
	case errors.Is(err, syscall.ECONNREFUSED):
		return "сервер отказал в соединении: проверьте адрес и порт ссылки"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "до сервера нет маршрута; " + noNet
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return "сервер не ответил вовремя; " + noNet + ", а сервер доступен с адреса вашего роутера"
	}
	return ""
}

// stripURL убирает из ошибки url.Error полный URL (в нём может быть токен в пути).
func stripURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// PinMatches проверяет сертификат по нормализованному пину (sha256//… или hex).
func PinMatches(pin string, cert *x509.Certificate) bool { return pinMatches(pin, cert) }
