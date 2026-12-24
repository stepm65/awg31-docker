package conf

import "testing"

// Зона IPv6 может содержать любые символы, а значения попадают в bash-скрипт awg-quick.
func TestIPv6ZonesAreRejected(t *testing.T) {
	const k = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	build := func(addr, dns, ep string) string {
		return "[Interface]\nPrivateKey = " + k + "\nAddress = " + addr + "\nDNS = " + dns + "\n[Peer]\nPublicKey = " + k + "\nAllowedIPs = 0.0.0.0/0\nEndpoint = " + ep + "\n"
	}
	if _, err := Parse(build("10.0.0.2/32, fd00::2/128", "1.1.1.1, fd00::1", "[2001:db8::1]:51820")); err != nil {
		t.Fatalf("обычный конфиг: %v", err)
	}
	for _, c := range []string{
		build("fe80::1%x 10.9.9.9/8", "1.1.1.1", "1.2.3.4:1"),
		build("fe80::1%/*", "1.1.1.1", "1.2.3.4:1"),
		build("10.0.0.2/32", "fe80::1%'$(id)'", "1.2.3.4:1"),
		build("10.0.0.2/32", "1.1.1.1", "[fe80::1%$(id)]:51820"),
	} {
		if _, err := Parse(c); err == nil {
			t.Errorf("принят конфиг:\n%s", c)
		}
	}
}
