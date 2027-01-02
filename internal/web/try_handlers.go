package web

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"strings"
	"time"

	"awg31/internal/conf"
	"awg31/internal/subfetch"
	"awg31/internal/tunnel"
)

// traceURLs — кто скажет, с каким адресом мы вышли в интернет: «ip=…» или просто адрес.
var traceURLs = []string{"https://www.cloudflare.com/cdn-cgi/trace", "https://api.ipify.org"}

// handleCheckConfig поднимает конфиг на время, смотрит, отвечает ли сервер и есть ли через него интернет, и
// убирает туннель. Ничего не сохраняет.
func (s *Server) handleCheckConfig(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		Content string `json:"content"`
		Force   bool   `json:"force"` // ключ занят рабочим туннелем, но проверить всё равно
	}
	if !decode(w, r, &in, conf.MaxSize+4096) {
		return
	}
	if _, err := conf.Parse(in.Content); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if name := s.cfg.Tunnels.SameKey(in.Content); name != "" && !in.Force {
		writeJSON(w, http.StatusOK, map[string]any{"state": "same", "tunnel": name})
		return
	}
	ctx, cancel := timeout(r, 60*time.Second)
	defer cancel()
	out := map[string]any{}
	res, err := s.cfg.Tunnels.Try(ctx, in.Content, func(ctx context.Context, res tunnel.TryResult, dial tunnel.DialFunc) {
		if !res.Routed {
			out["net"] = "part"
			return
		}
		out["net"] = "none"
		if ip, ping, ok := outside(ctx, dial, s.speed.loopback); ok {
			out["net"], out["ip"], out["ping_ms"] = "ok", ip, max(ping.Milliseconds(), 1)
		}
	})
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, tunnel.ErrTryBusy) {
			code = http.StatusConflict
		}
		writeErr(w, code, err.Error())
		return
	}
	s.cfg.Logf("config check: server %s, internet %v; nothing is saved", res.State, out["net"])
	out["state"], out["endpoint"], out["took_ms"], out["allowed"] = res.State, res.Endpoint, res.Took.Milliseconds(), res.Allowed
	writeJSON(w, http.StatusOK, out)
}

// outside узнаёт внешний адрес через dial и время ответа.
func outside(ctx context.Context, dial tunnel.DialFunc, loopback bool) (ip string, ping time.Duration, ok bool) {
	check := func(a string) error { return subfetch.CheckAddr(a, loopback, "проверки") }
	for _, u := range traceURLs {
		c, cancel := context.WithTimeout(ctx, 7*time.Second)
		tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) { return dial(ctx, addr, check) }}
		req, err := http.NewRequestWithContext(c, http.MethodGet, u, nil)
		if err == nil {
			var at time.Time
			req = req.WithContext(httptrace.WithClientTrace(c, &httptrace.ClientTrace{
				WroteRequest:         func(httptrace.WroteRequestInfo) { at = time.Now() },
				GotFirstResponseByte: func() { ping = time.Since(at) },
			}))
			if resp, err := tr.RoundTrip(req); err == nil {
				raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
				for _, l := range strings.Split(string(raw), "\n") {
					if a, err := netip.ParseAddr(strings.TrimSpace(strings.TrimPrefix(l, "ip="))); err == nil {
						ip, ok = a.String(), true
						break
					}
				}
			}
		}
		cancel()
		if ok {
			return ip, ping, true
		}
	}
	return "", 0, false
}
