package web

import (
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"awg31/internal/auth"
	"awg31/internal/conf"
	"awg31/internal/notify"
	"awg31/internal/store"
)

// agentName называет программу и систему по User-Agent: только известные имена, потому что строку
// присылает сам клиент, а она попадает в список сеансов и в уведомления.
func agentName(ua string) string {
	pick := func(list [][2]string) string {
		for _, x := range list {
			if strings.Contains(ua, x[0]) {
				return x[1]
			}
		}
		return ""
	}
	// порядок важен: Edge и Opera называют себя ещё и Chrome, а Chrome — Safari
	br := pick([][2]string{{"YaBrowser/", "Yandex Browser"}, {"Edg", "Edge"}, {"OPR/", "Opera"}, {"SamsungBrowser/", "Samsung Internet"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"},
		{"CriOS/", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}, {"curl/", "curl"}})
	os := pick([][2]string{{"Android", "Android"}, {"iPhone", "iOS"}, {"iPad", "iPadOS"}, {"Windows", "Windows"}, {"Mac OS X", "macOS"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}})
	return strings.Trim(br+", "+os, ", ")
}

func (s *Server) client(r *http.Request) auth.Client {
	return auth.Client{Agent: agentName(r.UserAgent()), IP: s.clientIP(r), Via: s.tunnelOf(r)}
}

// tunnelOf — имя туннеля, через который пришёл запрос: обратились к адресу туннеля или пришли из его
// сети. Если подходит несколько туннелей, имя не называется.
func (s *Server) tunnelOf(r *http.Request) string {
	from, err := netip.ParseAddr(s.clientIP(r))
	if err != nil {
		return ""
	}
	from = from.Unmap()
	var to netip.Addr
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		if ap, err := netip.ParseAddrPort(a.String()); err == nil {
			to = ap.Addr().Unmap()
		}
	}
	names, _ := s.cfg.Store.ListProfiles()
	found := []string{}
	for _, n := range names {
		text, err := s.cfg.Store.ReadProfile(n)
		if err != nil {
			continue
		}
		c, err := conf.Parse(text)
		if err != nil {
			continue
		}
		for _, x := range c.Summary().Addresses {
			p, err := netip.ParsePrefix(x)
			if err != nil {
				continue
			}
			if p.Addr() == to { // адрес самого туннеля: другого пути к нему нет
				return n
			}
			if p.Addr().Is4() && p.Bits() > 24 { // клиенту обычно выдают /32 из сети сервера
				p = netip.PrefixFrom(p.Addr(), 24)
			}
			if p.Contains(from) && !slices.Contains(found, n) {
				found = append(found, n)
			}
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return ""
}

// maxLoginSeen — сколько адресов входа помнить.
const maxLoginSeen = 50

// noteLogin запоминает адрес входа и сообщает, если с него ещё не входили.
func (s *Server) noteLogin(r *http.Request, tell bool) {
	c := s.client(r)
	key := limitKey(c.IP)
	seen := s.cfg.Store.Snapshot().LoginSeen
	if len(seen) > 0 && seen[0] == key {
		return // обычный случай: лишний раз на флеш-память не пишем
	}
	known := slices.Contains(seen, key)
	if err := s.cfg.Store.Update(func(st *store.State) error {
		list := append([]string{key}, slices.DeleteFunc(st.LoginSeen, func(x string) bool { return x == key })...)
		st.LoginSeen = list[:min(len(list), maxLoginSeen)]
		return nil
	}); err != nil {
		s.cfg.Logf("sign-in address not saved: %v", err)
	}
	if !known && tell {
		s.cfg.Logf("sign-in from a new address, ip=%s", c.IP)
		s.cfg.Notify.Notify(notify.Event{Type: notify.LoginNew, Subject: c.IP, Via: c.Via, Detail: c.Agent})
	}
}

// noteBrute сообщает о подборе пароля: об одном адресе не чаще раза в час, всего не чаще раза в пять
// минут. Иначе подбор вытеснил бы остальные уведомления: их частота ограничена.
func (s *Server) noteBrute(r *http.Request, key string) {
	now := time.Now()
	s.bruteMu.Lock()
	for k, at := range s.bruteKey {
		if now.Sub(at) > time.Hour {
			delete(s.bruteKey, k)
		}
	}
	_, told := s.bruteKey[key]
	if told || now.Sub(s.bruteAt) < 5*time.Minute {
		s.bruteMu.Unlock()
		return
	}
	s.bruteAt, s.bruteKey[key] = now, now
	s.bruteMu.Unlock()
	c := s.client(r)
	s.cfg.Notify.Notify(notify.Event{Type: notify.LoginBrute, Subject: c.IP, Via: c.Via})
}

type sessionView struct {
	ID      string    `json:"id"`
	Current bool      `json:"current"`
	Agent   string    `json:"agent"`
	IP      string    `json:"ip"`
	Tunnel  string    `json:"tunnel,omitempty"`
	Created time.Time `json:"created"`
	Seen    time.Time `json:"seen"`
}

func (s *Server) sessionToken(r *http.Request) string {
	c, err := r.Cookie(s.cookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request, _ string) {
	out := []sessionView{}
	for _, x := range s.cfg.Sessions.List(s.sessionToken(r)) {
		out = append(out, sessionView{x.ID, x.Current, x.Client.Agent, x.Client.IP, x.Client.Via, x.Created, x.Seen})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out, "idle": s.cfg.Store.Snapshot().IdleMin})
}

// handlePutIdle — через сколько минут без действий заканчивать сеансы (0 — только через 24 часа).
func (s *Server) handlePutIdle(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		Min int `json:"min"`
	}
	if !decode(w, r, &in, 256) {
		return
	}
	if !slices.Contains(store.IdleChoices, in.Min) {
		writeErr(w, http.StatusBadRequest, "недопустимое время бездействия")
		return
	}
	if err := s.cfg.Store.Update(func(st *store.State) error { st.IdleMin = in.Min; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cfg.Logf("sessions end after %d min without actions (0 - only after 24 h), ip=%s", in.Min, s.clientIP(r))
	s.handleSessions(w, r, "")
}

// handleRevokeSession завершает один сеанс, а без номера — все, кроме нынешнего.
func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request, _ string) {
	n := s.cfg.Sessions.RevokeID(r.PathValue("id"), s.sessionToken(r))
	s.cfg.Logf("sessions ended by the administrator: %d, ip=%s", n, s.clientIP(r))
	s.handleSessions(w, r, "")
}
