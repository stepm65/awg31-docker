package dns

import (
	"context"
	"encoding/binary"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"awg31/internal/dnswire"
	"awg31/internal/policy"
)

// clock — управляемые часы для кэша.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// replyTTL строит ответ с заданным rcode, TTL адресов и необязательной SOA в секции полномочий.
func replyTTL(q []byte, rcode byte, ttl uint32, soaTTL uint32, addrs ...string) []byte {
	_, _, end, _ := dnswire.Question(q)
	r := append([]byte(nil), q[:end]...)
	r[2] |= 0x80
	r[3] = 0x80 | rcode
	binary.BigEndian.PutUint16(r[8:10], 0)
	binary.BigEndian.PutUint16(r[10:12], 0) // OPT из запроса в ответ не переносим
	binary.BigEndian.PutUint16(r[6:8], uint16(len(addrs)))
	for _, a := range addrs {
		ip := netip.MustParseAddr(a).As4()
		r = append(r, 0xC0, 12, 0, 1, 0, 1)
		r = binary.BigEndian.AppendUint32(r, ttl)
		r = append(r, 0, 4)
		r = append(r, ip[:]...)
	}
	if soaTTL > 0 {
		binary.BigEndian.PutUint16(r[8:10], 1)
		r = append(r, 0xC0, 12, 0, 6, 0, 1)
		r = binary.BigEndian.AppendUint32(r, soaTTL)
		r = append(r, 0, 22, 0, 0)
		r = append(r, make([]byte, 20)...)
	}
	return r
}

func cacheServer(t *testing.T, rules string, size int) (*Server, *clock, *int) {
	t.Helper()
	s, _, _ := setup(t, rules)
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	s.CacheSize, s.Now = size, clk.now
	calls := 0
	var mu sync.Mutex
	s.Exchange = func(_ context.Context, q []byte, _ Upstream, _ int) ([]byte, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return replyTTL(q, 0, 300, 0, "142.250.74.14"), nil
	}
	return s, clk, &calls
}

func TestCacheAnswersRepeatedQueries(t *testing.T) {
	s, clk, calls := cacheServer(t, "PROXY geosite:youtube\n", 16)
	q1, _ := dnswire.Query(0x1111, "www.youtube.com", dnswire.TypeA)
	if r := s.Handle(context.Background(), q1); len(dnswire.Answers(r)) != 1 {
		t.Fatalf("первый ответ: % x", r)
	}
	clk.add(100 * time.Second)
	q2, _ := dnswire.Query(0x2222, "www.youtube.com", dnswire.TypeA)
	r := s.Handle(context.Background(), q2)
	if *calls != 1 {
		t.Fatalf("второй запрос должен прийти из кэша, обменов: %d", *calls)
	}
	if !dnswire.IsResponseTo(r, 0x2222) {
		t.Fatal("в ответе из кэша должен быть идентификатор нового запроса")
	}
	if a := dnswire.Answers(r); len(a) != 1 || a[0].TTL != 200 {
		t.Fatalf("TTL уменьшается на прошедшее время (300-100): %+v", a)
	}
	if st, _ := s.CacheStats(); st.Hits != 1 || st.Misses != 1 || st.Size != 1 {
		t.Fatalf("счётчики: %+v", st)
	}
	// время вышло — снова на сервер
	clk.add(250 * time.Second)
	s.Handle(context.Background(), q2)
	if *calls != 2 {
		t.Fatalf("просроченный ответ не отдаётся, обменов: %d", *calls)
	}
}

func TestCacheKeepsClientCaseAndIgnoresOtherTypes(t *testing.T) {
	s, _, calls := cacheServer(t, "PROXY geosite:youtube\n", 16)
	q1, _ := dnswire.Query(1, "www.youtube.com", dnswire.TypeA)
	s.Handle(context.Background(), q1)
	// клиент с рандомизацией регистра (0x20) требует свой регистр в ответе
	q2, _ := dnswire.Query(2, "www.youtube.com", dnswire.TypeA)
	copy(q2[13:], "WwW")
	r := s.Handle(context.Background(), q2)
	if string(r[13:16]) != "WwW" || *calls != 1 {
		t.Fatalf("регистр клиента: %q, обменов %d", r[13:16], *calls)
	}
	// другой тип записи — другой ключ
	q3, _ := dnswire.Query(3, "www.youtube.com", dnswire.TypeAAAA)
	s.Handle(context.Background(), q3)
	if *calls != 2 {
		t.Fatalf("AAAA не берётся из кэша A: обменов %d", *calls)
	}
}

func TestCacheKeyedByRoute(t *testing.T) {
	s, _, calls := cacheServer(t, "PROXY geosite:youtube\n", 16)
	q, _ := dnswire.Query(1, "www.youtube.com", dnswire.TypeA)
	s.Handle(context.Background(), q)
	ft := s.Tunnels.(*fakeTunnels)
	ft.primary = "awg1" // основной туннель сменился: ответы выхода awg0 не отдаём
	s.Handle(context.Background(), q)
	if *calls != 2 {
		t.Fatalf("после смены основного туннеля нужен новый запрос: %d", *calls)
	}
	ft.primary = "awg0"
	s.Handle(context.Background(), q)
	if *calls != 2 {
		t.Fatalf("возврат на прежний туннель — снова кэш: %d", *calls)
	}
	// DIRECT и PROXY идут к разным серверам и не делят записи
	q2, _ := dnswire.Query(2, "other.org", dnswire.TypeA)
	s.Handle(context.Background(), q2)
	s.Handle(context.Background(), q2)
	if *calls != 3 {
		t.Fatalf("DIRECT-имя кэшируется отдельно: %d", *calls)
	}
}

func TestCacheSkipsUnsuitableAnswersAndQueries(t *testing.T) {
	s, _, calls := cacheServer(t, "PROXY geosite:youtube\n", 16)
	reply := []byte(nil)
	s.Exchange = func(_ context.Context, q []byte, _ Upstream, _ int) ([]byte, error) {
		*calls++
		r := append([]byte(nil), reply...)
		dnswire.SetID(r, dnswire.ID(q)) // наружу уходит свой ID, ответ несёт его же
		return r, nil
	}
	ask := func(name string, id uint16) []byte {
		q, _ := dnswire.Query(id, name, dnswire.TypeA)
		reply = replyTTL(q, 0, 300, 0, "142.250.74.14")
		switch name {
		case "servfail.example":
			reply = replyTTL(q, 2, 300, 0, "142.250.74.14")
		case "ttl0.example":
			reply = replyTTL(q, 0, 0, 0, "142.250.74.14")
		case "trunc.example":
			reply[2] |= 0x02
		case "empty.example":
			reply = replyTTL(q, 0, 0, 0)
		}
		return s.Handle(context.Background(), q)
	}
	for _, n := range []string{"servfail.example", "ttl0.example", "trunc.example", "empty.example"} {
		ask(n, 1)
		ask(n, 2)
	}
	if *calls != 8 {
		t.Fatalf("ничего из этого кэшировать нельзя, обменов %d из 8", *calls)
	}
	if st, _ := s.CacheStats(); st.Size != 0 {
		t.Fatalf("в кэше не должно быть записей: %+v", st)
	}
	// запрос с опциями EDNS (например, cookie) кэшировать нельзя
	q, _ := dnswire.Query(9, "www.youtube.com", dnswire.TypeA)
	q[11] = 1
	q = append(q, 0, 0, 41, 0x10, 0, 0, 0, 0, 0, 0, 8, 0, 10, 0, 4, 1, 2, 3, 4)
	*calls = 0
	reply = replyTTL(q[:len(q)-19], 0, 300, 0, "142.250.74.14")
	s.Handle(context.Background(), q)
	s.Handle(context.Background(), q)
	if *calls != 2 {
		t.Fatalf("запрос с опциями идёт на сервер каждый раз: %d", *calls)
	}
}

func TestCacheNegativeAnswersLiveShort(t *testing.T) {
	s, clk, calls := cacheServer(t, "PROXY geosite:youtube\n", 16)
	s.Exchange = func(_ context.Context, q []byte, _ Upstream, _ int) ([]byte, error) {
		*calls++
		return replyTTL(q, dnswire.RcodeNXDomain, 0, 3600), nil
	}
	q, _ := dnswire.Query(1, "nope.youtube.com", dnswire.TypeA)
	s.Handle(context.Background(), q)
	clk.add(30 * time.Second)
	r := s.Handle(context.Background(), q)
	if *calls != 1 || dnswire.Rcode(r) != dnswire.RcodeNXDomain {
		t.Fatalf("NXDOMAIN в пределах минуты из кэша: обменов %d", *calls)
	}
	clk.add(40 * time.Second) // SOA разрешает час, но отрицательные ответы держим не дольше минуты
	s.Handle(context.Background(), q)
	if *calls != 2 {
		t.Fatalf("после минуты отрицательный ответ запрашивается заново: %d", *calls)
	}
}

func TestCacheCapsTTLAndSize(t *testing.T) {
	s, clk, calls := cacheServer(t, "PROXY geosite:youtube\n", 4)
	s.Exchange = func(_ context.Context, q []byte, _ Upstream, _ int) ([]byte, error) {
		*calls++
		return replyTTL(q, 0, 86400, 0, "142.250.74.14"), nil
	}
	q, _ := dnswire.Query(1, "www.youtube.com", dnswire.TypeA)
	s.Handle(context.Background(), q)
	r := s.Handle(context.Background(), q)
	if a := dnswire.Answers(r); a[0].TTL > 600 {
		t.Fatalf("клиенту не отдаём TTL больше потолка кэша: %d", a[0].TTL)
	}
	clk.add(11 * time.Minute)
	s.Handle(context.Background(), q)
	if *calls != 2 {
		t.Fatalf("потолок TTL 10 минут: обменов %d", *calls)
	}
	for i := 0; i < 50; i++ {
		qq, _ := dnswire.Query(uint16(i), "h"+string(rune('a'+i%26))+string(rune('a'+i/26))+".youtube.com", dnswire.TypeA)
		s.Handle(context.Background(), qq)
	}
	if st, _ := s.CacheStats(); st.Size > 4 {
		t.Fatalf("кэш не растёт выше предела: %+v", st)
	}
}

func TestCacheOffByDefaultAndFlush(t *testing.T) {
	s, _, calls := cacheServer(t, "PROXY geosite:youtube\n", 0)
	q, _ := dnswire.Query(1, "www.youtube.com", dnswire.TypeA)
	s.Handle(context.Background(), q)
	s.Handle(context.Background(), q)
	if _, ok := s.CacheStats(); ok || *calls != 2 {
		t.Fatalf("при CacheSize=0 кэша нет: обменов %d", *calls)
	}
	s2, _, calls2 := cacheServer(t, "PROXY geosite:youtube\n", 8)
	s2.Handle(context.Background(), q)
	s2.FlushCache()
	s2.Handle(context.Background(), q)
	if *calls2 != 2 {
		t.Fatalf("после сброса — новый запрос: %d", *calls2)
	}
}

func TestCacheHitStillLearnsAddresses(t *testing.T) {
	s, _, _ := cacheServer(t, "PROXY geosite:youtube\n", 16)
	eng := s.Policy
	eclk := &clock{t: time.Unix(1_800_000_000, 0)}
	eng.Now = eclk.now
	q, _ := dnswire.Query(1, "www.youtube.com", dnswire.TypeA)
	s.Handle(context.Background(), q)
	before := eng.Stats().Queries
	// выученный адрес устарел (часы политики ушли вперёд), а ответ в кэше ещё жив:
	// запрос из кэша обязан выучить адрес заново, иначе трафик пойдёт мимо правила
	eclk.add(time.Hour)
	if r := eng.Test("142.250.74.14"); r.By != "" && strings.Contains(r.By, "DNS") {
		t.Fatalf("адрес должен был устареть: %+v", r)
	}
	s.Handle(context.Background(), q)
	if eng.Stats().Queries != before+1 {
		t.Fatal("запрос из кэша тоже учитывается в счётчиках")
	}
	if r := eng.Test("142.250.74.14"); r.Action != policy.Proxy || !strings.Contains(r.By, "DNS") {
		t.Fatalf("адрес выучен по ответу из кэша: %+v", r)
	}
}

func TestCacheRefusesAnswerToAnotherQuestion(t *testing.T) {
	s, _, calls := cacheServer(t, "PROXY geosite:youtube\n", 16)
	other, _ := dnswire.Query(1, "evil.youtube.com", dnswire.TypeA)
	s.Exchange = func(_ context.Context, q []byte, _ Upstream, _ int) ([]byte, error) {
		*calls++
		r := replyTTL(other, 0, 300, 0, "6.6.6.6")
		dnswire.SetID(r, dnswire.ID(q)) // чужой вопрос под нашим идентификатором
		return r, nil
	}
	q, _ := dnswire.Query(7, "www.youtube.com", dnswire.TypeA)
	for i := 1; i <= 2; i++ {
		// чужой ответ клиенту не отдаётся и не кэшируется: опрашиваются оба сервера, затем отказ
		if resp := s.Handle(context.Background(), q); dnswire.Rcode(resp) != dnswire.RcodeServFail || len(dnswire.Answers(resp)) != 0 || dnswire.ID(resp) != 7 {
			t.Fatalf("чужой ответ принят: %x", resp)
		}
		if *calls != 2*i {
			t.Fatalf("ответ на другой вопрос в кэш не попадает: %d", *calls)
		}
	}
}

func TestCacheUsesSmallestTTLOfAllRecords(t *testing.T) {
	s, clk, calls := cacheServer(t, "PROXY geosite:youtube\n", 16)
	s.Exchange = func(_ context.Context, q []byte, _ Upstream, _ int) ([]byte, error) {
		*calls++
		r := replyTTL(q, 0, 500, 0, "142.250.74.14")
		r = append(r, 0xC0, 12, 0, 1, 0, 1, 0, 0, 0, 30, 0, 4, 8, 8, 8, 8) // второй адрес живёт всего 30 секунд
		binary.BigEndian.PutUint16(r[6:8], 2)
		return r, nil
	}
	q, _ := dnswire.Query(1, "www.youtube.com", dnswire.TypeA)
	s.Handle(context.Background(), q)
	clk.add(40 * time.Second)
	s.Handle(context.Background(), q)
	if *calls != 2 {
		t.Fatalf("запись живёт по наименьшему TTL (30 с): обменов %d", *calls)
	}
}

// withOPT дописывает к запросу пустую OPT-запись (EDNS) с размером UDP и битом DO.
func withOPT(q []byte, size uint16, do bool) []byte {
	out := append([]byte(nil), q...)
	binary.BigEndian.PutUint16(out[10:12], 1)
	flags := uint16(0)
	if do {
		flags = 0x8000
	}
	out = append(out, 0, 0, 41)
	out = binary.BigEndian.AppendUint16(out, size)
	out = append(out, 0, 0)
	out = binary.BigEndian.AppendUint16(out, flags)
	return append(out, 0, 0)
}

func TestCacheSeparatesQueryShapes(t *testing.T) {
	s, _, calls := cacheServer(t, "PROXY geosite:youtube\n", 32)
	plain, _ := dnswire.Query(1, "www.youtube.com", dnswire.TypeA)
	steps := []struct {
		name string
		q    []byte
		want int
	}{
		{"без EDNS", plain, 1},
		{"тот же запрос", plain, 1},
		{"с EDNS 1232", withOPT(plain, 1232, false), 2},
		{"с EDNS 4096", withOPT(plain, 4096, false), 3},
		{"с EDNS 4096 и DO", withOPT(plain, 4096, true), 4},
		{"с EDNS 4096 и DO повторно", withOPT(plain, 4096, true), 4},
	}
	for _, st := range steps {
		s.Handle(context.Background(), st.q)
		if *calls != st.want {
			t.Fatalf("%s: обменов %d, ждали %d", st.name, *calls, st.want)
		}
	}
	norec := append([]byte(nil), plain...)
	norec[2] &^= 0x01 // без RD
	s.Handle(context.Background(), norec)
	if *calls != 5 {
		t.Fatalf("запрос без RD — другой ключ: %d", *calls)
	}
	cd := append([]byte(nil), plain...)
	cd[3] |= 0x10 // CD
	s.Handle(context.Background(), cd)
	if *calls != 6 {
		t.Fatalf("запрос с CD — другой ключ: %d", *calls)
	}
}

func TestCacheReplacesOldWhenFull(t *testing.T) {
	s, _, calls := cacheServer(t, "PROXY geosite:youtube\n", 2)
	ask := func(name string) {
		q, _ := dnswire.Query(1, name, dnswire.TypeA)
		s.Handle(context.Background(), q)
	}
	ask("a.youtube.com")
	ask("b.youtube.com")
	ask("c.youtube.com") // кэш полон: что-то вытесняется, но новое имя должно попасть в кэш
	n := *calls
	ask("c.youtube.com")
	if *calls != n {
		t.Fatal("новая запись должна оказаться в кэше после вытеснения старой")
	}
	if st, _ := s.CacheStats(); st.Size > 2 {
		t.Fatalf("предел кэша: %+v", st)
	}
}
