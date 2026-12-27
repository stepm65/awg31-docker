package policy

import "strings"

// Blocks делит текст правил на правила так же, как их показывает редактор: блок «#@ Имя» до пустой
// строки — одно правило, строки без заголовка — каждая сама по себе, кроме идущих подряд простых
// условий с одним назначением. Возвращает номер правила для каждой строки с условием (в том числе
// выключенной «#~») и число правил.
func Blocks(text string) (of map[int]int, count int) {
	of = map[int]int{}
	head, prev := false, "" // внутри блока с заголовком; назначение предыдущей простой строки
	for i, raw := range strings.Split(text, "\n") {
		tr := strings.TrimSpace(raw)
		body, off := strings.CutPrefix(tr, "#~")
		switch {
		case tr == "":
			head, prev = false, ""
			continue
		case strings.HasPrefix(tr, "#@"):
			head, prev = true, ""
			count++
			continue
		case strings.HasPrefix(tr, "#") && !off:
			prev = ""
			continue
		}
		if !head {
			f := strings.Fields(body)
			key := ""
			if len(f) == 2 && !strings.Contains(strings.ToLower(f[1]), "geosite:") && !strings.Contains(strings.ToLower(f[1]), "geoip:") {
				key = tr[:len(tr)-len(body)] + f[0]
			}
			if key == "" || key != prev {
				count++
			}
			prev = key
		}
		of[i+1] = count
	}
	return of, count
}
