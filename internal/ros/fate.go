package ros

import (
	"context"
	"net/netip"
	"slices"
	"time"

	"awg31/internal/store"
)

// Fate — что роутер сделает с трафиком устройства, пока VPN не работает.
type Fate struct {
	State  string    `json:"state"`  // ok | wait (на роутере ещё прежнее) | rule (нет правил) | err | off (консоль не подключена) | v6
	Direct bool      `json:"direct"` // как будет по настройкам консоли
	Except bool      `json:"except"` // для устройства задано исключение
	Listed string    `json:"listed,omitempty"`
	Leak   bool      `json:"leak,omitempty"` // режим BGP без правила bgp_stop: сайты из правил пойдут напрямую
	Error  string    `json:"error_text,omitempty"`
	At     time.Time `json:"at"`
}

// Fate сверяет настройку для адреса со списками и правилами на самом роутере. Ничего не меняет.
func (m *Manager) Fate(ctx context.Context, p netip.Prefix) Fate {
	m.init()
	st := m.Store.Snapshot()
	r, a := st.RouterSettings(), p.Masked().Addr()
	f := Fate{At: time.Now()}
	if d := st.VPNDown; d != nil {
		for _, x := range st.Devices {
			if q, ok := x.Prefix(); ok && q.Contains(a) && slices.Contains(d.Except, x.ID) {
				f.Except = true
			}
		}
		f.Direct = d.Direct != f.Except
	}
	bgp := r.Mode == store.RouterBGP
	switch {
	case !a.Is4():
		f.State, f.Direct = "v6", false
		return f
	case r.Mode == store.RouterOff || r.Pass == "":
		f.State, f.Direct, f.Leak = "off", false, bgp
		return f
	}
	fail := func(err error) Fate {
		f.State, f.Error = "err", err.Error()
		return f
	}
	c, err := m.NewClient(connOf(r))
	if err != nil {
		return fail(err)
	}
	marks, err := readMarks(ctx, c, r.AddressList, bgp)
	if err != nil {
		return fail(err)
	}
	f.Leak = bgp && !marks.Stop
	if !marks.Down || f.Leak {
		f.State = "rule"
		return f
	}
	in := map[string]bool{}
	for _, s := range []string{holdSuffix, directSuffix} {
		rows, err := c.Print(ctx, ListPath(false), map[string]string{"list": r.AddressList + s}, "address", "disabled")
		if err != nil {
			return fail(err)
		}
		for _, row := range rows {
			if q, ok := parseAddr(row["address"]); ok && on(row) && q.Contains(a) {
				in[s] = true
			}
		}
	}
	now := in[directSuffix] && !in[holdSuffix] // hold стоит выше
	switch {
	case in[holdSuffix]:
		f.Listed = r.AddressList + holdSuffix
	case now:
		f.Listed = r.AddressList + directSuffix
	}
	if f.State = "ok"; now != f.Direct {
		f.State = "wait"
	}
	return f
}
