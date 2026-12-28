package tunnel

import (
	"context"
	"errors"
	"fmt"
	"strconv"
)

// Клиентский туннель нужен для исходящего трафика. Без фильтра другая сторона (сервер VPN или
// другие его клиенты) могла бы сама открыть соединение к веб-консоли и DNS контейнера, а через
// пересылку — и к устройствам домашней сети. Поэтому из туннеля принимаются только ответы на
// соединения, начатые отсюда. Тем, кто ходит в домашнюю сеть через VPN, это выключает
// переключатель на странице туннеля или AWG_TUNNEL_INBOUND=allow. Серверный профиль (к нему подключаются клиенты) не ограничивается.
const inboundChain = "AWG31IN"

// Открытый доступ — это доступ к дому, а не выход в интернет через домашний адрес: пересылка из
// туннеля пропускает только частные сети. Интернет через дом открывают отдельно: переключатель на
// странице туннеля или AWG_TUNNEL_INBOUND=all.
const inboundLANChain = "AWG31LAN"

var homeNets = map[string][]string{
	"iptables":  {"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
	"ip6tables": {"fc00::/7"},
}

var (
	errPartialInbound = errors.New("в ядре нет модуля conntrack, закрыт только TCP")
	errOpenInbound    = errors.New("фильтр входящих соединений не применился")
)

func (m *Manager) filterTools() []string {
	if m.opts.IPv6 {
		return []string{"iptables", "ip6tables"}
	}
	return []string{"iptables"}
}

// blockInbound закрывает входящие соединения из туннеля name. Вызывается до awg-quick up: правило по
// имени интерфейса действует с первого пакета. Если правила не встали совсем, ошибка — errOpenInbound, и
// туннель не поднимается. В ядре без conntrack закрывается только TCP: это видно в журнале и в консоли.
func (m *Manager) blockInbound(ctx context.Context, name string, chains ...string) error {
	var first error
	for _, tool := range m.filterTools() {
		err := m.blockInboundWith(ctx, tool, name, chains)
		if err != nil && !errors.Is(err, errPartialInbound) {
			err = fmt.Errorf("%w: %w", errOpenInbound, err)
		}
		if err != nil && (first == nil || errors.Is(err, errOpenInbound)) {
			first = err // второй протокол закрывается в любом случае
		}
	}
	return first
}

func (m *Manager) blockInboundWith(ctx context.Context, tool, name string, chains []string) error {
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
			for _, chain := range chains {
				if run("-C", chain, "-i", name, "-j", inboundChain) != nil {
					if err := run("-I", chain, "1", "-i", name, "-j", inboundChain); err != nil {
						return err
					}
				}
			}
			return fmt.Errorf("%s: %w", tool, errPartialInbound)
		}
		if err := run("-A", inboundChain, "-j", "DROP"); err != nil {
			return err
		}
	}
	for _, chain := range chains {
		if run("-C", chain, "-i", name, "-j", inboundChain) == nil {
			continue
		}
		if err := run("-I", chain, "1", "-i", name, "-j", inboundChain); err != nil {
			return err
		}
	}
	return nil
}

// limitInbound пропускает пересылку из туннеля name только в домашние сети. ok=false — ограничить не
// удалось, и открывать доступ нельзя; err при ok=true — ограничение неполное (в ядре нет conntrack).
func (m *Manager) limitInbound(ctx context.Context, name string) (ok bool, err error) {
	if m.InboundInternet(name) || !m.gateway() {
		m.unlimitInbound(ctx, name)
		return true, nil
	}
	for _, tool := range m.filterTools() {
		run := func(args ...string) error {
			_, err := m.r.Run(ctx, tool, append([]string{"-w"}, args...)...)
			return err
		}
		if run("-C", inboundLANChain, "-j", "DROP") != nil {
			_ = run("-N", inboundLANChain)
			if e := run("-F", inboundLANChain); e != nil {
				return false, e
			}
			last := []string{"-A", inboundLANChain, "-j", "DROP"}
			if run("-A", inboundLANChain, "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-j", "RETURN") != nil {
				// ответы на свои соединения не отличить от новых: закрываем только новые соединения TCP
				last = []string{"-A", inboundLANChain, "-p", "tcp", "--syn", "-j", "DROP"}
				err = fmt.Errorf("%s: в ядре нет модуля conntrack, выход в интернет через дом закрыт только для TCP", tool)
			}
			for _, n := range homeNets[tool] {
				if e := run("-A", inboundLANChain, "-d", n, "-j", "RETURN"); e != nil {
					return false, e
				}
			}
			if e := run(last...); e != nil {
				return false, e
			}
		}
		if run("-C", "FORWARD", "-i", name, "-j", inboundLANChain) != nil {
			if e := run("-I", "FORWARD", "1", "-i", name, "-j", inboundLANChain); e != nil {
				return false, e
			}
		}
	}
	return true, err
}

func (m *Manager) unlimitInbound(ctx context.Context, name string) {
	for _, tool := range m.filterTools() {
		for i := 0; i < 4; i++ {
			if _, err := m.r.Run(ctx, tool, "-w", "-D", "FORWARD", "-i", name, "-j", inboundLANChain); err != nil {
				break
			}
		}
	}
}

// unblockInbound убирает правила туннеля name (после awg-quick down).
func (m *Manager) unblockInbound(ctx context.Context, name string, chains ...string) {
	for _, tool := range m.filterTools() {
		for _, chain := range chains {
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

// applyInbound приводит правила туннеля name к настройке. INPUT — консоль и DNS контейнера, FORWARD —
// домашняя сеть. Лишнее закрывается раньше, чем открывается разрешённое. Результат — в журнал и для
// интерфейса.
func (m *Manager) applyInbound(ctx context.Context, name string, table int) error {
	home, console := m.InboundAllowed(name), m.InboundConsole(name)
	var first error
	keep := func(err error) {
		if err != nil && (first == nil || errors.Is(err, errOpenInbound)) {
			first = err
		}
	}
	if !console {
		keep(m.blockInbound(ctx, name, "INPUT"))
	}
	if home { // без ограничения домашними сетями доступ не открывается
		ok, err := m.limitInbound(ctx, name)
		keep(err)
		home = ok
	}
	if !home {
		keep(m.blockInbound(ctx, name, "FORWARD"))
		m.unlimitInbound(ctx, name)
	}
	if home || console {
		keep(m.openInbound(ctx, name, table))
	} else {
		m.closeInbound(ctx, name, table)
	}
	if console {
		m.unblockInbound(ctx, name, "INPUT")
	}
	if home {
		m.unblockInbound(ctx, name, "FORWARD")
	}
	m.noteInbound(first, "WARNING: tunnel %s: access from the tunnel is not as configured: %s", name)
	return first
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

// InboundAllowed — из туннеля name открыта домашняя сеть. Переменная окружения решает за все
// туннели сразу, иначе настройка у каждого своя.
func (m *Manager) InboundAllowed(name string) bool {
	if m.opts.InboundLocked || m.opts.Inbound == nil {
		return m.opts.AllowInbound
	}
	return m.opts.Inbound(name)
}

// InboundConsole — из туннеля name открыты консоль и DNS контейнера.
func (m *Manager) InboundConsole(name string) bool {
	if m.opts.InboundLocked || m.opts.InboundCon == nil {
		return m.InboundAllowed(name)
	}
	return m.opts.InboundCon(name)
}

// InboundInternet — из открытого туннеля name разрешён и выход в интернет через дом.
func (m *Manager) InboundInternet(name string) bool {
	if m.opts.InboundLocked || m.opts.InboundNet == nil {
		return m.opts.InboundAll
	}
	return m.opts.InboundNet(name)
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
	return m.applyInbound(ctx, name, table)
}
