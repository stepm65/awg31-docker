package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestToASCII(t *testing.T) {
	for in, want := range map[string]string{
		"ОШИБКА: нет доступа":             "OSHIBKA: net dostupa",
		"Шлюз включён":                    "Shlyuz vklyuchyon",
		"Щука, Юла, Яма, Хата":            "Shchuka, Yula, Yama, Khata",
		"объект":                          "obekt",
		"a — b «c» → d…":                  `a - b "c" -> d...`,
		"подписка wg0: запрос к h:8443":   "podpiska wg0: zapros k h:8443",
		"ВНИМАНИЕ: UI_TLS=off":            "VNIMANIE: UI_TLS=off",
		"emoji \U0001F600 stays a mark":   "emoji ? stays a mark",
		"plain ASCII 100% [ok] {x} \"q\"": "plain ASCII 100% [ok] {x} \"q\"",
	} {
		if got := toASCII(in); got != want {
			t.Errorf("toASCII(%q) = %q, ожидалось %q", in, got, want)
		}
	}
}

func TestAsciiWriterOnlyRewritesNonASCII(t *testing.T) {
	var buf bytes.Buffer
	w := asciiWriter{&buf}
	n, err := w.Write([]byte("только ASCII? нет: Привет\n"))
	if err != nil || n != len("только ASCII? нет: Привет\n") {
		t.Fatalf("Write вернул n=%d err=%v: должен вернуть длину исходных данных", n, err)
	}
	for _, b := range buf.Bytes() {
		if b >= 0x80 {
			t.Fatalf("в выводе остались не-ASCII байты: %q", buf.String())
		}
	}
	if !strings.Contains(buf.String(), "Privet") {
		t.Fatalf("транслит не применён: %q", buf.String())
	}
	buf.Reset()
	_, _ = w.Write([]byte("plain line\n"))
	if buf.String() != "plain line\n" {
		t.Fatalf("ASCII-строка изменена: %q", buf.String())
	}
}

func TestAsciiWriterTranslatesKnownMessagesBeforeTransliterating(t *testing.T) {
	var buf bytes.Buffer
	w := asciiWriter{&buf}
	in := "2026/12/10 12:00:00 subscription wg0: сервер 10.0.0.1 ответил HTTP 500\n"
	n, err := w.Write([]byte(in))
	if err != nil || n != len(in) {
		t.Fatalf("Write вернул n=%d err=%v, ожидалась длина исходных данных %d", n, err, len(in))
	}
	if want := "2026/12/10 12:00:00 subscription wg0: server 10.0.0.1 answered HTTP 500\n"; buf.String() != want {
		t.Fatalf("получено %q, ожидалось %q", buf.String(), want)
	}
	// чего в таблице нет, пишется транслитом, перевод строки сохраняется
	buf.Reset()
	_, _ = w.Write([]byte("совсем неизвестная фраза\n"))
	if want := "sovsem neizvestnaya fraza\n"; buf.String() != want {
		t.Fatalf("получено %q, ожидалось %q", buf.String(), want)
	}
	// смесь: известное переводится, остальное транслитом, без перевода строки в конце
	buf.Reset()
	_, _ = w.Write([]byte("нет рукопожатия, привет"))
	if want := "no handshake, privet"; buf.String() != want {
		t.Fatalf("получено %q, ожидалось %q", buf.String(), want)
	}
}

func TestParseOffset(t *testing.T) {
	for in, want := range map[string]int{"25200": 25200, "4294949296": -18000, "+07:00": 25200, "-03:30": -12600, "0": 0, "05:45:00": 20700} {
		if got, ok := parseOffset(in); !ok || got != want {
			t.Errorf("%q: %d %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "Asia/Novosibirsk", "99:00", "1e3", "999999"} {
		if _, ok := parseOffset(in); ok {
			t.Errorf("%q принято", in)
		}
	}
}
