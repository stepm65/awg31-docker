package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"sync"
	"time"
)

// Client — кто вошёл: программа и адрес, а если известно, и туннель, через который пришли.
type Client struct{ Agent, IP, Via string }

type sessionEntry struct {
	user    string
	id      string // открытый номер для списка: сам токен наружу не отдаётся
	client  Client
	created time.Time
	seen    time.Time
	acted   time.Time // последнее действие человека: фоновые запросы страницы сюда не входят
	expires time.Time
}

// Session — действующая сессия для списка в консоли.
type Session struct {
	ID            string
	Client        Client
	Created, Seen time.Time
	Current       bool
}

// Sessions — хранилище сессий в памяти. В карте лежит только SHA-256 токена,
// поэтому дамп памяти не раскрывает действующие cookie.
type Sessions struct {
	mu  sync.Mutex
	m   map[string]sessionEntry
	ttl time.Duration
	max int
	now func() time.Time
	// Idle — через сколько без действий сеанс кончается; nil или 0 — только по сроку входа.
	Idle func() time.Duration
}

// over — сеанс кончился. left — сколько осталось без действий; 0, если предела нет.
func (s *Sessions) over(e sessionEntry, now time.Time) (left time.Duration, over bool) {
	if now.After(e.expires) {
		return 0, true
	}
	if s.Idle == nil {
		return 0, false
	}
	idle := s.Idle()
	if idle <= 0 {
		return 0, false
	}
	left = idle - now.Sub(e.acted)
	return left, left <= 0
}

// NewSessions создаёт хранилище с временем жизни ttl и лимитом max активных сессий.
func NewSessions(ttl time.Duration, max int) *Sessions {
	return &Sessions{m: make(map[string]sessionEntry), ttl: ttl, max: max, now: time.Now}
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// Issue создаёт сессию и возвращает токен для cookie.
func (s *Sessions) Issue(user string, c Client) (string, error) {
	raw := make([]byte, 40)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token, id := hex.EncodeToString(raw[:32]), hex.EncodeToString(raw[32:])
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.m {
		if _, over := s.over(e, now); over {
			delete(s.m, k)
		}
	}
	// при переполнении вытесняем самую старую (с ближайшим сроком), а не случайную
	for len(s.m) >= s.max {
		var oldestKey string
		var oldest time.Time
		for k, e := range s.m {
			if oldestKey == "" || e.expires.Before(oldest) {
				oldestKey, oldest = k, e.expires
			}
		}
		delete(s.m, oldestKey)
	}
	s.m[hashToken(token)] = sessionEntry{user: user, id: id, client: c, created: now, seen: now, acted: now, expires: now.Add(s.ttl)}
	return token, nil
}

// Validate возвращает пользователя по токену, если сессия действует, и отмечает обращение с адреса
// ip. Туннель (via) узнаётся заново, только когда адрес сменился. quiet — сколько человек уже ничего не
// нажимал, по словам страницы.
func (s *Sessions) Validate(token, ip string, quiet time.Duration, via func() string) (string, bool) {
	if token == "" {
		return "", false
	}
	key := hashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[key]
	if !ok {
		return "", false
	}
	now := s.now()
	if _, over := s.over(e, now); over {
		delete(s.m, key)
		return "", false
	}
	e.seen = now
	if at := now.Add(-max(quiet, 0)); at.After(e.acted) {
		e.acted = at
	}
	if ip != "" && ip != e.client.IP {
		e.client.IP, e.client.Via = ip, via()
	}
	s.m[key] = e
	return e.user, true
}

// Left — сколько сеансу осталось без действий; 0 — предела нет.
func (s *Sessions) Left(token string) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[hashToken(token)]
	if !ok {
		return 0
	}
	left, _ := s.over(e, s.now())
	return left
}

// List возвращает действующие сессии: первой ту, чей токен передан, дальше по последнему обращению.
func (s *Sessions) List(token string) []Session {
	key, now := hashToken(token), s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Session{}
	for k, e := range s.m {
		if _, over := s.over(e, now); !over {
			out = append(out, Session{ID: e.id, Client: e.client, Created: e.created, Seen: e.seen, Current: k == key})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Current != out[j].Current {
			return out[i].Current
		}
		return out[i].Seen.After(out[j].Seen)
	})
	return out
}

// RevokeID завершает сессию по номеру из списка; пустой номер — все, кроме сессии с этим токеном.
func (s *Sessions) RevokeID(id, token string) (n int) {
	key := hashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.m {
		if (id != "" && e.id == id) || (id == "" && k != key) {
			delete(s.m, k)
			n++
		}
	}
	return n
}

// Revoke завершает одну сессию.
func (s *Sessions) Revoke(token string) {
	s.mu.Lock()
	delete(s.m, hashToken(token))
	s.mu.Unlock()
}

// RevokeAll завершает все сессии (например, после смены пароля).
func (s *Sessions) RevokeAll() {
	s.mu.Lock()
	s.m = make(map[string]sessionEntry)
	s.mu.Unlock()
}
