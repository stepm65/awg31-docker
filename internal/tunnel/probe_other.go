//go:build !linux

package tunnel

import (
	"context"
	"errors"
	"net"
	"time"
)

// Probe через конкретный туннель есть только в Linux.
func (m *Manager) Probe(context.Context, string, string) (time.Duration, error) {
	return 0, errors.New("проба через туннель работает только в Linux")
}

// DialVia — соединение через конкретный туннель — есть только в Linux.
func (m *Manager) DialVia(context.Context, string, string, func(string) error) (net.Conn, error) {
	return nil, errors.New("проба через туннель работает только в Linux")
}

// DialViaControl — см. DialVia.
func (m *Manager) DialViaControl(context.Context, string, string, func(string) error, func(int) error) (net.Conn, error) {
	return nil, errors.New("проба через туннель работает только в Linux")
}

func (m *Manager) dialTable(context.Context, string, int, string, func(string) error, func(int) error) (net.Conn, error) {
	return nil, errors.New("проба через туннель работает только в Linux")
}
