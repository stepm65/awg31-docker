package geo

import (
	"context"
	"errors"
	"time"
)

// Списки качаются в фоне и не должны мешать остальному: сразу идёт только один файл, и канал он
// занимает не целиком. Чтобы большой файл не задерживал маленькие, очередь переходит от одного к
// другому каждые turn: соединение при этом не рвётся, просто из него временно не читают.

// pace — скорость и очередь скачиваний.
type pace struct {
	turn    time.Duration // столько файл качается, если его ждут другие
	settle  time.Duration // в начале замера: дочитать то, что уже накопилось
	measure time.Duration // сам замер скорости канала
	hold    time.Duration // столько действует результат замера
	share   float64       // какую долю канала занимать
	low     float64       // байт в секунду: медленнее не притормаживаем
	high    float64       // быстрее не качаем
}

var pacing = pace{turn: 10 * time.Second, settle: time.Second, measure: 2 * time.Second, hold: time.Minute,
	share: 0.6, low: 48 << 10, high: 3 << 20}

// gate — очередь на скачивание: место одно.
type gate chan struct{}

// enter ждёт своей очереди.
func (g gate) enter(ctx context.Context) error {
	select {
	case g <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g gate) leave() { <-g }

// limiter держит скорость одного соединения: замеряет канал и дальше занимает только его часть.
type limiter struct {
	start time.Time // начало текущего отрезка
	bytes float64   // прочитано за отрезок
	rate  float64   // 0 — идёт замер
	ready bool      // накопленное дочитано, замер начат
}

// took учитывает n прочитанных байт и говорит, сколько подождать.
func (l *limiter) took(n int, now time.Time) time.Duration {
	if l.start.IsZero() {
		l.start = now
	}
	spent := now.Sub(l.start)
	if l.rate == 0 {
		if !l.ready {
			if spent >= pacing.settle {
				l.start, l.bytes, l.ready = now, 0, true
			}
			// и во время замера быстрее верхнего предела не качаем
			l.bytes += float64(n)
			return l.lag(pacing.high, spent)
		}
		l.bytes += float64(n)
		if spent < pacing.measure {
			return l.lag(pacing.high, spent)
		}
		l.rate = min(max(l.bytes/spent.Seconds()*pacing.share, pacing.low), pacing.high)
		l.start, l.bytes = now, 0
		return 0
	}
	l.bytes += float64(n)
	if spent >= pacing.hold {
		*l = limiter{start: now}
		return 0
	}
	return l.lag(l.rate, spent)
}

func (l *limiter) lag(rate float64, spent time.Duration) time.Duration {
	return max(0, time.Duration(l.bytes/rate*float64(time.Second))-spent)
}

// permanent — ошибка не в связи: повтор через минуту даст то же самое, а трафик уйдёт.
type permanent struct{ error }

func (p permanent) Unwrap() error { return p.error }

func isPermanent(err error) bool {
	var p permanent
	return errors.As(err, &p) || errors.Is(err, errFormat) || isRefused(err)
}

// giveUp — столько не пробуем снова сами после ошибки, которая не в связи. Кнопка «Скачать» работает.
const giveUp = 24 * time.Hour
