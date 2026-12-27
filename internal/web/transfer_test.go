package web

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"awg31/internal/store"
)

const testPassword = "correct horse battery"

func num(v any) string { return fmt.Sprintf("%d", int(v.(float64))) }

func mustPrefixes(s string) []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix(s)} }

func TestTransferToAnotherRouter(t *testing.T) {
	a, b := newEnv(t), newEnv(t)
	a.setup()
	b.setup()
	_ = a.st.WriteProfile("LV", goodConf())
	_ = b.st.WriteProfile("DE", goodConf())
	if err := a.st.Update(func(s *store.State) error {
		p := s.PolicySettings()
		p.DefaultAction, p.DirectDNS = "direct", "9.9.9.9"
		p.GeoExtra = []store.GeoExtra{{Tag: "mine", URL: "https://lists.example/geosite.dat", Kind: "geosite"}}
		p.Rules = "#@ YouTube | youtube\nPROXY@LV geosite:iplist:youtube\n#~ PROXY@LV old.example # LV\n\n#@ TV\nPROXY tv.example src=@d1\n\n#@ Both\nDIRECT both.example src=@d1,@d2 port=443\n\nDIRECT geosite:mine:x\nPROXY@LV,comma.example\n"
		s.Policy = &p
		s.Devices = []store.Device{{ID: "d1", Name: "Телевизор", Addr: "192.168.88.10", Kind: "tv", Mode: "vpn@LV"}, {ID: "d2", Name: "Ноутбук", Addr: "192.168.88.11", Kind: "laptop"}}
		s.Router = &store.Router{Pass: "router-secret"}
		s.BGPFeeds = []store.BGPFeed{{ID: "own", Name: "Own", Addr: "198.51.100.1", RemoteAS: 65000, LocalAS: 65001, Via: "vpn", Limit: 100, Pass: "bgp-secret", RouterID: "10.1.2.3"}}
		s.Subs["LV"] = store.Sub{URL: "https://vpn.example/sub/awg0/sub-secret", Token: "tok-secret"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_ = b.st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "d1", Name: "Принтер", Addr: "10.0.0.5", Kind: "printer"}, {ID: "d2", Name: "ноутбук", Addr: "10.0.0.6", Kind: "laptop"}}
		return nil
	})
	export := func(rules, lists, devices bool) json.RawMessage {
		code, _, raw := a.do("POST", "/api/transfer/export", map[string]bool{"rules": rules, "lists": lists, "devices": devices}, nil)
		if code != 200 {
			t.Fatalf("файл: %d %s", code, raw)
		}
		for _, bad := range []string{"secret", secretKey, "PrivateKey", "vpn.example", "10.1.2.3", "pass_hash"} {
			if strings.Contains(raw, bad) {
				t.Fatalf("в файле есть %q: %s", bad, raw)
			}
		}
		return json.RawMessage(raw)
	}
	if code, _, _ := a.do("POST", "/api/transfer/export", map[string]bool{}, nil); code != 400 {
		t.Fatalf("пустой перенос: %d", code)
	}
	file := export(true, true, false)
	if strings.Contains(string(file), "192.168.88.10") {
		t.Fatal("адреса устройств попали в файл без спроса")
	}

	before := b.st.Snapshot().PolicySettings()
	code, m, raw := b.do("POST", "/api/transfer/check", map[string]any{"file": file}, nil)
	if code != 200 {
		t.Fatalf("проверка: %d %s", code, raw)
	}
	tun, dev := m["tunnels"].([]any), m["missing_devices"].([]any)
	if len(tun) != 1 || tun[0].(map[string]any)["id"] != "LV" || tun[0].(map[string]any)["rules"] != 2.0 {
		t.Fatalf("туннели: %v", tun)
	}
	// d1 здесь — принтер: телевизор нельзя принять за него; ноутбук найден по имени
	if len(dev) != 1 || dev[0].(map[string]any)["name"] != "Телевизор" || dev[0].(map[string]any)["rules"] != 2.0 {
		t.Fatalf("устройства: %v", dev)
	}
	if r := m["rules"].(map[string]any); r["new"] != 5.0 || r["now"] != 0.0 {
		t.Fatalf("правил: %v", r)
	}
	if l := m["lists"].(map[string]any); fmt.Sprint(l["need_password"]) != "[Own]" || len(m["missing_sources"].([]any)) != 0 {
		t.Fatalf("списки: %v", m)
	}
	if b.st.Snapshot().PolicySettings().Rules != before.Rules {
		t.Fatal("проверка изменила настройки")
	}

	if code, _, _ := b.do("POST", "/api/transfer/apply", map[string]any{"file": file, "tunnels": map[string]string{"LV": "NL"}}, nil); code != 400 {
		t.Fatalf("туннель, которого нет: %d", code)
	}
	if code, _, raw := b.do("POST", "/api/transfer/apply", map[string]any{"file": file, "tunnels": map[string]string{"LV": "DE"}}, nil); code != 200 {
		t.Fatalf("применить: %d %s", code, raw)
	}
	st := b.st.Snapshot()
	want := "#@ YouTube | youtube\nPROXY@DE geosite:iplist:youtube\n#~ PROXY@DE old.example # LV\n\n#@ TV\n#~ PROXY tv.example src=@unknown-d1\n\n#@ Both\nDIRECT both.example src=@d2 port=443\n\nDIRECT geosite:mine:x\nPROXY@DE,comma.example\n"
	if p := st.PolicySettings(); p.Rules != want || p.DefaultAction != "direct" || p.DirectDNS != "9.9.9.9" || len(p.GeoExtra) != 1 {
		t.Fatalf("после переноса:\n%s\n%+v", p.Rules, p)
	}
	if len(st.BGPFeeds) != 1 || st.BGPFeeds[0].RouterID == "" || st.BGPFeeds[0].RouterID == "10.1.2.3" || len(st.Devices) != 2 {
		t.Fatalf("BGP и устройства: %+v %+v", st.BGPFeeds, st.Devices)
	}
	if c := b.st.Copies(); len(c) == 0 || c[0].Kind != "import" {
		t.Fatalf("перед переносом нет копии: %v", c)
	}

	// вместе со справочником: телевизор получает свободный номер, правило идёт за ним
	code, m, raw = b.do("POST", "/api/transfer/apply", map[string]any{"file": export(true, false, true), "tunnels": map[string]string{"LV": "DE"}}, nil)
	if code != 200 || len(m["missing_devices"].([]any)) != 0 {
		t.Fatalf("со справочником: %d %s", code, raw)
	}
	st = b.st.Snapshot()
	if d, _ := st.DeviceByID("d3"); len(st.Devices) != 3 || d.Name != "Телевизор" || d.Mode != "vpn@DE" || !strings.Contains(st.PolicySettings().Rules, "PROXY tv.example src=@d3") || !strings.Contains(st.PolicySettings().Rules, "src=@d3,@d2 port=443") {
		t.Fatalf("%+v\n%s", st.Devices, st.PolicySettings().Rules)
	}
	if d, _ := st.DeviceByID("d1"); d.Name != "Принтер" {
		t.Fatalf("здешнее устройство пропало: %+v", d)
	}
	_, _, _ = b.do("POST", "/api/transfer/apply", map[string]any{"file": export(true, false, true)}, nil)
	st = b.st.Snapshot()
	if d, _ := st.DeviceByID("d3"); d.Mode != "vpn" || !strings.Contains(st.PolicySettings().Rules, "PROXY geosite:iplist:youtube") {
		t.Fatalf("без сопоставления — просто через VPN: %s", st.PolicySettings().Rules)
	}
	if code, m, _ := b.do("POST", "/api/transfer/check", map[string]any{"file": map[string]any{"format": "awg31-backup"}}, nil); code != 400 {
		t.Fatalf("чужой файл: %d %v", code, m)
	}
}

func TestTransferWarnsAboutMissingSources(t *testing.T) {
	e := newEnv(t)
	e.setup()
	_, m, raw := e.do("POST", "/api/transfer/check", map[string]any{"file": map[string]any{"format": "awg31-settings", "rules": map[string]any{"default_action": "direct",
		"text": "PROXY geosite:mine:x\nPROXY geoip:bgp:own:all\nPROXY geoip:iplist:youtube\nPROXY geosite:google\n"}}}, nil)
	if l, ok := m["missing_sources"].([]any); !ok || len(l) != 2 || l[0].(map[string]any)["id"] != "bgp:own" || l[1].(map[string]any)["id"] != "mine" {
		t.Fatalf("источники: %s", raw)
	}
}
