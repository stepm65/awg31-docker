package ros

import (
	"context"
	"net/netip"
)

// Listed читает address-list роутера и считает, сколько адресов из addrs в него входят. Смотрятся все
// записи списка, и чужие тоже: роутеру всё равно, кто их внёс.
func (m *Manager) Listed(ctx context.Context, addrs []netip.Addr) (in int, err error) {
	m.init()
	r := m.Store.Snapshot().RouterSettings()
	c, err := m.NewClient(connOf(r))
	if err != nil {
		return 0, err
	}
	found := map[netip.Addr]bool{}
	for _, v6 := range []bool{false, true} {
		var want []netip.Addr
		for _, a := range addrs {
			if a = a.Unmap(); a.Is6() == v6 {
				want = append(want, a)
			}
		}
		if len(want) == 0 {
			continue
		}
		rows, err := c.Print(ctx, ListPath(v6), map[string]string{"list": r.AddressList}, "address", "disabled")
		if err != nil {
			return 0, err
		}
		for _, row := range rows {
			p, ok := parseAddr(row["address"])
			if !ok || row["disabled"] == "true" {
				continue
			}
			for _, a := range want {
				if p.Contains(a) {
					found[a] = true
				}
			}
		}
	}
	return len(found), nil
}
