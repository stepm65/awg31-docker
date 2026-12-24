package dns

import (
	"testing"

	"awg31/internal/dnswire"
)

func TestAnswersNeedsSameIDAndQuestion(t *testing.T) {
	q, _ := dnswire.Query(7, "bank.example", dnswire.TypeA)
	other, _ := dnswire.Query(7, "evil.example", dnswire.TypeA)
	_, _, end, _ := dnswire.Question(q)
	reply := func(m []byte, id uint16) []byte {
		r := append([]byte(nil), m...)
		r[2] |= 0x80
		dnswire.SetID(r, id)
		return r
	}
	if !answers(q, reply(q, 7), end) {
		t.Error("верный ответ отклонён")
	}
	if answers(q, reply(q, 8), end) || answers(q, reply(other, 7), end) || answers(q, q, end) {
		t.Error("принят чужой ответ")
	}
}
