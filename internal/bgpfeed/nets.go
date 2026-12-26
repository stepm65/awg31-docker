package bgpfeed

import (
	"net/netip"
	"sort"
)

// foreign — сети, которых не бывает в списках сайтов: служебные и частные. Их сервер прислать не может.
var foreign = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("224.0.0.0/3"),
}

// acceptable — сеть можно принять: не маршрут по умолчанию, не огромный кусок интернета, не частная.
func acceptable(p netip.Prefix) bool {
	if !p.IsValid() || !p.Addr().Is4() || p.Bits() < 7 {
		return false
	}
	for _, f := range foreign {
		if f.Overlaps(p) {
			return false
		}
	}
	return true
}

// Aggregate убирает вложенные сети и склеивает соседние половины: набор адресов тот же, записей меньше.
func Aggregate(in []netip.Prefix) []netip.Prefix {
	list := append([]netip.Prefix(nil), in...)
	sort.Slice(list, func(i, j int) bool {
		if c := list[i].Addr().Compare(list[j].Addr()); c != 0 {
			return c < 0
		}
		return list[i].Bits() < list[j].Bits()
	})
	var out []netip.Prefix
	for _, p := range list {
		if n := len(out); n > 0 && out[n-1].Bits() <= p.Bits() && out[n-1].Contains(p.Addr()) {
			continue
		}
		out = append(out, p)
		for len(out) > 1 {
			a, b := out[len(out)-2], out[len(out)-1]
			if a.Bits() != b.Bits() || a.Bits() == 0 {
				break
			}
			up := netip.PrefixFrom(a.Addr(), a.Bits()-1).Masked()
			if up.Addr() != a.Addr() || !up.Contains(b.Addr()) {
				break
			}
			out = append(out[:len(out)-2], up)
		}
	}
	return out
}

// exclude вырезает из сетей отдельные адреса (серверы VPN): остаток сети сохраняется.
func exclude(in []netip.Prefix, addrs []netip.Addr) []netip.Prefix {
	if len(addrs) == 0 {
		return in
	}
	var out []netip.Prefix
	var cut func(p netip.Prefix)
	cut = func(p netip.Prefix) {
		hit := false
		for _, a := range addrs {
			hit = hit || p.Contains(a)
		}
		if !hit {
			out = append(out, p)
			return
		}
		if p.Bits() >= 32 {
			return
		}
		lo := netip.PrefixFrom(p.Addr(), p.Bits()+1)
		b := p.Addr().As4()
		b[p.Bits()/8] |= 0x80 >> (p.Bits() % 8)
		cut(lo)
		cut(netip.PrefixFrom(netip.AddrFrom4(b), p.Bits()+1))
	}
	for _, p := range in {
		cut(p)
	}
	return out
}
