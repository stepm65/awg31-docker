package version

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Версия живёт в одном файле VERSION. Тест не даёт ей разойтись с README:
// именно такое расхождение (код 1.7.6, документация 1.7.7) нашлось в оригинале.
func TestVersionFileIsSemverAndMatchesReadmes(t *testing.T) {
	raw, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	v := strings.TrimSpace(string(raw))
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
		t.Fatalf("VERSION %q не похожа на MAJOR.MINOR.PATCH", v)
	}
	// Манифесты MikroTik ссылаются на образ с тем же тегом.
	for _, name := range []string{"routeros/app.yaml", "routeros/install-container.rsc"} {
		doc, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(doc), "awg31-docker:"+v+"\"") && !strings.Contains(string(doc), "awg31-docker:"+v+"\n") {
			t.Errorf("%s: образ должен иметь тег %s", name, v)
		}
	}
	for _, name := range []string{"README.md", "README.ru.md"} {
		doc, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(doc), "**"+v+"**") {
			t.Errorf("%s: не найдена отметка версии **%s**", name, v)
		}
	}
}

// Ссылки на файлы релиза (одна команда установки на MikroTik, магазин /app) закреплены на тег версии.
// Забытая при подъёме версии ссылка отправила бы пользователя на старый скрипт, поэтому все такие
// ссылки в README, документации и манифестах обязаны вести на тег из VERSION.
func TestPinnedReleaseLinksPointAtCurrentVersion(t *testing.T) {
	raw, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	v := strings.TrimSpace(string(raw))
	link := regexp.MustCompile(`stepm65/awg31-docker/(v\d+\.\d+\.\d+)/`)
	for _, name := range []string{
		"README.md", "README.ru.md", "docs/MIKROTIK.md",
		"routeros/app.yaml", "routeros/store.yaml", "routeros/install-container.rsc", "routeros/install.rsc", "routeros/check.rsc",
	} {
		doc, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		// раздел о возврате намеренно ведёт на прежнюю версию
		text := regexp.MustCompile(`(?s)\n## Возврат на прежнюю версию\n.*?\n## `).ReplaceAllString(string(doc), "\n## ")
		found := link.FindAllStringSubmatch(text, -1)
		if len(found) == 0 {
			t.Errorf("%s: нет ссылки на файл релиза v%s", name, v)
		}
		for _, m := range found {
			if m[1] != "v"+v {
				t.Errorf("%s: ссылка закреплена на %s, а версия %s", name, m[1], v)
			}
		}
	}
}
