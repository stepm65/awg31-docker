package store

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// VPNDown — что роутер делает с трафиком из правил, пока VPN не работает: контейнер остановлен или нет ни
// одного живого туннеля. Except — устройства, с которыми надо поступать наоборот.
type VPNDown struct {
	Direct bool     `json:"direct"`
	Except []string `json:"except,omitempty"`
}

// Access — с каких адресов открывается консоль.
type Access struct {
	On    bool     `json:"on"`
	Addrs []string `json:"addrs,omitempty"`
}

// MaxAccess — сколько адресов и сетей можно указать.
const MaxAccess = 64

func prefixOf(s string) (netip.Prefix, bool) {
	p, ok := Device{Addr: s}.Prefix()
	if !ok || p.Bits() == 0 {
		return netip.Prefix{}, false
	}
	return p, true
}

// short — адрес без длины, если это один узел.
func short(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

// Has — открыта ли консоль для адреса.
func (a *Access) Has(ip netip.Addr) bool {
	if a == nil || !a.On {
		return true
	}
	ip = ip.Unmap().WithZone("")
	for _, s := range a.Addrs {
		if p, ok := prefixOf(s); ok && p.Contains(ip) {
			return true
		}
	}
	return false
}

// NewAccess проверяет список. me — адрес того, кто его меняет: он остаётся в списке всегда.
func NewAccess(on bool, addrs []string, me netip.Addr) (*Access, error) {
	a := &Access{On: on}
	for _, s := range addrs {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		p, ok := prefixOf(s)
		if !ok {
			return nil, fmt.Errorf("%q: нужен адрес или сеть, например 192.168.88.15 или 192.168.88.0/24", s)
		}
		if k := short(p); !slices.Contains(a.Addrs, k) {
			a.Addrs = append(a.Addrs, k)
		}
	}
	if on {
		if !me.IsValid() {
			return nil, errors.New("ваш адрес неизвестен: ограничение закрыло бы консоль и вам")
		}
		if me = me.Unmap().WithZone(""); !a.Has(me) {
			a.Addrs = append([]string{me.String()}, a.Addrs...)
		}
	}
	if len(a.Addrs) > MaxAccess {
		return nil, fmt.Errorf("адресов не больше %d", MaxAccess)
	}
	return a, nil
}
