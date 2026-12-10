package web

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"awg31/internal/journal"
	"awg31/internal/store"
)

func TestErrorsAreEnglishOnlyForAnEnglishInterface(t *testing.T) {
	e := groupsEnv(t, true)
	// без входа: русский по умолчанию (curl, скрипты), английский для страницы с X-Lang: en
	if code, m, _ := e.do("GET", "/api/groups", nil, nil); code != http.StatusUnauthorized || m["error"] != "требуется вход" {
		t.Fatalf("по умолчанию ответ русский: %d %v", code, m["error"])
	}
	if code, m, _ := e.do("GET", "/api/groups", nil, map[string]string{"X-Lang": "en"}); code != http.StatusUnauthorized || m["error"] != "sign-in required" {
		t.Fatalf("английский интерфейс получает английскую ошибку: %d %v", code, m["error"])
	}
	// другое значение заголовка ничего не меняет
	if _, m, _ := e.do("GET", "/api/groups", nil, map[string]string{"X-Lang": "ru"}); m["error"] != "требуется вход" {
		t.Fatalf("X-Lang: ru — русский: %v", m["error"])
	}

	e.setup()
	e.do("PUT", "/api/profiles/a", map[string]string{"content": goodConf()}, nil)
	e.do("PUT", "/api/profiles/b", map[string]string{"content": goodConf()}, nil)
	bad := []store.Group{{Name: "pool", Mode: store.GroupBalance, Affinity: "device", Members: []store.GroupMember{{Name: "a"}, {Name: "b"}}}}
	_, m, _ := e.do("PUT", "/api/groups", map[string]any{"groups": bad}, nil)
	if m["error"] != `группа «pool»: привязка клиента — пусто или client` {
		t.Fatalf("русская ошибка: %v", m["error"])
	}
	_, m, _ = e.do("PUT", "/api/groups", map[string]any{"groups": bad}, map[string]string{"X-Lang": "en"})
	if m["error"] != `group "pool": client affinity must be empty or client` {
		t.Fatalf("английская ошибка: %v", m["error"])
	}
	// ошибка разбора запроса: русский префикс и английский текст стандартной библиотеки
	code, m, raw := e.do("PUT", "/api/groups", "not an object", map[string]string{"X-Lang": "en"})
	if code != http.StatusBadRequest || !strings.HasPrefix(m["error"].(string), "invalid JSON: ") {
		t.Fatalf("ошибка JSON: %d %s", code, raw)
	}
}

func TestEnglishMessagesTouchOnlyMessageFields(t *testing.T) {
	in := map[string]any{
		"error":    "нет рукопожатия",
		"errors":   []string{"пустой файл", "ok"},
		"warnings": []string{"нет основного туннеля"},
		"text":     "нет рукопожатия", // данные пользователя, не сообщение
		"rules":    []string{"пустой файл"},
		"n":        3,
	}
	raw, err := json.Marshal(englishMessages(in))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	if got["error"] != "no handshake" {
		t.Errorf("error: %v", got["error"])
	}
	if l := got["errors"].([]any); l[0] != "empty file" || l[1] != "ok" {
		t.Errorf("errors: %v", l)
	}
	if l := got["warnings"].([]any); l[0] != "no primary tunnel" {
		t.Errorf("warnings: %v", l)
	}
	if got["text"] != "нет рукопожатия" || got["rules"].([]any)[0] != "пустой файл" || got["n"] != float64(3) {
		t.Errorf("прочие поля не должны меняться: %v", got)
	}
	// ответ без полей-сообщений и не объект возвращаются как были
	for _, v := range []any{map[string]any{"text": "пустой файл"}, []string{"пустой файл"}, "пустой файл", nil} {
		if out := englishMessages(v); !reflect.DeepEqual(out, v) {
			t.Errorf("englishMessages(%v) = %v", v, out)
		}
	}
	// пустой список и null не ломаются
	if raw, _ := json.Marshal(englishMessages(map[string]any{"errors": nil, "warnings": []string{}})); string(raw) != `{"errors":null,"warnings":[]}` {
		t.Errorf("пустые списки: %s", raw)
	}
}

func TestLogEntriesAreTranslatedForAnEnglishInterface(t *testing.T) {
	j := journal.New(10)
	j.Add("subscription wg0: нет рукопожатия")
	e := newEnv(t, func(c *Config) { c.Journal = j })
	e.setup()
	_, m, _ := e.do("GET", "/api/log", nil, nil)
	if got := m["entries"].([]any)[0].(map[string]any)["text"]; got != "subscription wg0: нет рукопожатия" {
		t.Fatalf("по умолчанию журнал без перевода: %v", got)
	}
	_, m, _ = e.do("GET", "/api/log", nil, map[string]string{"X-Lang": "en"})
	if got := m["entries"].([]any)[0].(map[string]any)["text"]; got != "subscription wg0: no handshake" {
		t.Fatalf("английский интерфейс: %v", got)
	}
	// сам журнал в памяти не изменился
	if es, _ := j.Since(0, 0); es[0].Text != "subscription wg0: нет рукопожатия" {
		t.Fatalf("исходная запись журнала испорчена: %q", es[0].Text)
	}
}
