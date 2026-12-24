package tunnel

import (
	"context"
	"fmt"
	"strconv"
)

// Клиентский туннель нужен для исходящего трафика. Без фильтра другая сторона (сервер VPN или
// другие его клиенты) могла бы сама открыть соединение к веб-консоли и DNS контейнера, а через
// пересылку — и к устройствам домашней сети. Поэтому из туннеля принимаются только ответы на
// соединения, начатые отсюда. Тем, кто ходит в домашнюю сеть через VPN, это выключает
// переключатель на странице туннеля или AWG_TUNNEL_INBOUND=allow. Серверный профиль (к нему подключаются клиенты) не ограничивается.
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

// InboundError — почему доступ через туннель name работает не так, как настроено ("" — всё в порядке).
func (m *Manager) InboundError(name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inboundErrs[name]
}

// inboundMark — метка соединений, пришедших из туннеля с таблицей table. Приоритет правила для неё
// равен номеру таблицы: он меньше приоритетов правил политики и общего правила LAN.
func inboundMark(table int) string { return fmt.Sprintf("0x%x", 0x32000000|table) }

func (m *Manager) inboundRules(name string, table int) [][]string {
	mark, lan := inboundMark(table), m.opts.LanIface
	return [][]string{
		{"mangle", "PREROUTING", "-i", name, "-m", "conntrack", "--ctstate", "NEW", "-j", "CONNMARK", "--set-mark", mark},
		{"mangle", "PREROUTING", "-i", lan, "-m", "connmark", "--mark", mark, "-j", "MARK", "--set-mark", mark},
		{"mangle", "OUTPUT", "-m", "connmark", "--mark", mark, "-j", "MARK", "--set-mark", mark},
		{"nat", "POSTROUTING", "-o", lan, "-m", "connmark", "--mark", mark, "-j", "MASQUERADE"},
	}
}

// openInbound прокладывает путь ответам на соединения из туннеля. Роутер не знает дороги к адресам
// VPN, поэтому к домашним устройствам соединение уходит с адреса контейнера; ответ возвращается в
// тот туннель, откуда соединение пришло, даже если основной сейчас другой.
func (m *Manager) openInbound(ctx context.Context, name string, table int) error {
	if table == 0 || !m.gateway() {
		return nil
	}
	m.closeInbound(ctx, name, table)
	var first error
	keep := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	for _, tool := range m.filterTools() {
		for _, r := range m.inboundRules(name, table) {
			_, err := m.r.Run(ctx, tool, append([]string{"-w", "-t", r[0], "-A"}, r[1:]...)...)
			keep(err)
		}
	}
	prio := strconv.Itoa(table)
	for _, fam := range m.families() {
		_, err := m.r.Run(ctx, "ip", fam, "rule", "add", "priority", prio, "fwmark", inboundMark(table), "lookup", prio)
		keep(err)
	}
	return first
}

func (m *Manager) closeInbound(ctx context.Context, name string, table int) {
	if table == 0 || !m.gateway() {
		return
	}
	for _, tool := range m.filterTools() {
		for _, r := range m.inboundRules(name, table) {
			_, _ = m.r.Run(ctx, tool, append([]string{"-w", "-t", r[0], "-D"}, r[1:]...)...)
		}
	}
	for _, fam := range m.families() {
		_, _ = m.r.Run(ctx, "ip", fam, "rule", "del", "priority", strconv.Itoa(table))
	}
}

func (m *Manager) families() []string {
	if m.opts.IPv6 {
		return []string{"-4", "-6"}
	}
	return []string{"-4"}
}

// openInboundNoted — openInbound с записью результата в журнал и для интерфейса.
func (m *Manager) openInboundNoted(ctx context.Context, name string, table int) error {
	err := m.openInbound(ctx, name, table)
	m.noteInbound(err, "WARNING: tunnel %s: access to the LAN through the tunnel may not work: %s", name)
	return err
}

func (m *Manager) noteInbound(err error, format, name string) {
	msg := ""
	if err != nil {
		msg = Redact(err.Error())
		m.logf(format, name, msg)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if msg == "" {
		delete(m.inboundErrs, name)
	} else {
		m.inboundErrs[name] = msg
	}
}

// blockInboundNoted — blockInbound с записью результата в журнал и для интерфейса.
func (m *Manager) blockInboundNoted(ctx context.Context, name string) error {
	err := m.blockInbound(ctx, name)
	m.noteInbound(err, "WARNING: tunnel %s: incoming connections from the tunnel are not blocked: %s", name)
	return err
}

// InboundAllowed — из туннеля name разрешены новые соединения. Переменная окружения решает за все
// туннели сразу, иначе настройка у каждого своя.
func (m *Manager) InboundAllowed(name string) bool {
	if m.opts.InboundLocked || m.opts.Inbound == nil {
		return m.opts.AllowInbound
	}
	return m.opts.Inbound(name)
}

// ApplyInbound приводит правила поднятого туннеля name к его настройке, не перезапуская туннель.
// Остановленный туннель получит их при подъёме. Ошибка — правила поставить не удалось.
func (m *Manager) ApplyInbound(ctx context.Context, name string) error {
	m.opMu.Lock() // туннели в это время не поднимаются и не опускаются
	defer m.opMu.Unlock()
	m.mu.Lock()
	client, table := m.clients[name], m.tables[name]
	m.mu.Unlock()
	if !client || !m.opts.AutoRoute {
		return nil
	}
	if m.InboundAllowed(name) {
		err := m.openInboundNoted(ctx, name, table)
		m.unblockInbound(ctx, name)
		return err
	}
	err := m.blockInboundNoted(ctx, name)
	m.closeInbound(ctx, name, table)
	return err
}
