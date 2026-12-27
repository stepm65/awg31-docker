package subsync

import (
	"testing"
	"time"

	"awg31/internal/store"
)

// О каждой ступени — одно предупреждение; новый период и продление начинают заново.
func TestUsageWarnings(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	day := int64(24 * 3600)
	x := &store.Sub{}
	step := func(name string, used, total, expire int64, traffic, exp int) {
		t.Helper()
		x.Usage = &store.SubUsage{Download: used, Total: total, Expire: expire}
		nt, ne := 0, 0
		for _, w := range usageWarnings(x, now) {
			if w.Expire != 0 {
				ne++
			} else {
				nt++
			}
		}
		if nt != traffic || ne != exp {
			t.Errorf("%s: о трафике %d (ждали %d), о сроке %d (ждали %d)", name, nt, traffic, ne, exp)
		}
	}
	far, soon := now.Unix()+30*day, now.Unix()+2*day
	step("всё в порядке", 50, 100, far, 0, 0)
	step("без лимита и срока", 1<<40, 0, 0, 0, 0)
	step("осталась десятая часть", 90, 100, far, 1, 0)
	step("повтор", 95, 100, far, 0, 0)
	step("кончился", 120, 100, soon, 1, 1)
	x.Usage = nil
	if w := usageWarnings(x, now); len(w) != 0 || x.WarnTraffic != 2 {
		t.Errorf("нет сведений: %v %+v", w, x)
	}
	step("сведения вернулись", 120, 100, soon, 0, 0)
	step("новый период, срок вышел", 0, 100, now.Unix(), 0, 1)
	step("продлили", 0, 100, far, 0, 0)
	step("снова на исходе", 99, 100, soon, 1, 1)
}
