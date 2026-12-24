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
	op, chain, rest := args[1], args[2], args[3:]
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
	if e := m.InboundError(); e != "" {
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
	}{"настройка allow": {Options{AllowInbound: true}, goodConf}, "профиль-сервер": {Options{}, strings.Join(lines, "\n")}} {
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
	if m.InboundError() == "" {
		t.Error("неполная защита должна быть видна")
	}
	f = &filterRunner{broken: true}
	m = inboundMgr(t, f, Options{})
	if err := m.Up(context.Background(), "wg0", goodConf); err != nil || m.InboundError() == "" {
		t.Errorf("туннель поднимается, ошибка видна: %v, %q", err, m.InboundError())
	}
}
