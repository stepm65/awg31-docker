package tunnel

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// kernelRunner — маленькая модель ядра: правила ip rule, blackhole и цепочка FORWARD. fail — подстроки
// команд, которые не выполняются; lose — команды, которые «выполняются», но ничего не меняют.
type kernelRunner struct {
	fail, lose []string
	state      map[string]bool
	log        []string
}

func (r *kernelRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	r.log = append(r.log, line)
	for _, f := range r.fail {
		if strings.Contains(line, f) {
			return nil, errors.New("exit status 2")
		}
	}
	for _, f := range r.lose {
		if strings.Contains(line, f) {
			return nil, nil
		}
	}
	if r.state == nil {
		r.state = map[string]bool{}
	}
	fam := args[0]
	switch {
	case strings.Contains(line, "rule add"):
		_, cond, _ := strings.Cut(line, "priority ")
		prio, rest, _ := strings.Cut(cond, " ")
		r.state[fam+" rule "+prio+":\t"+strings.ReplaceAll(rest, "fwmark", "from all fwmark")] = true
	case strings.Contains(line, "rule del priority"):
		prio := args[len(args)-1]
		for k := range r.state {
			if strings.HasPrefix(k, fam+" rule "+prio+":") {
				delete(r.state, k)
			}
		}
	case strings.Contains(line, "replace blackhole"):
		r.state[fam+" route blackhole default metric 254"] = true
	case strings.Contains(line, "-I FORWARD"), strings.Contains(line, "-D FORWARD"):
		r.state["guard "+name] = strings.Contains(line, "-I FORWARD")
	case strings.Contains(line, "rule show"), strings.Contains(line, "route show table 103"):
		var out []string
		for k := range r.state {
			if v, ok := strings.CutPrefix(k, fam+" "+args[1]+" "); ok {
				out = append(out, v)
			}
		}
		return []byte(strings.Join(out, "\n")), nil
	}
	return nil, nil
}

func ruleMgr(r *kernelRunner) *Manager {
	return New(r, Options{AutoRoute: true, LanIface: "eth0", KillSwitch: true, IPv6: true})
}

func TestKillSwitchFailuresAreVisibleAndClosed(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		fail    string
		v4, v6  bool // закрыта пересылка мимо VPN
		dnsOpen bool
	}{
		{"-4 rule add priority 300", true, false, false},
		{"-4 route replace blackhole", true, false, false},
		{"-6 rule add priority 300", false, true, false},
		{"-6 route replace blackhole", false, true, false},
		{"-4 rule add priority 1103", false, false, false},
		{"nothing", false, false, true},
	} {
		r := &kernelRunner{fail: []string{c.fail}}
		m := ruleMgr(r)
		err := m.EnsureRouting(ctx)
		if ok := c.fail == "nothing"; (err == nil) != ok || (m.RoutingError() == "") != ok || (m.KillSwitchState() == "on") != ok {
			t.Errorf("%s: %v, %q, %s", c.fail, err, m.RoutingError(), m.KillSwitchState())
		}
		if r.state["guard iptables"] != c.v4 || r.state["guard ip6tables"] != c.v6 || m.DNSViaVPN() != c.dnsOpen {
			t.Errorf("%s: защита %v, DNS %v", c.fail, r.state, m.DNSViaVPN())
		}
		// причина исчезла — всё возвращается само
		r.fail = nil
		if c.fail != "nothing" {
			if fixed, err := m.RepairRouting(ctx); !fixed || err != nil {
				t.Errorf("%s: починка: %v %v", c.fail, fixed, err)
			}
		}
		if m.KillSwitchState() != "on" || r.state["guard iptables"] || r.state["guard ip6tables"] || !m.DNSViaVPN() {
			t.Errorf("%s: после починки: %s %v", c.fail, m.KillSwitchState(), r.state)
		}
	}
}

func TestRepairRoutingRestoresLostRules(t *testing.T) {
	ctx := context.Background()
	r := &kernelRunner{}
	m := ruleMgr(r)
	if err := m.EnsureRouting(ctx); err != nil {
		t.Fatal(err)
	}
	n := len(r.log)
	if fixed, err := m.RepairRouting(ctx); fixed || err != nil || strings.Contains(strings.Join(r.log[n:], "\n"), " add ") {
		t.Fatalf("исправное не трогаем: %v %v %v", fixed, err, r.log[n:])
	}
	for _, lost := range []string{"-4 rule 300", "-6 rule 1103", "-4 route", "-4 rule 310"} {
		for k := range r.state {
			if strings.HasPrefix(k, lost) {
				delete(r.state, k)
			}
		}
		if fixed, err := m.RepairRouting(ctx); !fixed || err != nil || m.routingMissingLocked(ctx) != "" {
			t.Errorf("%s: %v %v %v", lost, fixed, err, r.state)
		}
	}
	// правило «ставится», но не появляется: пересылка закрыта, ошибка видна
	r.lose = []string{"-4 rule add priority 300"}
	if fixed, err := m.RepairRouting(ctx); fixed || err != nil {
		t.Fatalf("правило ещё на месте: %v %v", fixed, err)
	}
	for k := range r.state {
		if strings.HasPrefix(k, "-4 rule 300") {
			delete(r.state, k)
		}
	}
	if fixed, err := m.RepairRouting(ctx); fixed || err == nil || !r.state["guard iptables"] || m.KillSwitchState() != "partial" {
		t.Errorf("%v %v %v", fixed, err, r.state)
	}
}

func TestKillSwitchStateWithoutLAN(t *testing.T) {
	m := New(&kernelRunner{}, Options{AutoRoute: true, KillSwitch: true})
	if m.KillSwitchState() != "partial" || m.RoutingError() == "" {
		t.Error("без интерфейса LAN защиты нет, и это должно быть видно")
	}
	if New(&kernelRunner{}, Options{AutoRoute: true, LanIface: "eth0"}).KillSwitchState() != "off" {
		t.Error("выключенный kill switch — off")
	}
}

func TestKillSwitchUnknownWhenRulesCannotBeRead(t *testing.T) {
	ctx := context.Background()
	for _, what := range []string{"-4 rule show", "-6 route show table 103"} {
		r := &kernelRunner{}
		m := ruleMgr(r)
		_ = m.EnsureRouting(ctx)
		r.fail = []string{what}
		if fixed, err := m.RepairRouting(ctx); fixed || err != nil || m.KillSwitchState() != "unknown" {
			t.Errorf("%s: %v %v %s", what, fixed, err, m.KillSwitchState())
		}
		r.fail = nil
		if _, err := m.RepairRouting(ctx); err != nil || m.KillSwitchState() != "on" {
			t.Errorf("%s: правила снова читаются: %v %s", what, err, m.KillSwitchState())
		}
	}
	// ядро не знает запасного правила: основное работает, чинить каждые 10 секунд нечего
	r := &kernelRunner{fail: []string{"rule add priority 310"}}
	m := ruleMgr(r)
	_ = m.EnsureRouting(ctx)
	if fixed, err := m.RepairRouting(ctx); fixed || err != nil || m.KillSwitchState() != "on" {
		t.Errorf("без запасного правила: %v %v %s", fixed, err, m.KillSwitchState())
	}
}
