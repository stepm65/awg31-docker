package dnswire

import (
	"encoding/binary"
	"math/rand"
	"net/netip"
	"testing"
)

// response собирает ответ: вопрос + записи A/AAAA со сжатием имени (указатель на вопрос).
func response(t *testing.T, name string, addrs ...string) []byte {
	t.Helper()
	q, ok := Query(0x1234, name, TypeA)
	if !ok {
		t.Fatal("query")
	}
	q[2] |= 0x80
	binary.BigEndian.PutUint16(q[6:8], uint16(len(addrs)))
	for _, a := range addrs {
		ip := netip.MustParseAddr(a)
		typ, raw := TypeA, ip.AsSlice()
		if ip.Is6() {
			typ = TypeAAAA
		}
		q = append(q, 0xC0, 12, byte(typ>>8), byte(typ), 0, 1, 0, 0, 0x0E, 0x10, 0, byte(len(raw)))
		q = append(q, raw...)
	}
	return q
}

func TestQuestionAndAnswers(t *testing.T) {
	msg := response(t, "WWW.Example.COM.", "93.184.216.34", "2606:2800:220:1::248")
	name, qt, end, ok := Question(msg)
	if !ok || name != "www.example.com" || qt != TypeA || end != 12+17+4 {
		t.Fatalf("вопрос: %q %d %d %v", name, qt, end, ok)
	}
	got := Answers(msg)
	if len(got) != 2 || got[0].Addr.String() != "93.184.216.34" || got[1].Addr.String() != "2606:2800:220:1::248" || got[0].TTL != 3600 {
		t.Fatalf("ответы: %+v", got)
	}
}

func TestErrorReplyKeepsQuestion(t *testing.T) {
	q, _ := Query(0xBEEF, "blocked.example", TypeA)
	r := ErrorReply(q, RcodeNXDomain)
	if ID(r) != 0xBEEF || r[2]&0x80 == 0 || r[3]&0x0F != RcodeNXDomain || r[2]&0x01 == 0 {
		t.Fatalf("заголовок ответа: % x", r[:4])
	}
	if name, _, _, ok := Question(r); !ok || name != "blocked.example" {
		t.Fatalf("вопрос должен сохраниться: %q", name)
	}
	if !IsResponseTo(r, 0xBEEF) || IsResponseTo(q, 0xBEEF) {
		t.Fatal("IsResponseTo")
	}
}

func TestRejectsLoopsAndOversize(t *testing.T) {
	// указатель сам на себя
	loop := []byte{0, 1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0xC0, 12, 0, 1, 0, 1}
	if _, _, _, ok := Question(loop); ok {
		t.Fatal("цикл сжатия должен отвергаться")
	}
	long := make([]byte, 12)
	long[5] = 1
	for i := 0; i < 5; i++ {
		long = append(long, 63)
		long = append(long, make([]byte, 63)...)
	}
	long = append(long, 0, 0, 1, 0, 1)
	if _, _, _, ok := Question(long); ok {
		t.Fatal("имя длиннее 255 байт должно отвергаться")
	}
	// указатель вперёд (RFC 1035 разрешает только ссылки на уже встреченное имя)
	fwd := []byte{0, 1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0xC0, 18, 0, 1, 0, 1, 1, 'a', 0}
	if _, _, _, ok := Question(fwd); ok {
		t.Fatal("указатель вперёд должен отвергаться")
	}
	if _, ok := Query(1, "a..b", TypeA); ok {
		t.Fatal("пустая метка")
	}
}

func TestGarbageNeverPanics(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	base := response(t, "example.org", "192.0.2.1", "192.0.2.2")
	for i := 0; i < 20000; i++ {
		var b []byte
		if i%2 == 0 {
			b = make([]byte, r.Intn(80))
			r.Read(b)
		} else {
			b = append([]byte(nil), base...)
			for j := 0; j < 1+r.Intn(4); j++ {
				b[r.Intn(len(b))] = byte(r.Intn(256))
			}
			b = b[:r.Intn(len(b)+1)]
		}
		Question(b)
		Answers(b)
		ErrorReply(b, RcodeServFail)
	}
}

func optRecord(size uint16, flags uint16, rdata []byte) []byte {
	o := []byte{0, 0, 41, byte(size >> 8), byte(size), 0, 0, byte(flags >> 8), byte(flags), byte(len(rdata) >> 8), byte(len(rdata))}
	return append(o, rdata...)
}

func TestParseQuerySimpleShapes(t *testing.T) {
	base, _ := Query(5, "WWW.Example.COM", TypeA)
	q, ok := ParseQuery(base)
	if !ok || q.Name != "www.example.com" || q.Type != TypeA || q.Class != 1 || !q.RD || q.CD || q.EDNS || q.End != len(base) {
		t.Fatalf("простой запрос: %+v ok=%v", q, ok)
	}
	withOpt := func(opt []byte) []byte {
		m := append([]byte(nil), base...)
		m[11] = 1
		return append(m, opt...)
	}
	q, ok = ParseQuery(withOpt(optRecord(1232, 0x8000, nil)))
	if !ok || !q.EDNS || !q.DO || q.UDPSize != 1232 {
		t.Fatalf("EDNS с DO: %+v ok=%v", q, ok)
	}
	bad := map[string][]byte{
		"пусто":               nil,
		"ответ, а не запрос":  func() []byte { m := append([]byte(nil), base...); m[2] |= 0x80; return m }(),
		"не QUERY":            func() []byte { m := append([]byte(nil), base...); m[2] |= 0x28; return m }(),
		"TC":                  func() []byte { m := append([]byte(nil), base...); m[2] |= 0x02; return m }(),
		"два вопроса":         func() []byte { m := append([]byte(nil), base...); m[5] = 2; return m }(),
		"записи ответа":       func() []byte { m := append([]byte(nil), base...); m[7] = 1; return m }(),
		"опции в OPT":         withOpt(optRecord(1232, 0, []byte{0, 10, 0, 1, 7})),
		"версия EDNS не 0":    withOpt([]byte{0, 0, 41, 4, 0xD0, 0, 1, 0, 0, 0, 0}),
		"OPT не с корня":      withOpt([]byte{1, 'a', 0, 41, 4, 0xD0, 0, 0, 0, 0, 0, 0}),
		"хвост после запроса": append(append([]byte(nil), base...), 0),
		"OPT заявлен, но нет": func() []byte { m := append([]byte(nil), base...); m[11] = 1; return m }(),
		"обрезанный вопрос":   base[:len(base)-3],
		"второй OPT заявлен":  func() []byte { m := withOpt(optRecord(512, 0, nil)); m[11] = 2; return m }(),
	}
	for name, m := range bad {
		if _, ok := ParseQuery(m); ok {
			t.Errorf("%s: кэшировать нельзя", name)
		}
	}
}

func TestTTLFieldsAndHelpers(t *testing.T) {
	q, _ := Query(9, "a.example", TypeA)
	_, _, end, _ := Question(q)
	resp := append([]byte(nil), q[:end]...)
	resp[2] |= 0x80
	resp[7], resp[11] = 2, 1 // два ответа и OPT
	resp = append(resp, 0xC0, 12, 0, 1, 0, 1, 0, 0, 1, 0, 0, 4, 1, 2, 3, 4)
	resp = append(resp, 0xC0, 12, 0, 1, 0, 1, 0, 0, 0, 30, 0, 4, 5, 6, 7, 8)
	resp = append(resp, optRecord(1232, 0x8000, nil)...)
	offs, ok := TTLFields(resp)
	if !ok || len(offs) != 2 || TTL(resp, offs[0]) != 256 || TTL(resp, offs[1]) != 30 {
		t.Fatalf("TTL записей без OPT: %v %v", offs, ok)
	}
	SetTTL(resp, offs[1], 7)
	if TTL(resp, offs[1]) != 7 {
		t.Fatal("SetTTL")
	}
	SetID(resp, 0xABCD)
	if ID(resp) != 0xABCD {
		t.Fatal("SetID")
	}
	if !SameQuestion(q, resp, end) {
		t.Fatal("вопрос тот же")
	}
	other, _ := Query(9, "b.example", TypeA)
	if SameQuestion(other, resp, end) || SameQuestion(q, resp[:end-1], end) {
		t.Fatal("другой вопрос или короткий ответ")
	}
	upper := append([]byte(nil), q...)
	copy(upper[13:], "A")
	if !SameQuestion(upper, resp, end) {
		t.Fatal("регистр не важен")
	}
	if _, ok := TTLFields(resp[:len(resp)-1]); ok {
		t.Fatal("обрезанное сообщение не разбирается")
	}
	if _, ok := TTLFields(append(append([]byte(nil), resp...), 0)); ok {
		t.Fatal("лишний хвост — не наше сообщение")
	}
	if Rcode(resp) != 0 || Rcode(nil) != RcodeServFail || Truncated(resp) {
		t.Fatal("Rcode/Truncated")
	}
	resp[2] |= 0x02
	resp[3] |= 3
	if !Truncated(resp) || Rcode(resp) != 3 {
		t.Fatal("флаг TC и rcode")
	}
}
