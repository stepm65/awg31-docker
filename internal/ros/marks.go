package ros

import (
	"context"
	"net/netip"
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
// Контейнер меняет только эти списки, сами правила firewall он не трогает.
const (
	devSuffix = "-dev"
	allSuffix = "-all"
)

var everyone = []string{"0.0.0.0/1", "128.0.0.0/1"}

// Marks — что роутер умеет отдавать контейнеру.
type Marks struct {
	Dev   bool   `json:"dev"`             // есть правило для устройств
	All   bool   `json:"all"`             // есть правило для всей сети
	Whole bool   `json:"whole"`           // роутер и так отдаёт весь трафик (AWG31ALL)
	Empty string `json:"empty,omitempty"` // список интерфейсов правила для всей сети пуст: оно ничего не поймает
}

// readMarks смотрит правила mangle.
func readMarks(ctx context.Context, c *Client, list string) (*Marks, error) {
	rows, err := c.Print(ctx, "/ip/firewall/mangle", map[string]string{"action": "mark-connection"},
		"src-address-list", "dst-address-list", "disabled", "in-interface-list")
	if err != nil {
		return nil, err
	}
	m, iface := &Marks{}, ""
	for _, r := range rows {
		if r["disabled"] == "true" {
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
	if iface != "" && !strings.HasPrefix(iface, "!") && iface != "all" {
		if rows, err := c.Print(ctx, "/interface/list/member", map[string]string{"list": iface}, "interface"); err == nil && len(rows) == 0 {
			m.Empty = iface
		}
	}
	return m, nil
}

// syncSources приводит списки источников к настройкам: devs — устройства, whole — вся сеть.
func syncSources(ctx context.Context, c *Client, list string, devs []netip.Prefix, whole bool) error {
	dev, all := map[string]Entry{}, map[string]Entry{}
	for _, p := range devs {
		if p.Addr().Is4() { // правило на роутере есть только для IPv4
			dev[AddrKey(p)] = Entry{Comment: Marker + " device"}
		}
	}
	if whole {
		for _, a := range everyone {
			all[a] = Entry{Comment: Marker + " all"}
		}
	}
	if _, err := SyncAddressList(ctx, c, false, list+devSuffix, dev, Batch{}); err != nil {
		return err
	}
	_, err := SyncAddressList(ctx, c, false, list+allSuffix, all, Batch{})
	return err
}

func (m *Manager) sources(ctx context.Context, c *Client, r store.Router, st *Status) error {
	if err := syncSources(ctx, c, r.AddressList, m.Policy.DeviceAddrs(), m.Store.Snapshot().PolicyAt(time.Now()).WholeLAN()); err != nil {
		return err
	}
	marks, err := readMarks(ctx, c, r.AddressList)
	if err != nil {
		m.logf("RouterOS: firewall rules not read: %v", err) // списку адресов это не мешает
	}
	st.Marks = marks
	return nil
}
