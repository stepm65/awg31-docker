//go:build !linux

package bgpfeed

import (
	"errors"
	"net/netip"
)

var errNoMD5 = errors.New("ядро роутера не поддерживает пароль BGP (TCP MD5)")

func setMD5(int, netip.Addr, string) error { return errNoMD5 }
