package english

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func verbs(s string) string { return strings.Join(verbRE.FindAllString(s, -1), "") }

// sample подставляет вместо глаголов примеры, одинаковые для русского и английского текста.
func sample(s string) string {
	return verbRE.ReplaceAllStringFunc(s, func(v string) string {
		switch v {
		case "%d":
			return "7"
		case "%q":
			return `"x"`
		}
		return "ARG"
	})
}

func TestTableIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range pairs {
		if p.ru == "" || p.en == "" {
			t.Errorf("пустая запись: %q → %q", p.ru, p.en)
		}
		if seen[p.ru] {
			t.Errorf("русский текст повторяется: %q", p.ru)
		}
		seen[p.ru] = true
		if !HasCyrillic(p.ru) {
			t.Errorf("в русском тексте нет кириллицы: %q", p.ru)
		}
		if verbs(p.ru) != verbs(p.en) {
			t.Errorf("глаголы не совпадают: %q (%s) → %q (%s)", p.ru, verbs(p.ru), p.en, verbs(p.en))
		}
		for _, r := range p.en {
			if r >= 0x80 {
				t.Errorf("перевод должен быть ASCII: %q", p.en)
				break
			}
		}
		if strings.Contains(p.en, "%%") || strings.Contains(p.ru, "%%") {
			t.Errorf("«%%%%» в таблице не поддерживается: %q", p.ru)
		}
	}
}

// Каждая запись переводит саму себя: так видно, что более общий шаблон не
// перехватывает более определённый.
func TestEveryEntryTranslatesItself(t *testing.T) {
	for _, p := range pairs {
		in, want := sample(p.ru), sample(p.en)
		if got := Text(in); got != want {
			t.Errorf("Text(%q)\n  получено  %q\n  ожидалось %q", in, got, want)
		}
	}
}

func TestEveryRussianStringLiteralIsInTheTable(t *testing.T) {
	known := map[string]bool{}
	for _, p := range pairs {
		known[p.ru] = true
	}
	root, _ := filepath.Abs("../..")
	fset := token.NewFileSet()
	checked := 0
	err := filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() && (fi.Name() == ".git" || fi.Name() == "node_modules") {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		// table.go — сама таблица; journal.go ищет русские слова в строках журнала
		// (это образцы поиска, а не сообщения)
		if fi.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") ||
			rel == "internal/english/table.go" || rel == "internal/journal/journal.go" ||
			rel == "internal/store/managed.go" { // названия готовых правил
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			bl, ok := n.(*ast.BasicLit)
			if !ok || bl.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(bl.Value)
			if err != nil || !HasCyrillic(s) {
				return true
			}
			checked++
			// шаблоны уведомлений ru/en лежат в notify рядом друг с другом
			if !known[s] {
				t.Errorf("%s:%d: русской строки нет в таблице перевода (internal/english/table.go): %q", rel, fset.Position(bl.Pos()).Line, s)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 200 {
		t.Fatalf("проверено слишком мало строк (%d): обход исходников не работает", checked)
	}
}

func TestTextTranslatesInsideLongerStrings(t *testing.T) {
	for in, want := range map[string]string{
		// английский префикс перед русским сообщением
		"subscription wg0: BGP: неверный маркер": "subscription wg0: BGP: invalid marker",
		// вложенное сообщение внутри шаблона с %w
		"профиль main: некорректный URL: слишком много перенаправлений": "profile main: invalid URL: too many redirects",
		// динамические части сохраняются дословно
		`группа «pool»: участник «a» повторяется`:              `group "pool": member "a" is repeated`,
		"строка 12: параметр MTU повторяется":                  "line 12: parameter MTU is repeated",
		"MTU 1000 меньше минимума IPv6 (1280), поднят до 1280": "MTU 1000 is below the IPv6 minimum (1280), raised to 1280",
		`DoH: неожиданный тип "text/html"`:                     `DoH: unexpected type "text/html"`,
		// сообщение собрано из кусков: «группа «» + имя + «»: профиль «» + …
		`группа «a»: профиль «b» — сервер, в группу его добавить нельзя`: `group "a": profile "b" - a server; it cannot be added to a group`,
		"набор x: файл ещё не скачан":                                    "set x: the file has not been downloaded yet",
		// русский текст до и после шаблона тоже переводится
		"нет ответа; ожидалось число от 1 до 5, нет рукопожатия": "no response; a number from 1 to 5 expected, no handshake",
		// сообщение в середине строки, дальше английский текст
		"сервер 10.0.0.1 ответил HTTP 500 (retry in 5 s)": "server 10.0.0.1 answered HTTP 500 (retry in 5 s)",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q)\n  получено  %q\n  ожидалось %q", in, got, want)
		}
	}
}

func TestTextLeavesOtherStringsAlone(t *testing.T) {
	for _, in := range []string{
		"",
		"plain ASCII message: 100% [ok]",
		"unknown option %s",
	} {
		if got := Text(in); got != in {
			t.Errorf("Text(%q) = %q: строка без кириллицы не меняется", in, got)
		}
	}
	// неизвестное русское сообщение остаётся как есть (дальше его ждёт транслит в журнале)
	if got := Text("совсем неизвестная фраза"); got != "совсем неизвестная фраза" {
		t.Errorf("неизвестная фраза изменена: %q", got)
	}
}

func TestQuotedArgumentsAreNotTranslated(t *testing.T) {
	// имя в кавычках — данные пользователя, даже если похоже на фрагмент таблицы
	if got, want := Text(`DoH: неожиданный тип "набор "`), `DoH: unexpected type "набор "`; got != want {
		t.Fatalf("содержимое %%q не должно переводиться: %q, ожидалось %q", got, want)
	}
}

func TestLinesAndRecursionLimit(t *testing.T) {
	in := []string{"нет рукопожатия", "ok"}
	got := Lines(in)
	if got[0] != "no handshake" || got[1] != "ok" || in[0] != "нет рукопожатия" {
		t.Fatalf("Lines: %q (исходный срез менять нельзя: %q)", got, in)
	}
	if Lines(nil) != nil {
		t.Fatal("Lines(nil)")
	}
}
