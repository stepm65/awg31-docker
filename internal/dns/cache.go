package dns

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"awg31/internal/dnswire"
)

// Границы кэша ответов. Кэш нужен, чтобы повторные запросы клиентов LAN не шли
// каждый раз через туннель (задержка, лишний трафик). Ответ живёт не дольше
// своего наименьшего TTL, но не дольше maxTTL: после переключения туннеля старые
// ответы не должны висеть долго.
const (
	DefaultCacheSize = 2048
	maxCacheEntry    = 4096 // байт в одном ответе
	maxTTL           = 10 * time.Minute
	maxNegTTL        = 60 * time.Second
)

// cacheKey — всё, от чего зависит ответ: вопрос, флаги, форма OPT и путь запроса
// (метка, туннель, список серверов). Другой путь — другой ключ, поэтому смена
// правил, основного туннеля или серверов DNS не отдаёт старые ответы.
type cacheKey struct {
	name          string
	qtype, qclass uint16
	rd, cd        bool
	edns, do      bool
	udp           uint16
	route         string
}

type cacheEntry struct {
	resp    []byte
	offs    []int // смещения TTL внутри resp
	stored  time.Time
	ttl     uint32 // секунд жизни с момента stored
	expires time.Time
}

// cache — ограниченный по числу записей кэш ответов DNS.
type cache struct {
	mu      sync.Mutex
	m       map[cacheKey]*cacheEntry
	max     int
	now     func() time.Time
	hits    uint64
	misses  uint64
	flushes uint64
}

func newCache(max int, now func() time.Time) *cache {
	if now == nil {
		now = time.Now
	}
	return &cache{m: map[cacheKey]*cacheEntry{}, max: max, now: now}
}

func makeKey(q dnswire.Simple, route string) cacheKey {
	return cacheKey{name: q.Name, qtype: q.Type, qclass: q.Class, rd: q.RD, cd: q.CD,
		edns: q.EDNS, do: q.DO, udp: q.UDPSize, route: route}
}

// routeKey склеивает путь запроса в строку-ключ.
func routeKey(mark int, via string, ups []Upstream) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(mark))
	b.WriteByte('|')
	b.WriteString(via)
	for _, u := range ups {
		b.WriteByte('|')
		b.WriteString(u.String())
	}
	return b.String()
}

// get возвращает копию сохранённого ответа для запроса query: с его идентификатором и
// регистром букв в вопросе и с TTL, уменьшенными на прошедшее время.
func (c *cache) get(k cacheKey, query []byte, end int) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	now := c.now()
	if !ok || !now.Before(e.expires) {
		if ok {
			delete(c.m, k)
		}
		c.misses++
		return nil, false
	}
	c.hits++
	// у всех записей одинаковый остаток: он не больше TTL любой из них (жизнь записи
	// кэша — это наименьший TTL), так что клиент не продлит запись дольше кэша
	elapsed := uint32(now.Sub(e.stored) / time.Second)
	rem := e.ttl - min(elapsed, e.ttl-1) // не меньше 1
	out := append([]byte(nil), e.resp...)
	for _, off := range e.offs {
		dnswire.SetTTL(out, off, rem)
	}
	dnswire.SetID(out, dnswire.ID(query))
	copy(out[12:end], query[12:end])
	return out, true
}

// put сохраняет ответ resp на запрос query (если его можно кэшировать).
func (c *cache) put(k cacheKey, q dnswire.Simple, query, resp []byte) {
	if len(resp) < 12 || len(resp) > maxCacheEntry || resp[2]&0x80 == 0 || dnswire.Truncated(resp) {
		return
	}
	rc := dnswire.Rcode(resp)
	if rc != 0 && rc != dnswire.RcodeNXDomain {
		return // SERVFAIL, REFUSED и прочее не запоминаем
	}
	if !dnswire.SameQuestion(query, resp, q.End) {
		return
	}
	offs, ok := dnswire.TTLFields(resp)
	if !ok || len(offs) == 0 {
		return
	}
	ttl := dnswire.TTL(resp, offs[0])
	for _, o := range offs[1:] {
		ttl = min(ttl, dnswire.TTL(resp, o))
	}
	limit := maxTTL
	if rc == dnswire.RcodeNXDomain || !hasAnswers(resp) {
		limit = maxNegTTL // отрицательные ответы живут недолго: имя могут завести в любой момент
	}
	ttl = min(ttl, uint32(limit/time.Second))
	if ttl == 0 {
		return
	}
	now := c.now()
	e := &cacheEntry{resp: append([]byte(nil), resp...), offs: offs, stored: now, ttl: ttl,
		expires: now.Add(time.Duration(ttl) * time.Second)}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[k]; !ok && len(c.m) >= c.max {
		c.makeRoom(now)
	}
	if len(c.m) < c.max {
		c.m[k] = e
	}
}

// makeRoom освобождает место: сначала просроченные, затем часть остальных.
func (c *cache) makeRoom(now time.Time) {
	for k, e := range c.m {
		if !now.Before(e.expires) {
			delete(c.m, k)
		}
	}
	drop := len(c.m) - c.max*7/8
	for k := range c.m {
		if drop <= 0 {
			break
		}
		delete(c.m, k)
		drop--
	}
}

// flush сбрасывает кэш целиком.
func (c *cache) flush() {
	c.mu.Lock()
	c.m = map[cacheKey]*cacheEntry{}
	c.flushes++
	c.mu.Unlock()
}

// CacheStats — счётчики кэша для интерфейса.
type CacheStats struct {
	Size   int    `json:"size"`
	Max    int    `json:"max"`
	Hits   uint64 `json:"hits"`
	Misses uint64 `json:"misses"`
}

func (c *cache) stats() CacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return CacheStats{Size: len(c.m), Max: c.max, Hits: c.hits, Misses: c.misses}
}

// hasAnswers — в секции ответов есть хотя бы одна запись.
func hasAnswers(resp []byte) bool {
	return len(resp) >= 8 && (uint16(resp[6])<<8|uint16(resp[7])) > 0
}
