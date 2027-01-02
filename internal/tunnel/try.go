package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"awg31/internal/conf"
)

// Проверка конфига до сохранения: временный туннель поднимается отдельно от рабочих. У него своя таблица и
// правило только для помеченных сокетов, NAT нет, входящие закрыты; ни Status, ни выбор основного туннеля,
// ни резервирование о нём не знают.
const (
	// TryIface — с точкой: у профиля такого имени быть не может.
	TryIface = "awg.check"
	tryTable = 109
)

var (
	// ErrTryBusy — одна проверка уже идёт.
	ErrTryBusy = errors.New("проверка конфига уже идёт")
	errNoPeer  = errors.New("в конфиге нет адреса сервера (Endpoint): проверять нечего")

	tryWait = 10 * time.Second // сколько ждать рукопожатия
	tryPoll = 200 * time.Millisecond
	tryDNS  = 6 * time.Second
)

// TryResult — что показала проверка. State: ok, silent (сервер не ответил), dns (имя не найдено).
type TryResult struct {
	State    string        `json:"state"`
	Endpoint string        `json:"endpoint"`
	Took     time.Duration `json:"-"`
	// Routed — через туннель идёт весь IPv4; иначе Allowed — что в нём разрешено.
	Routed  bool   `json:"routed"`
	Allowed string `json:"allowed,omitempty"`
}

// DialFunc — соединение через проверяемый туннель.
type DialFunc func(ctx context.Context, addr string, check func(addr string) error) (net.Conn, error)

// SameKey — имя поднятого туннеля с тем же ключом к тому же серверу ("" — нет). Сервер держит на ключ одно
// соединение, и второе с тем же ключом отбирает его у первого.
func (m *Manager) SameKey(content string) string {
	cfg, err := conf.Parse(content)
	if err != nil {
		return ""
	}
	key := cfg.Interface.First("PrivateKey")
	files, _ := filepath.Glob(filepath.Join(m.opts.RunDir, "*.conf"))
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".conf")
		raw, err := os.ReadFile(f)
		if name == TryIface || err != nil || !strings.Contains(string(raw), "PrivateKey = "+key+"\n") {
			continue
		}
		for _, p := range cfg.Peers {
			if strings.Contains(string(raw), "PublicKey = "+p.First("PublicKey")+"\n") {
				return name
			}
		}
	}
	return ""
}

// tryConfig — конфиг временного туннеля. Без DNS (он заменил бы DNS контейнера), ListenPort и FwMark
// (могут быть заняты рабочим туннелем); адреса — по одному, чтобы не задеть маршруты к сети туннеля.
func (m *Manager) tryConfig(cfg *conf.Config) (*conf.Config, error) {
	run, _ := m.prepare(cfg, 0)
	out := &conf.Config{Interface: conf.Section{Name: run.Interface.Name}}
	for _, p := range run.Interface.Pairs {
		switch p.Key {
		case "DNS", "ListenPort", "FwMark", "Table", "SaveConfig":
			continue
		case "Address":
			var l []string
			for _, x := range strings.Split(p.Value, ",") {
				a, _, _ := strings.Cut(strings.TrimSpace(x), "/")
				if ip, err := netip.ParseAddr(a); err == nil {
					l = append(l, netip.PrefixFrom(ip, ip.BitLen()).String())
				}
			}
			p.Value = strings.Join(l, ", ")
		}
		out.Interface.Pairs = append(out.Interface.Pairs, p)
	}
	if out.Interface.First("Address") == "" {
		return nil, fmt.Errorf("в профиле не осталось адресов: только IPv6, а IPv6 в контейнере выключен")
	}
	out.Interface.Pairs = append(out.Interface.Pairs, conf.Pair{Key: "Table", Value: fmt.Sprint(tryTable)})
	for _, peer := range run.Peers {
		np := conf.Section{Name: peer.Name}
		for _, p := range peer.Pairs {
			if p.Key != "PersistentKeepalive" {
				np.Pairs = append(np.Pairs, p)
			}
		}
		// с ним рукопожатие начинается сразу, не дожидаясь трафика
		np.Pairs = append(np.Pairs, conf.Pair{Key: "PersistentKeepalive", Value: "5"})
		out.Peers = append(out.Peers, np)
	}
	return out, nil
}

// Try поднимает конфиг на время проверки и ждёт ответа сервера; use вызывается, пока туннель поднят.
func (m *Manager) Try(ctx context.Context, content string, use func(ctx context.Context, res TryResult, dial DialFunc)) (TryResult, error) {
	cfg, err := conf.Parse(content)
	if err != nil {
		return TryResult{}, err
	}
	var res TryResult
	var allowed []string
	for _, p := range cfg.Peers {
		if e := p.First("Endpoint"); e != "" && res.Endpoint == "" {
			res.Endpoint = e
		}
		for _, v := range p.Values("AllowedIPs") {
			for _, x := range strings.Split(v, ",") {
				x = strings.TrimSpace(x)
				allowed = append(allowed, x)
				if pfx, err := netip.ParsePrefix(x); err == nil && pfx.Contains(netip.MustParseAddr("1.1.1.1")) {
					res.Routed = true
				}
			}
		}
	}
	if res.Endpoint == "" {
		return res, errNoPeer
	}
	if !res.Routed {
		res.Allowed = strings.Join(allowed[:min(len(allowed), 4)], ", ")
		if len(allowed) > 4 {
			res.Allowed += ", …"
		}
	}
	run, err := m.tryConfig(cfg)
	if err != nil {
		return res, err
	}
	if !m.tryMu.TryLock() {
		return res, ErrTryBusy
	}
	defer m.tryMu.Unlock()

	// awg сам повторял бы поиск имени очень долго
	if host, _, err := net.SplitHostPort(res.Endpoint); err == nil {
		if _, err := netip.ParseAddr(host); err != nil {
			dctx, cancel := context.WithTimeout(ctx, tryDNS)
			_, err := net.DefaultResolver.LookupNetIP(dctx, "ip", host)
			cancel()
			if err != nil {
				res.State = "dns"
				return res, ctx.Err()
			}
		}
	}
	path := m.runPath(TryIface)
	clean := context.WithoutCancel(ctx) // убрать за собой нужно и тогда, когда страницу закрыли
	down := func() {
		m.opMu.Lock()
		defer m.opMu.Unlock()
		if _, err := m.r.Run(clean, m.opts.AwgQuick, "down", path); err != nil {
			m.logf("config check: the temporary tunnel was not removed cleanly: %v", err)
		}
		_ = os.Remove(path)
		m.unblockInbound(clean, TryIface, "INPUT", "FORWARD")
	}
	if _, err := os.Stat(path); err == nil {
		down() // остался от проверки, которую оборвали вместе с awgd
	}
	if err := os.MkdirAll(m.opts.RunDir, 0o700); err != nil {
		return res, err
	}
	rule := fmt.Sprintf("ip -4 rule del priority %d 2>/dev/null || true", ProbeRulePriority(tryTable))
	hooks := conf.Hooks{PostUp: []string{fmt.Sprintf("%s; ip -4 rule add priority %d fwmark 0x%x lookup %d", rule, ProbeRulePriority(tryTable), ProbeMark(tryTable), tryTable)}, PostDown: []string{rule}}
	m.opMu.Lock()
	err = os.WriteFile(path, []byte(run.Render(hooks)), 0o600)
	if err == nil {
		if err = m.blockInbound(ctx, TryIface, "INPUT", "FORWARD"); !errors.Is(err, errOpenInbound) {
			_, err = m.r.Run(ctx, m.opts.AwgQuick, "up", path)
		}
	}
	m.opMu.Unlock()
	if err != nil {
		_ = os.Remove(path) // awg-quick при ошибке убирает интерфейс сам
		m.unblockInbound(clean, TryIface, "INPUT", "FORWARD")
		return res, err
	}
	defer down()

	start := time.Now()
	res.State = "silent"
	for res.State != "ok" && time.Since(start) < tryWait {
		if dump, err := m.r.Run(ctx, m.opts.Awg, "show", TryIface, "dump"); err == nil {
			if i, err := ParseDump(TryIface, string(dump)); err == nil {
				for _, p := range i.Peers {
					if p.LatestHandshake > 0 {
						res.State, res.Took = "ok", time.Since(start)
					}
				}
			}
		}
		if res.State == "ok" {
			break
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(tryPoll):
		}
	}
	if res.State == "ok" && use != nil {
		use(ctx, res, func(ctx context.Context, addr string, check func(string) error) (net.Conn, error) {
			return m.dialTable(ctx, TryIface, tryTable, addr, check, nil)
		})
	}
	return res, nil
}
