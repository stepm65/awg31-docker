package subsync

import (
	"time"

	"awg31/internal/store"
)

// Warning — подписка на исходе. Expire != 0 — о сроке (Unix), иначе о трафике.
type Warning struct {
	Left, Total int64 // байты
	Expire      int64
}

const (
	trafficShare = 10                 // предупредить, когда осталось не больше 1/10 лимита
	expireSoon   = 3 * 24 * time.Hour // и за три дня до конца срока
)

// usageWarnings сравнивает сведения подписки с тем, о чём уже предупредили, и возвращает новое.
// Ступень хранится в x: после перезапуска повтора нет, а новый период или продление её сбрасывают.
func usageWarnings(x *store.Sub, now time.Time) []Warning {
	traffic, expire := 0, 0
	u := x.Usage
	if u == nil {
		return nil // сервер временно не прислал сведений: ступени помним
	}
	left := max(0, u.Total-u.Upload-u.Download)
	switch {
	case u.Total <= 0:
	case left == 0:
		traffic = 2
	case left <= u.Total/trafficShare:
		traffic = 1
	}
	if u.Expire > 0 {
		switch d := time.Unix(u.Expire, 0).Sub(now); {
		case d <= 0:
			expire = 2
		case d <= expireSoon:
			expire = 1
		}
	}
	var out []Warning
	if traffic > x.WarnTraffic {
		out = append(out, Warning{Left: left, Total: u.Total})
	}
	if expire > x.WarnExpire {
		out = append(out, Warning{Expire: u.Expire})
	}
	x.WarnTraffic, x.WarnExpire = traffic, expire
	return out
}
