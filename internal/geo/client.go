package geo

import (
	"errors"
	"net/http"
	"time"

	"awg31/internal/subfetch"
)

// httpClient — клиент для баз и значков. Проверяется не только введённый адрес, но и каждый
// переход по перенаправлению: иначе сервер списков мог бы увести запрос на открытый HTTP или на
// службы самого контейнера (loopback, link-local).
// via — идти через туннель, а не напрямую (nil — напрямую).
func (s *Store) httpClient(timeout time.Duration, allowHTTP bool, via *Route) *http.Client {
	dial := subfetch.GuardedDialer(s.AllowLoopback, "списков").DialContext
	if via != nil {
		dial = via.Dial
	}
	c := &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext:         dial,
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
		DisableKeepAlives:   true,
		Proxy:               nil,
	}}
	if s.Client != nil && via == nil { // тесты
		cp := *s.Client
		c = &cp
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return refused{errors.New("слишком много перенаправлений")}
		}
		if err := ValidURL(req.URL.String(), allowHTTP); err != nil {
			return refused{err}
		}
		return nil
	}
	return c
}

// refused — запрос отклонили мы сами (адрес или перенаправление): повторять его незачем.
type refused struct{ error }

func (r refused) Unwrap() error { return r.error }

func isRefused(err error) bool {
	var r refused
	var f subfetch.ForbiddenError
	return errors.As(err, &r) || errors.As(err, &f)
}
