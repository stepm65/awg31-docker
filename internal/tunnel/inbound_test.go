package tunnel

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// filterRunner помнит правила iptables, как настоящая таблица.
type filterRunner struct {
	fakeRunner
	rules       map[string][]string // инструмент|цепочка -> правила
	noConntrack bool
	broken      bool
	order       []string
}

func (f *filterRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name != "iptables" && name != "ip6tables" {
		if strings.HasSuffix(name, "awg-quick") {
			f.order = append(f.order, args[0])
		}
		return f.fakeRunner.Run(ctx, name, args...)
	}
	if f.broken {
		return nil, errors.New("exit status 3")
	}
	if f.rules == nil {
		f.rules = map[string][]string{}
	}
	table := ""
	if args[1] == "-t" {
		table, args = args[2]+":", append([]string{"-w"}, args[3:]...)
	}
	op, chain, rest := args[1], table+args[2], args[3:]
	key := name + "|" + chain
	if op == "-I" {
		rest = rest[1:]
	}
	rule := strings.Join(rest, " ")
	if f.noConntrack && strings.Contains(rule, "conntrack") {
		return nil, errors.New("No chain/target/match by that name")
	}
	at := -1
	for i, r := range f.rules[key] {
		if r == rule {
			at = i
		}
	}
	switch op {
	case "-C":
		if at < 0 {
			return nil, errors.New("Bad rule")
		}
	case "-D":
		if at < 0 {
			return nil, errors.New("Bad rule")
		}
		f.rules[key] = append(f.rules[key][:at:at], f.rules[key][at+1:]...)
	case "-F":
		f.rules[key] = nil
	case "-A":
		f.rules[key] = append(f.rules[key], rule)
	case "-I":
		f.rules[key] = append([]string{rule}, f.rules[key]...)
		f.order = append(f.order, "filter")
	}
	return nil, nil
}

func inboundMgr(t *testing.T, f *filterRunner, o Options) *Manager {
	o.RunDir, o.AutoRoute = t.TempDir(), true
	return New(f, o)
}

// Сервер VPN не должен открывать соединения к консоли и домашней сети через клиентский туннель.
func TestInboundFromTunnelIsBlocked(t *testing.T) {
	f := &filterRunner{}
	m := inboundMgr(t, f, Options{IPv6: true})
	if err := m.Up(context.Background(), "wg0", goodConf); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"iptables", "ip6tables"} {
		for _, chain := range []string{"INPUT", "FORWARD"} {
			if got := strings.Join(f.rules[tool+"|"+chain], ";"); got != "-i wg0 -j AWG31IN" {
				t.Errorf("%s %s: %q", tool, chain, got)
			}
		}
		if got := strings.Join(f.rules[tool+"|AWG31IN"], ";"); got != "-m conntrack --ctstate ESTABLISHED,RELATED -j RETURN;-j DROP" {
			t.Errorf("%s: %q", tool, got)
		}
	}
	if len(f.order) == 0 || f.order[0] != "filter" || f.order[len(f.order)-1] != "up" {
		t.Errorf("фильтр ставится до подъёма туннеля: %v", f.order)
	}
	if e := m.InboundError("wg0"); e != "" {
		t.Errorf("ошибка: %s", e)
	}
	f.interfaces = "wg0"
	if err := m.Down(context.Background(), "wg0"); err != nil {
		t.Fatal(err)
	}
	if n := len(f.rules["iptables|INPUT"]) + len(f.rules["ip6tables|FORWARD"]); n != 0 {
		t.Errorf("после остановки осталось правил: %d", n)
	}
}

func TestInboundAllowedByOptionAndForServer(t *testing.T) {
	server := strings.Replace(goodConf, "[Interface]\n", "[Interface]\nListenPort = 51820\n", 1)
	var lines []string
	for _, l := range strings.Split(server, "\n") {
		if !strings.HasPrefix(l, "Endpoint") {
			lines = append(lines, l)
		}
	}
	for name, c := range map[string]struct {
		o    Options
		conf string
	}{"настройка allow": {Options{Inbound: func(string) bool { return true }}, goodConf}, "профиль-сервер": {Options{}, strings.Join(lines, "\n")}} {
		f := &filterRunner{}
		if err := inboundMgr(t, f, c.o).Up(context.Background(), "wg0", c.conf); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(f.rules) != 0 {
			t.Errorf("%s: фильтр не нужен: %v", name, f.rules)
		}
	}
}

// Нет модуля conntrack — закрывается хотя бы TCP, и об этом сказано.
func TestInboundWithoutConntrack(t *testing.T) {
	f := &filterRunner{noConntrack: true}
	m := inboundMgr(t, f, Options{})
	if err := m.Up(context.Background(), "wg0", goodConf); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.rules["iptables|AWG31IN"], ";"); got != "-p tcp --syn -j DROP" || len(f.rules["iptables|FORWARD"]) != 1 {
		t.Errorf("%v", f.rules)
	}
	if m.InboundError("wg0") == "" {
		t.Error("неполная защита должна быть видна")
	}
	f = &filterRunner{broken: true}
	m = inboundMgr(t, f, Options{})
	if err := m.Up(context.Background(), "wg0", goodConf); !errors.Is(err, errOpenInbound) || strings.Contains(strings.Join(f.order, " "), "up") {
		t.Errorf("без фильтра туннель не поднимается: %v, %v", err, f.order)
	}
}

// Переключатель действует на уже поднятый туннель без перезапуска и не трогает остальные.
func TestInboundSwitchIsPerTunnel(t *testing.T) {
	ctx, f := context.Background(), &filterRunner{}
	allowed := map[string]bool{}
	m := inboundMgr(t, f, Options{Inbound: func(n string) bool { return allowed[n] }})
	for _, n := range []string{"wg0", "wg1"} {
		if err := m.Up(ctx, n, goodConf); err != nil {
			t.Fatal(err)
		}
	}
	rules := func() string { return strings.Join(f.rules["iptables|FORWARD"], ";") }
	ups := len(f.order)
	allowed["wg1"] = true
	if err := m.ApplyInbound(ctx, "wg1"); err != nil || rules() != "-i wg0 -j AWG31IN" || !m.InboundAllowed("wg1") || m.InboundAllowed("wg0") {
		t.Fatalf("открыт только wg1: %v, %q", err, rules())
	}
	delete(allowed, "wg1")
	if err := m.ApplyInbound(ctx, "wg1"); err != nil || !strings.Contains(rules(), "-i wg0") || !strings.Contains(rules(), "-i wg1") {
		t.Fatalf("закрыты оба: %v, %q", err, rules())
	}
	for _, o := range f.order[ups:] {
		if o != "filter" {
			t.Errorf("туннель перезапущен: %v", f.order)
		}
	}
	f.broken = true
	if err := m.ApplyInbound(ctx, "wg1"); err == nil || m.InboundError("wg1") == "" || m.InboundError("wg0") != "" {
		t.Error("сбой виден у своего туннеля")
	}
	if err := m.ApplyInbound(ctx, "нет"); err != nil {
		t.Errorf("остановленный туннель: %v", err)
	}
	locked := New(&filterRunner{}, Options{InboundLocked: true, Inbound: func(string) bool { return true }})
	if locked.InboundAllowed("wg0") {
		t.Error("переменная окружения важнее настройки туннеля")
	}
}

// Разрешённое соединение должно ещё и получить ответ: домашние устройства видят адрес контейнера,
// ответ уходит в тот туннель, откуда соединение пришло.
func TestInboundOpenRoutesRepliesBack(t *testing.T) {
	ctx, f := context.Background(), &filterRunner{}
	allow := true
	m := inboundMgr(t, f, Options{LanIface: "eth0", Inbound: func(string) bool { return allow }})
	if err := m.Up(ctx, "wg0", goodConf); err != nil {
		t.Fatal(err)
	}
	f.interfaces = "wg0"
	want := map[string]string{
		"iptables|mangle:PREROUTING": "-i wg0 -m conntrack --ctstate NEW -j CONNMARK --set-mark 0x3200006e;-i eth0 -m connmark --mark 0x3200006e -j MARK --set-mark 0x3200006e",
		"iptables|mangle:OUTPUT":     "-m connmark --mark 0x3200006e -j MARK --set-mark 0x3200006e",
		"iptables|nat:POSTROUTING":   "-o eth0 -m connmark --mark 0x3200006e -j MASQUERADE",
	}
	check := func(on bool) {
		t.Helper()
		for k, v := range want {
			if !on {
				v = ""
			}
			if got := strings.Join(f.rules[k], ";"); got != v {
				t.Errorf("%s (включено %v): %q", k, on, got)
			}
		}
	}
	ipRule := func(op string) (n int) {
		for _, c := range f.calls {
			if c.name == "ip" && strings.HasPrefix(strings.Join(c.args, " "), "-4 rule "+op+" priority 110") {
				n++
			}
		}
		return n
	}
	check(true)
	if ipRule("add") != 1 {
		t.Errorf("правило маршрута: %v", f.calls)
	}
	allow = false
	if err := m.ApplyInbound(ctx, "wg0"); err != nil {
		t.Fatal(err)
	}
	check(false)
	allow = true
	if err := m.ApplyInbound(ctx, "wg0"); err != nil {
		t.Fatal(err)
	}
	check(true)
	dels := ipRule("del")
	if err := m.Down(ctx, "wg0"); err != nil {
		t.Fatal(err)
	}
	check(false)
	if ipRule("del") != dels+1 {
		t.Error("правило маршрута осталось после остановки")
	}
}

// Открытый доступ ведёт в домашние сети, но не в интернет через дом.
func TestInboundIsLimitedToHome(t *testing.T) {
	ctx := context.Background()
	up := func(o Options, f *filterRunner) *Manager {
		o.LanIface, o.IPv6, o.Inbound = "eth0", true, func(string) bool { return true }
		m := inboundMgr(t, f, o)
		if err := m.Up(ctx, "wg0", goodConf); err != nil {
			t.Fatal(err)
		}
		f.interfaces = "wg0"
		return m
	}
	f := &filterRunner{}
	m := up(Options{}, f)
	if got := strings.Join(f.rules["iptables|AWG31LAN"], ";"); got != "-m conntrack --ctstate ESTABLISHED,RELATED -j RETURN;-d 10.0.0.0/8 -j RETURN;-d 172.16.0.0/12 -j RETURN;-d 192.168.0.0/16 -j RETURN;-j DROP" {
		t.Errorf("цепочка: %s", got)
	}
	if got := strings.Join(f.rules["ip6tables|AWG31LAN"], ";"); !strings.Contains(got, "-d fc00::/7 -j RETURN;-j DROP") {
		t.Errorf("IPv6: %s", got)
	}
	if got := strings.Join(f.rules["iptables|FORWARD"], ";"); got != "-i wg0 -j AWG31LAN" || len(f.rules["iptables|INPUT"]) != 0 {
		t.Errorf("правила: %v", f.rules)
	}
	if err := m.Down(ctx, "wg0"); err != nil || len(f.rules["iptables|FORWARD"]) != 0 {
		t.Errorf("после остановки: %v %v", err, f.rules["iptables|FORWARD"])
	}
	f = &filterRunner{}
	up(Options{InboundAll: true}, f)
	if len(f.rules["iptables|FORWARD"]) != 0 {
		t.Errorf("all: ограничения быть не должно: %v", f.rules)
	}
	// переключатель у туннеля действует сразу, в обе стороны
	f, free := &filterRunner{}, false
	m = up(Options{InboundNet: func(string) bool { return free }}, f)
	for _, want := range []int{0, 1, 0} {
		free = want == 0
		if err := m.ApplyInbound(ctx, "wg0"); err != nil || len(f.rules["iptables|FORWARD"]) != want || len(f.rules["ip6tables|FORWARD"]) != want {
			t.Errorf("интернет=%v: %v %v", free, err, f.rules["iptables|FORWARD"])
		}
	}
	// ограничить нечем — доступ не открывается
	f = &filterRunner{broken: true}
	m = inboundMgr(t, f, Options{LanIface: "eth0", IPv6: true, Inbound: func(string) bool { return true }})
	if err := m.Up(ctx, "wg0", goodConf); !errors.Is(err, errOpenInbound) {
		t.Errorf("туннель не поднимается: %v", err)
	}
}

// Консоль контейнера (INPUT) и домашняя сеть (FORWARD) открываются порознь.
func TestInboundConsoleIsSeparate(t *testing.T) {
	ctx, f := context.Background(), &filterRunner{}
	home, console := true, false
	m := inboundMgr(t, f, Options{LanIface: "eth0", Inbound: func(string) bool { return home }, InboundCon: func(string) bool { return console }})
	if err := m.Up(ctx, "wg0", goodConf); err != nil {
		t.Fatal(err)
	}
	marked := func() bool { return len(f.rules["iptables|mangle:OUTPUT"]) > 0 }
	for _, c := range []struct {
		home, console bool
		in, fwd       string
	}{
		{true, false, "-i wg0 -j AWG31IN", "-i wg0 -j AWG31LAN"},
		{true, true, "", "-i wg0 -j AWG31LAN"},
		{false, true, "", "-i wg0 -j AWG31IN"},
		{false, false, "-i wg0 -j AWG31IN", "-i wg0 -j AWG31IN"},
	} {
		home, console = c.home, c.console
		if err := m.ApplyInbound(ctx, "wg0"); err != nil {
			t.Fatal(err)
		}
		in, fwd := strings.Join(f.rules["iptables|INPUT"], ";"), strings.Join(f.rules["iptables|FORWARD"], ";")
		if in != c.in || fwd != c.fwd || marked() != (c.home || c.console) {
			t.Errorf("дом=%v консоль=%v: INPUT %q FORWARD %q метка %v", c.home, c.console, in, fwd, marked())
		}
	}
}
