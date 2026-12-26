//go:build linux

package bgpfeed

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"syscall"
)

var errNoMD5 = errors.New("ядро роутера не поддерживает пароль BGP (TCP MD5)")

// setMD5 ставит сокету пароль TCP MD5 (RFC 2385) для адреса сервера: struct tcp_md5sig из linux/tcp.h.
func setMD5(fd int, peer netip.Addr, key string) error {
	const optMD5 = 14 // TCP_MD5SIG
	b := make([]byte, 216)
	binary.NativeEndian.PutUint16(b[0:], syscall.AF_INET)
	a := peer.As4()
	copy(b[4:], a[:])
	binary.NativeEndian.PutUint16(b[130:], uint16(len(key)))
	copy(b[136:], key)
	if err := syscall.SetsockoptString(fd, syscall.IPPROTO_TCP, optMD5, string(b)); err != nil {
		return errNoMD5
	}
	return nil
}
