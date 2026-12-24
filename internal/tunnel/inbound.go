package tunnel

import (
	"context"
	"fmt"
)

// Клиентский туннель нужен для исходящего трафика. Без фильтра другая сторона (сервер VPN или
// другие его клиенты) могла бы сама открыть соединение к веб-консоли и DNS контейнера, а через
// пересылку — и к устройствам домашней сети. Поэтому из туннеля принимаются только ответы на
// соединения, начатые отсюда. Серверный профиль (к нему подключаются клиенты) не ограничивается.
const inboundChain = "AWG31IN"

func (m *Manager) filterTools() []string {
	if m.opts.IPv6 {
		return []string{"iptables", "ip6tables"}
	}
	return []string{"iptables"}
}

// blockInbound закрывает входящие соединения из туннеля name. Вызывается до awg-quick up: правило по
// имени интерфейса действует с первого пакета. Туннель поднимается и при ошибке, но она видна в
// журнале и в интерфейсе.
func (m *Manager) blockInbound(ctx context.Context, name string) error {
	var first error
	for _, tool := range m.filterTools() {
		if err := m.blockInboundWith(ctx, tool, name); err != nil && first == nil {
			first = err // второй протокол закрывается в любом случае
		}
	}
	return first
}

func (m *Manager) blockInboundWith(ctx context.Context, tool, name string) error {
	run := func(args ...string) error {
		_, err := m.r.Run(ctx, tool, append([]string{"-w"}, args...)...)
		return err
	}
	if run("-C", inboundChain, "-j", "DROP") != nil {
		_ = run("-N", inboundChain)
		if err := run("-F", inboundChain); err != nil {
			return err
		}
		if run("-A", inboundChain, "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-j", "RETURN") != nil {
			// в ядре нет проверки состояния: закрываем хотя бы новые соединения TCP
			if err := run("-A", inboundChain, "-p", "tcp", "--syn", "-j", "DROP"); err != nil {
				return err
			}
			for _, chain := range []string{"INPUT", "FORWARD"} {
				if run("-C", chain, "-i", name, "-j", inboundChain) != nil {
					if err := run("-I", chain, "1", "-i", name, "-j", inboundChain); err != nil {
						return err
					}
				}
			}
			return fmt.Errorf("%s: в ядре нет модуля conntrack, закрыт только TCP", tool)
		}
		if err := run("-A", inboundChain, "-j", "DROP"); err != nil {
			return err
		}
	}
	for _, chain := range []string{"INPUT", "FORWARD"} {
		if run("-C", chain, "-i", name, "-j", inboundChain) == nil {
			continue
		}
		if err := run("-I", chain, "1", "-i", name, "-j", inboundChain); err != nil {
			return err
		}
	}
	return nil
}

// unblockInbound убирает правила туннеля name (после awg-quick down).
func (m *Manager) unblockInbound(ctx context.Context, name string) {
	for _, tool := range m.filterTools() {
		for _, chain := range []string{"INPUT", "FORWARD"} {
			for i := 0; i < 4; i++ { // правило могло остаться и от прошлого запуска
				if _, err := m.r.Run(ctx, tool, "-w", "-D", chain, "-i", name, "-j", inboundChain); err != nil {
					break
				}
			}
		}
	}
}

// InboundError — почему входящие соединения из туннеля не закрыты ("" — закрыты или разрешены настройкой).
func (m *Manager) InboundError() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inboundErr
}
