package ros

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"awg31/internal/store"
)

// Кроме списка адресов назначения роутер помечает для контейнера трафик ещё по двум спискам
// источников (правила mark_dev и mark_all из router-setup.rsc):
//
//	<список>-dev  устройства, весь трафик которых идёт через контейнер
//	<список>-all  выбран сценарий «всё, кроме…»: здесь две половины IPv4, то есть вся домашняя сеть
//
// Ещё два списка говорят, что делать с этим трафиком, пока VPN не работает (правила hold и direct,
// второе включает Netwatch роутера):
//
//	<список>-direct  кого пускать напрямую
//	<список>-hold    кого всё равно блокировать
//
// Контейнер меняет только эти списки, сами правила firewall он не трогает.
const (
	devSuffix = "-dev"
	allSuffix = "-all"

	directSuffix = "-direct"
	holdSuffix   = "-hold"
)

var everyone = []string{"0.0.0.0/1", "128.0.0.0/1"}

// Marks — что роутер умеет отдавать контейнеру.
type Marks struct {
	Dev   bool   `json:"dev"`             // есть правило для устройств
	All   bool   `json:"all"`             // есть правило для всей сети
	Down  bool   `json:"down"`            // есть правила на случай, когда VPN не работает
	Whole bool   `json:"whole"`           // роутер и так отдаёт весь трафик (AWG31ALL)
	Empty string `json:"empty,omitempty"` // список интерфейсов правила для всей сети пуст: оно ничего не поймает
}

// readMarks смотрит правила mangle.
func readMarks(ctx context.Context, c *Client, list string) (*Marks, error) {
	rows, err := c.Print(ctx, "/ip/firewall/mangle", nil,
		"action", "src-address-list", "dst-address-list", "disabled", "in-interface-list")
	if err != nil {
		return nil, err
	}
	m, iface, hold, direct := &Marks{}, "", false, false
	for _, r := range rows {
		switch { // direct обычно выключено: его включает Netwatch
		case r["action"] == "accept" && r["src-address-list"] == list+directSuffix:
			direct = true
		case r["action"] == "mark-routing" && r["src-address-list"] == list+holdSuffix && r["disabled"] != "true":
			hold = true
		}
		if r["disabled"] == "true" || r["action"] != "mark-connection" {
			continue
		}
		switch src := r["src-address-list"]; {
		case src == list+devSuffix:
			m.Dev = true
		case src == list+allSuffix:
			m.All, iface = true, r["in-interface-list"]
		case src == "" && r["dst-address-list"] == "!awg31-local":
			m.Whole = true
		}
	}
	m.Down = hold && direct
	if iface != "" && !strings.HasPrefix(iface, "!") && iface != "all" {
		if rows, err := c.Print(ctx, "/interface/list/member", map[string]string{"list": iface}, "interface"); err == nil && len(rows) == 0 {
			m.Empty = iface
		}
	}
	return m, nil
}

// sources — кто должен быть в списках источников.
type sources struct {
	devs         []netip.Prefix // устройства, весь трафик которых идёт через контейнер
	whole        bool           // вся сеть
	direct, hold []netip.Prefix // пока VPN не работает: кого пускать напрямую и кого блокировать
	directAll    bool           // напрямую всех
}

// downSources — списки на время, пока VPN не работает: исключения ведут себя наоборот.
func downSources(st store.State, s *sources) {
	d := st.VPNDown
	if d == nil {
		return
	}
	var ex []netip.Prefix
	for _, x := range st.Devices {
		if p, ok := x.Prefix(); ok && slices.Contains(d.Except, x.ID) {
			ex = append(ex, p)
		}
	}
	if s.directAll = d.Direct; d.Direct {
		s.hold = ex
	} else {
		s.direct = ex
	}
}

// syncSources приводит списки источников к настройкам.
func syncSources(ctx context.Context, c *Client, list string, s sources) error {
	for _, x := range []struct {
		suffix, what string
		of           []netip.Prefix
		all          bool
	}{
		// сначала «блокировать»: пока его нет, список «напрямую» пустил бы и тех, кого нельзя
		{holdSuffix, " hold", s.hold, false}, {directSuffix, " direct", s.direct, s.directAll},
		{devSuffix, " device", s.devs, false}, {allSuffix, " all", nil, s.whole},
	} {
		want := map[string]Entry{}
		for _, p := range x.of {
			if p.Addr().Is4() { // правило на роутере есть только для IPv4
				want[AddrKey(p)] = Entry{Comment: Marker + x.what}
			}
		}
		if x.all {
			for _, a := range everyone {
				want[a] = Entry{Comment: Marker + x.what}
			}
		}
		if _, err := SyncAddressList(ctx, c, false, list+x.suffix, want, Batch{}); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) sources(ctx context.Context, c *Client, r store.Router, st *Status) error {
	snap := m.Store.Snapshot()
	s := sources{devs: m.Policy.DeviceAddrs(), whole: snap.PolicyAt(time.Now()).WholeLAN()}
	downSources(snap, &s)
	if err := syncSources(ctx, c, r.AddressList, s); err != nil {
		return err
	}
	marks, err := readMarks(ctx, c, r.AddressList)
	if err != nil {
		m.logf("RouterOS: firewall rules not read: %v", err) // списку адресов это не мешает
	}
	st.Marks = marks
	return nil
}
