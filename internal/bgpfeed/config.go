// Package bgpfeed получает списки сетей от внешних BGP-серверов (antifilter и подобных) и отдаёт их
// правилам как категории geoip:bgp:<сервер>:<список>. Наружу ничего не анонсируется.
package bgpfeed

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"awg31/internal/store"
)

const (
	MaxFeeds     = 8
	DefaultLimit = 50000
	MaxLimit     = 200000
	All          = "all" // список «всё, что прислал сервер»
	maxLists     = 400   // разных меток на сервер
)

// Способы соединения с сервером.
const (
	ViaVPN    = "vpn"
	ViaDirect = "direct"
	ViaAuto   = "auto" // сначала через VPN, не вышло — напрямую
)

// Preset — известный публичный сервер. Что означают его метки, знает интерфейс (BGP_LISTS в app.js).
type Preset struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Addr     string `json:"addr"`
	RemoteAS uint32 `json:"remote_as"`
}

// Presets — по документации серверов (26.12.2026).
var Presets = []Preset{
	{"antifilter-download", "antifilter.download", "45.154.73.71", 65432},
	{"antifilter-network", "antifilter.network", "51.75.66.20", 65444},
}

var reID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)

// ParseAddr разбирает адрес сервера: IPv4 или IPv4:порт.
func ParseAddr(s string) (netip.AddrPort, error) {
	s = strings.TrimSpace(s)
	ap, err := netip.ParseAddrPort(s)
	if err != nil {
		a, aerr := netip.ParseAddr(s)
		if aerr != nil {
			return ap, errors.New("адрес сервера: IPv4 или IPv4:порт")
		}
		ap = netip.AddrPortFrom(a, 179)
	}
	a := ap.Addr()
	if !a.Is4() || ap.Port() == 0 || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() {
		return ap, errors.New("адрес сервера: IPv4 или IPv4:порт")
	}
	return ap, nil
}

// Normalize приводит настройку к одному виду и заполняет значения по умолчанию.
func Normalize(f store.BGPFeed) store.BGPFeed {
	f.ID, f.Name, f.Addr = strings.ToLower(strings.TrimSpace(f.ID)), strings.TrimSpace(f.Name), strings.TrimSpace(f.Addr)
	if ap, err := ParseAddr(f.Addr); err == nil {
		f.Addr = ap.String()
		if ap.Port() == 179 {
			f.Addr = ap.Addr().String()
		}
	}
	if f.Name == "" {
		f.Name = f.Addr
	}
	if f.Via == "" {
		f.Via = ViaVPN
	}
	if f.Limit == 0 {
		f.Limit = DefaultLimit
	}
	if a, err := netip.ParseAddr(f.RouterID); err != nil || !a.Is4() {
		var b [3]byte
		_, _ = rand.Read(b[:])
		f.RouterID = netip.AddrFrom4([4]byte{10, b[0], b[1], b[2] | 1}).String()
	}
	return f
}

// Validate проверяет список серверов.
func Validate(list []store.BGPFeed) error {
	if len(list) > MaxFeeds {
		return fmt.Errorf("BGP-серверов не больше %d", MaxFeeds)
	}
	seen := map[string]bool{}
	for _, f := range list {
		bad := func(s string) error { return fmt.Errorf("BGP-сервер «%s»: %s", f.Name, s) }
		_, err := ParseAddr(f.Addr)
		switch {
		case !reID.MatchString(f.ID):
			return bad("имя в правилах: латиница в нижнем регистре, цифры и -, до 24 знаков")
		case seen[f.ID]:
			return bad("такое имя в правилах уже есть")
		case len(f.Name) > 120:
			return bad("слишком длинное название")
		case err != nil:
			return bad(err.Error())
		case f.RemoteAS == 0 || f.LocalAS == 0:
			return bad("укажите оба номера AS")
		case f.RemoteAS == f.LocalAS:
			return bad("AS контейнера должен отличаться от AS сервера")
		case f.Via != ViaVPN && f.Via != ViaDirect && f.Via != ViaAuto:
			return bad("подключение: vpn, direct или auto")
		case len(f.Pass) > 80:
			return bad("пароль длиннее 80 знаков")
		case f.Limit < 1 || f.Limit > MaxLimit:
			return bad(fmt.Sprintf("предел сетей: 1–%d", MaxLimit))
		}
		seen[f.ID] = true
	}
	return nil
}
