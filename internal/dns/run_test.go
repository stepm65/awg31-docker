package dns

import (
	"context"
	"net"
	"testing"
	"time"

	"awg31/internal/dnswire"
	"awg31/internal/tunnel"
)

// Порт занят — это видно; освободился — форвардер запускается сам.
func TestRunRetriesBusyPort(t *testing.T) {
	for _, network := range []string{"udp", "tcp"} {
		s, _, _ := setup(t, "")
		var busy interface{ Close() error }
		if network == "udp" {
			pc, err := net.ListenPacket("udp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			busy, s.Listen = pc, pc.LocalAddr().String()
		} else {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			busy, s.Listen = ln, ln.Addr().String()
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		up := make(chan struct{})
		go s.Run(ctx, 20*time.Millisecond, func() { close(up) })
		for range 100 {
			if s.BindError() != "" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if s.BindError() == "" {
			t.Fatalf("%s: занятый порт не виден", network)
		}
		_ = busy.Close()
		select {
		case <-up:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: форвардер не запустился после освобождения порта", network)
		}
		if s.BindError() != "" {
			t.Errorf("%s: ошибка осталась: %s", network, s.BindError())
		}
	}
}

type leakyTunnels struct {
	*fakeTunnels
	ok bool
}

func (l *leakyTunnels) DNSViaVPN() bool { return l.ok }

// Правило метки не встало — запрос «через VPN» не уходит мимо него.
func TestDecideRefusesWithoutMarkRule(t *testing.T) {
	s, _, ft := setup(t, "PROXY geosite:youtube\nPROXY@awg1 work.example\n")
	lt := &leakyTunnels{fakeTunnels: ft}
	s.Tunnels = lt
	if r := s.Decide("youtube.com"); r.Refuse != dnswire.RcodeServFail {
		t.Errorf("%+v", r)
	}
	if r := s.Decide("work.example"); r.Mark != tunnel.ProbeMark(111) || r.Refuse != 0 {
		t.Errorf("у туннеля своё правило: %+v", r)
	}
	if r := s.Decide("other.org"); r.Refuse != 0 {
		t.Errorf("прямые запросы работают: %+v", r)
	}
	lt.ok = true
	if r := s.Decide("youtube.com"); r.Mark != tunnel.PrimaryMark || r.Refuse != 0 {
		t.Errorf("%+v", r)
	}
}
