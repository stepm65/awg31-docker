package web

import (
	"context"
	"net/http"
	"slices"
	"time"

	"awg31/internal/tunnel"
)

// HealthHandler — проба для /tool/netwatch RouterOS. Отвечает только кодом (200/503) и пустым телом,
// поэтому без авторизации ничего не раскрывает.
//
// 200 — есть хотя бы один живой туннель. Поднятого интерфейса мало: dead сообщает, что проверки туннеля
// подряд не проходят (сервер молчит), а при maxHandshake > 0 нужно ещё и свежее рукопожатие. Остальные
// туннели при этом могут лежать: трафик идёт через живой. Профили-серверы (без адреса у собеседника) ничего
// не говорят о VPN и учитываются, только если других нет.
func HealthHandler(tm *tunnel.Manager, maxHandshake time.Duration, dead func(name string) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !Alive(r.Context(), tm, maxHandshake, dead) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// Alive — есть ли живой туннель, по тем же правилам, что у пробы.
func Alive(ctx context.Context, tm *tunnel.Manager, maxHandshake time.Duration, dead func(name string) bool) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ifaces, err := tm.Status(ctx)
	client := func(p tunnel.Peer) bool { return p.Endpoint != "" }
	now := time.Now().Unix()
	alive, clients := false, false
	for _, i := range ifaces {
		if !slices.ContainsFunc(i.Peers, client) {
			continue
		}
		clients = true
		fresh := maxHandshake <= 0 || slices.ContainsFunc(i.Peers, func(p tunnel.Peer) bool {
			return client(p) && p.LatestHandshake != 0 && now-p.LatestHandshake <= int64(maxHandshake/time.Second)
		})
		if fresh && (dead == nil || !dead(i.Name)) {
			alive = true
		}
	}
	return err == nil && (alive || (!clients && len(ifaces) > 0))
}
