package monitor

import (
	"fmt"
	"net/netip"
	"testing"

	"awg31/internal/policy"
	"awg31/internal/store"
	"awg31/internal/tunnel"
	"awg31/internal/usage"
)

type polTun struct{}

func (polTun) Table(string) int        { return 0 }
func (polTun) Options() tunnel.Options { return tunnel.Options{} }

func TestRuleBytes(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	_ = st.Update(func(s *store.State) error {
		p := store.DefaultPolicy()
		p.Enabled, p.DefaultAction = true, "direct"
		p.Rules = "#@ Site\nPROXY 1.1.1.0/24\n\nDIRECT 2.2.2.0/24\n\nDROP 3.3.3.0/24\n"
		s.Policy = &p
		s.Devices = []store.Device{{ID: "tv", Name: "TV", Addr: "192.168.1.5"}, {ID: "net", Name: "Net", Addr: "192.168.1.0/24"}}
		return nil
	})
	pol := &policy.Engine{Store: st, Tunnels: polTun{}}
	_ = pol.Reload()
	m := &Monitor{Store: st, Policy: pol}
	fl := func(src, dst string, port uint16, n uint64) Flow {
		return Flow{Proto: "tcp", Src: netip.MustParseAddr(src), Dst: netip.MustParseAddr(dst), Sport: 1000, Dport: port, Bytes: n}
	}
	own := map[netip.Addr]bool{netip.MustParseAddr("192.168.253.2"): true}
	step := func(want string, flows ...Flow) {
		t.Helper()
		list, keys, ok := m.ruleBytes(flows, own)
		if got := fmt.Sprint(list); !ok || got != want || len(keys) != 3 {
			t.Fatalf("%s вместо %s, правила %q", got, want, keys)
		}
	}
	step("[]", fl("192.168.1.5", "1.1.1.1", 443, 5000)) // было до нас
	step("[{Site 192.168.1.5/32 300}]", fl("192.168.1.5", "1.1.1.1", 443, 5300), fl("192.168.1.5", "9.9.9.9", 443, 70))
	step("[{Site  40} {Site 192.168.1.0/24 20} {cidr:2.2.2.0/24 192.168.1.5/32 7}]", fl("192.168.1.5", "1.1.1.1", 443, 5300), fl("192.168.1.9", "1.1.1.1", 443, 20),
		fl("10.0.0.1", "1.1.1.2", 443, 40), fl("192.168.1.5", "2.2.2.2", 80, 7), fl("192.168.1.5", "3.3.3.3", 80, 60), fl("192.168.253.2", "1.1.1.1", 443, 90))
	// тот же порт занят новым соединением: счётчик начался заново
	step("[{Site 192.168.1.5/32 10}]", fl("192.168.1.5", "1.1.1.1", 443, 10))
	// правило убрали из группы: соединение определяется заново
	_ = st.Update(func(s *store.State) error {
		p := s.PolicySettings()
		p.Rules = "#@ New\nPROXY 1.1.1.1\n\nDIRECT 2.2.2.0/24\n\nDROP 3.3.3.0/24\n"
		s.Policy = &p
		return nil
	})
	_ = pol.Reload()
	step("[{New 192.168.1.5/32 5}]", fl("192.168.1.5", "1.1.1.1", 443, 15))
}

func TestRuleKeys(t *testing.T) {
	keys, of := usage.RuleKeys("#@ A | icon\nPROXY a.com\nPROXY b.com\n\nDIRECT c.com\nDIRECT d.com\n#~PROXY off.com\nPROXY geosite:x\n\n#@ A\nDIRECT e.com\n")
	if fmt.Sprint(keys) != "[A domain:c.com geosite:x]" && fmt.Sprint(keys) != "[A domain:c.com domain:d.com geosite:x]" {
		t.Fatalf("%q", keys)
	}
	if of[2] != 1 || of[3] != 1 || of[11] != 1 || of[5] != 2 {
		t.Fatalf("%v", of)
	}
}
