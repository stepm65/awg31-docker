package tunnel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	tryPriv = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	tryPub  = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
)

// tryRunner запоминает временный конфиг и отвечает временем рукопожатия.
type tryRunner struct {
	hs    string
	conf  string
	calls []string
}

func (f *tryRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	line := filepath.Base(name) + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	switch {
	case strings.HasPrefix(line, "awg-quick up"):
		raw, _ := os.ReadFile(args[1])
		f.conf = string(raw)
	case strings.HasPrefix(line, "awg show interfaces"):
		return []byte("vpn " + TryIface + "\n"), nil
	case strings.HasPrefix(line, "awg show"):
		return []byte("P\tQ\t5\toff\nK\t(none)\t1.2.3.4:5\t0.0.0.0/0\t" + f.hs + "\t1\t2\t5\n"), nil
	}
	return nil, nil
}

func tryConf(endpoint, allowed string) string {
	return "[Interface]\nPrivateKey = " + tryPriv + "\nAddress = 10.8.0.5/24\nDNS = 1.1.1.1\nListenPort = 51820\n\n[Peer]\nPublicKey = " + tryPub + "\nAllowedIPs = " + allowed + "\nEndpoint = " + endpoint + "\nPersistentKeepalive = 25\n"
}

func TestTry(t *testing.T) {
	old := tryWait
	defer func() { tryWait = old }()
	tryWait = 300 * time.Millisecond
	f := &tryRunner{hs: "1700000000"}
	dir := t.TempDir()
	m := New(f, Options{RunDir: dir, AutoRoute: true, LanIface: "eth0", KillSwitch: true})
	changed := 0
	m.OnChange(func() { changed++ })
	used := false
	res, err := m.Try(context.Background(), tryConf("203.0.113.7:51820", "0.0.0.0/0"), func(ctx context.Context, r TryResult, _ DialFunc) {
		used = true
		if _, err := m.Try(ctx, tryConf("203.0.113.7:51820", "0.0.0.0/0"), nil); !errors.Is(err, ErrTryBusy) {
			t.Errorf("вторая проверка одновременно: %v", err)
		}
	})
	if err != nil || res.State != "ok" || !res.Routed || !used || res.Endpoint != "203.0.113.7:51820" {
		t.Fatalf("%+v %v", res, err)
	}
	for _, want := range []string{"Address = 10.8.0.5/32\n", "Table = 109\n", "PersistentKeepalive = 5\n"} {
		if !strings.Contains(f.conf, want) {
			t.Errorf("нет %q:\n%s", want, f.conf)
		}
	}
	for _, no := range []string{"DNS", "ListenPort", "MASQUERADE", "= 25", "lookup 103"} {
		if strings.Contains(f.conf, no) {
			t.Errorf("лишнее %q:\n%s", no, f.conf)
		}
	}
	all := strings.Join(f.calls, "\n")
	block, up := strings.Index(all, "-I FORWARD 1 -i "+TryIface), strings.Index(all, "awg-quick up")
	if _, err := os.Stat(filepath.Join(dir, TryIface+".conf")); err == nil || !strings.Contains(all, "awg-quick down") || up < 0 {
		t.Error("временный туннель не убран")
	}
	// в этой подделке правила «уже есть», поэтому вместо добавления видна проверка
	if c := strings.Index(all, "-C FORWARD -i "+TryIface); max(block, c) < 0 || max(block, c) > up {
		t.Error("входящие должны закрываться до подъёма")
	}
	if changed != 0 || m.Primary() != "" || m.Table(TryIface) != 0 {
		t.Error("проверку не должны заметить остальные")
	}
	if l, _ := m.Status(context.Background()); len(l) != 1 || l[0].Name != "vpn" {
		t.Errorf("в списке туннелей: %+v", l)
	}

	f.hs = "0"
	if res, err = m.Try(context.Background(), tryConf("203.0.113.7:51820", "10.8.0.0/24"), func(context.Context, TryResult, DialFunc) { t.Error("сервер молчит") }); err != nil || res.State != "silent" || res.Routed || res.Allowed != "10.8.0.0/24" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err = m.Try(context.Background(), strings.Replace(tryConf("x:1", "0.0.0.0/0"), "Endpoint = x:1\n", "", 1), nil); !errors.Is(err, errNoPeer) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.calls = nil
	if _, err = m.Try(ctx, tryConf("203.0.113.7:51820", "0.0.0.0/0"), nil); err == nil || !strings.Contains(strings.Join(f.calls, "\n"), "awg-quick down") {
		t.Fatalf("страницу закрыли: туннель всё равно нужно убрать (%v)", err)
	}
}

func TestSameKey(t *testing.T) {
	m := New(&tryRunner{}, Options{RunDir: t.TempDir(), AutoRoute: true, LanIface: "eth0"})
	c := tryConf("203.0.113.7:51820", "0.0.0.0/0")
	if n := m.SameKey(c); n != "" {
		t.Fatal(n)
	}
	if err := m.Up(context.Background(), "work", c); err != nil {
		t.Skip(err)
	}
	if n := m.SameKey(c); n != "work" {
		t.Fatalf("%q", n)
	}
	if n := m.SameKey(strings.Replace(c, tryPub, "AAAAA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=", 1)); n != "" {
		t.Fatalf("другой сервер: %q", n)
	}
}
