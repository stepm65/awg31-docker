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
func (s *Store) httpClient(timeout time.Duration, allowHTTP bool) *http.Client {
	c := &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext:         subfetch.GuardedDialer(s.AllowLoopback, "списков").DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
		DisableKeepAlives:   true,
		Proxy:               nil,
	}}
	if s.Client != nil { // тесты
		cp := *s.Client
		c = &cp
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("слишком много перенаправлений")
		}
		return ValidURL(req.URL.String(), allowHTTP)
	}
	return c
}
