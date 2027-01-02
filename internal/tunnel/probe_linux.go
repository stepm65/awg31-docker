//go:build linux

package tunnel

import (
	"context"
	"fmt"
	"net"
	"sync/atomic"
	"syscall"
	"time"
)

// Probe открывает TCP-соединение с target через туннель name: сокет получает
// метку ProbeMark(таблица туннеля), правило fwmark из хуков направляет его в
// таблицу этого туннеля, а SO_BINDTODEVICE не даёт пакету уйти мимо.
// Возвращает время установки соединения.
func (m *Manager) Probe(ctx context.Context, name, target string) (time.Duration, error) {
	table := m.Table(name)
	if table == 0 {
		return 0, ErrNotUp
	}
	mark := ProbeMark(table)
	d := net.Dialer{Timeout: 5 * time.Second, Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) { serr = markAndBind(int(fd), mark, name) }); err != nil {
			return err
		}
		return serr
	}}
	start := time.Now()
	conn, err := d.DialContext(ctx, "tcp", target)
	if err != nil {
		return 0, err
	}
	_ = conn.Close()
	return time.Since(start), nil
}

// DialVia соединяется с addr через туннель name; имена разрешаются тоже через него, у публичных
// DNS-серверов. check проверяет каждый адрес назначения перед соединением.
func (m *Manager) DialVia(ctx context.Context, name, addr string, check func(addr string) error) (net.Conn, error) {
	return m.DialViaControl(ctx, name, addr, check, nil)
}

// DialViaControl — то же, а control настраивает сокет до соединения (пароль BGP).
func (m *Manager) DialViaControl(ctx context.Context, name, addr string, check func(addr string) error, control func(fd int) error) (net.Conn, error) {
	table := m.Table(name)
	if table == 0 {
		return nil, ErrNotUp
	}
	return m.dialTable(ctx, name, table, addr, check, control)
}

func (m *Manager) dialTable(ctx context.Context, name string, table int, addr string, check func(addr string) error, control func(fd int) error) (net.Conn, error) {
	mark := ProbeMark(table)
	bind := func(c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) { serr = markAndBind(int(fd), mark, name) }); err != nil {
			return err
		}
		return serr
	}
	var tries atomic.Int32
	res := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		server := []string{"1.1.1.1:53", "8.8.8.8:53"}[(tries.Add(1)-1)%2]
		d := net.Dialer{Timeout: 5 * time.Second, Control: func(_, _ string, c syscall.RawConn) error { return bind(c) }}
		return d.DialContext(ctx, network, server)
	}}
	d := net.Dialer{Timeout: 15 * time.Second, Resolver: res, Control: func(_, address string, c syscall.RawConn) error {
		if err := check(address); err != nil {
			return err
		}
		if err := bind(c); err != nil || control == nil {
			return err
		}
		var serr error
		if err := c.Control(func(fd uintptr) { serr = control(int(fd)) }); err != nil {
			return err
		}
		return serr
	}}
	return d.DialContext(ctx, "tcp4", addr) // IPv6 внутри туннеля есть не у всех серверов
}

// markAndBind ставит сокету метку пробы и привязывает его к интерфейсу туннеля.
func markAndBind(fd, mark int, iface string) error {
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_MARK, mark); err != nil {
		return fmt.Errorf("SO_MARK: %w", err)
	}
	if err := syscall.SetsockoptString(fd, syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, iface); err != nil {
		return fmt.Errorf("SO_BINDTODEVICE: %w", err)
	}
	return nil
}
