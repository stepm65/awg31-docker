// Package english переводит сообщения программы с русского на английский.
//
// Тексты ошибок и причин записаны по-русски прямо в коде (их видит русский
// интерфейс). Английскому интерфейсу, журналу контейнера (RouterOS показывает
// только ASCII), ответам API и уведомлениям нужен тот же текст по-английски.
// Вместо двух копий каждого сообщения в коде здесь лежит таблица «русский
// шаблон → английский шаблон» (table.go), а Text находит в произвольной строке
// известные шаблоны и подставляет перевод. Динамические части (%s, %d, %q, %w)
// переносятся как есть, вложенные русские сообщения (%w, %v) переводятся
// рекурсивно. Что в таблице не нашлось, остаётся как было.
//
// Тест TestEveryRussianStringLiteralIsInTheTable обходит исходники и требует,
// чтобы каждая русская строка из кода была в таблице: новое сообщение без
// перевода не пройдёт проверку.
package english

import (
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// maxDepth ограничивает вложенность разбора (перевод внутри перевода).
const maxDepth = 8

var (
	once  sync.Once
	exact map[string]string // шаблоны без глаголов: целиком совпавшая строка
	tmpls []tmpl            // шаблоны с глаголами, самые определённые первыми
	frags *strings.Replacer // шаблоны без глаголов: фрагменты внутри строки
)

type tmpl struct {
	re  *regexp.Regexp
	en  []string // английский текст, разрезанный по глаголам
	arg []byte   // вид каждого глагола: s, d, q
}

var verbRE = regexp.MustCompile(`%[dqsvw]`)

// HasCyrillic сообщает, что в строке есть кириллица.
func HasCyrillic(s string) bool {
	for _, r := range s {
		if r >= 0x80 && unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

// Text переводит русские сообщения внутри s на английский. Строка без
// кириллицы возвращается как есть.
func Text(s string) string {
	if !HasCyrillic(s) {
		return s
	}
	once.Do(build)
	return translate(s, 0)
}

// Lines переводит каждую строку списка.
func Lines(in []string) []string {
	if len(in) == 0 {
		return in
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = Text(s)
	}
	return out
}

func build() {
	exact = map[string]string{}
	type lit struct {
		ru, en string
		n      int
	}
	var withVerbs []lit
	var fr []lit
	for _, p := range pairs {
		if !verbRE.MatchString(p.ru) {
			exact[p.ru] = p.en
			fr = append(fr, lit{p.ru, p.en, len(p.ru)})
			continue
		}
		withVerbs = append(withVerbs, lit{p.ru, p.en, len(verbRE.ReplaceAllString(p.ru, ""))})
	}
	// чем больше неизменного текста у шаблона, тем он определённее
	sort.SliceStable(withVerbs, func(i, j int) bool { return withVerbs[i].n > withVerbs[j].n })
	sort.SliceStable(fr, func(i, j int) bool { return fr[i].n > fr[j].n })

	for _, l := range withVerbs {
		tmpls = append(tmpls, compile(l.ru, l.en))
	}
	args := make([]string, 0, 2*len(fr))
	for _, l := range fr {
		args = append(args, l.ru, l.en)
	}
	frags = strings.NewReplacer(args...)
}

// compile превращает русский шаблон в регулярное выражение: глаголы становятся
// группами захвата. Если шаблон оканчивается произвольным текстом (%s, %v, %w),
// он тянется до конца строки; иначе (число, строка в кавычках, обычный текст)
// привязки к концу нет, и за сообщением может идти ещё что-то.
func compile(ru, en string) tmpl {
	var re strings.Builder
	re.WriteString("(?s)")
	var kinds []byte
	last := 0
	for _, loc := range verbRE.FindAllStringIndex(ru, -1) {
		re.WriteString(regexp.QuoteMeta(ru[last:loc[0]]))
		switch ru[loc[0]+1] {
		case 'd':
			re.WriteString(`(-?[0-9]+)`)
			kinds = append(kinds, 'd')
		case 'q':
			re.WriteString(`("(?:[^"\\]|\\.)*")`)
			kinds = append(kinds, 'q')
		default:
			re.WriteString(`(.*?)`)
			kinds = append(kinds, 's')
		}
		last = loc[1]
	}
	re.WriteString(regexp.QuoteMeta(ru[last:]))
	if last == len(ru) && kinds[len(kinds)-1] == 's' {
		re.WriteString("$")
	}
	return tmpl{re: regexp.MustCompile(re.String()), en: verbRE.Split(en, -1), arg: kinds}
}

func translate(s string, depth int) string {
	if depth > maxDepth || !HasCyrillic(s) {
		return s
	}
	if en, ok := exact[s]; ok {
		return en
	}
	for _, t := range tmpls {
		m := t.re.FindStringSubmatchIndex(s)
		if m == nil {
			continue
		}
		var b strings.Builder
		b.WriteString(translate(s[:m[0]], depth+1))
		for i, kind := range t.arg {
			b.WriteString(t.en[i])
			part := s[m[2+2*i]:m[3+2*i]]
			if kind == 's' {
				part = translate(part, depth+1)
			}
			b.WriteString(part)
		}
		b.WriteString(t.en[len(t.arg)])
		b.WriteString(translate(s[m[1]:], depth+1))
		return b.String()
	}
	return frags.Replace(s)
}
