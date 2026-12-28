package web

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"awg31/internal/store"
)

func strs(v any) []string {
	out := []string{}
	for _, x := range v.([]any) {
		if m, ok := x.(map[string]any); ok {
			x = m["name"]
		}
		out = append(out, x.(string))
	}
	return out
}

func wantList(t *testing.T, what string, got any, want ...string) {
	t.Helper()
	if g := strs(got); !slices.Equal(g, want) && len(g)+len(want) > 0 {
		t.Fatalf("%s: %v вместо %v", what, g, want)
	}
}

func TestRestorePlan(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	for _, n := range []string{"keep", "swap", "back"} {
		if err := e.st.WriteProfile(n, goodConf()); err != nil {
			t.Fatal(err)
		}
	}
	_ = e.st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "pc", Name: "PC", Addr: "10.0.0.2", Kind: "pc"}}
		p := store.DefaultPolicy()
		p.Rules = "#@ One\nDIRECT one.example\n\n#@ Two\nDIRECT two.example\n"
		s.Policy = &p
		return nil
	})
	resp, err := e.backup("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	ask := func(pw string) (int, map[string]any, string) {
		return e.do("POST", "/api/backup/plan", map[string]any{"backup_password": pw, "backup": json.RawMessage(raw)}, nil)
	}

	// ничего не менялось: разницы нет ни в одном разделе
	code, p, body := ask(copyPassword)
	if code != 200 || p["version"] == "" || p["rules_was"] != p["rules_now"] {
		t.Fatalf("%d %s", code, body)
	}
	wantList(t, "без изменений", p["changed"])
	wantList(t, "туннели на месте", p["tunnels"].(map[string]any)["same"], "back", "keep", "swap")

	_ = e.st.DeleteProfile("back")
	_ = e.st.WriteProfile("extra", goodConf())
	_ = e.st.WriteProfile("swap", strings.Replace(goodConf(), "Endpoint = ", "Endpoint = 198.51.100.77:51820\n#", 1))
	_ = e.st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "pc", Name: "PC", Addr: "10.0.0.3", Kind: "pc"}, {ID: "tv", Name: "TV", Addr: "10.0.0.4"}}
		q := *s.Policy
		q.Rules, q.DirectDNS = "#@ One\nDIRECT one.example\n", "9.9.9.9"
		s.Policy = &q
		s.Schedule = []store.Slot{{Days: "all", From: "01:00", To: "02:00", What: "pause"}}
		s.Inbound = map[string]bool{"keep": true}
		return nil
	})
	before, _ := json.Marshal(e.st.Snapshot())
	code, p, body = ask(copyPassword)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	tun := p["tunnels"].(map[string]any)
	wantList(t, "удалятся", tun["gone"], "extra")
	wantList(t, "заменятся", tun["changed"], "swap")
	wantList(t, "добавятся", tun["added"], "back")
	wantList(t, "останутся", tun["same"], "keep")
	if x := tun["changed"].([]any)[0].(map[string]any); x["was"] != "198.51.100.77:51820" || x["now"] == "" || x["now"] == x["was"] {
		t.Fatalf("адреса серверов: %v", x)
	}
	if p["count_was"] != 1.0 || p["count_now"] != 2.0 {
		t.Fatalf("правил: %v -> %v", p["count_was"], p["count_now"])
	}
	dev := p["devices"].(map[string]any)
	wantList(t, "устройства исчезнут", dev["gone"], "TV")
	wantList(t, "устройства изменятся", dev["changed"], "PC")
	wantList(t, "разделы", p["changed"], "lists", "schedule", "inbound")
	if strings.Contains(body, secretKey) || strings.Contains(body, "PrivateKey") {
		t.Fatalf("в плане ключи: %s", body)
	}
	after, _ := json.Marshal(e.st.Snapshot())
	if names, _ := e.st.ListProfiles(); string(before) != string(after) || len(names) != 3 {
		t.Fatal("просмотр изменил настройки")
	}
	if code, _, _ := ask("wrong password!!"); code != http.StatusBadRequest {
		t.Fatalf("неверный пароль копии: %d", code)
	}
}

func TestCopyPlan(t *testing.T) {
	e := newEnv(t)
	e.setup()
	_ = e.st.WriteProfile("sub", goodConf())
	_ = e.st.Update(func(s *store.State) error {
		s.Subs = map[string]store.Sub{"sub": {URL: "https://panel.example/s/1", IntervalMin: 60}}
		return nil
	})
	rulesPut(e, "DIRECT one.example\n")
	rulesPut(e, "DIRECT two.example\n")
	// подписка прислала новый конфиг: копия его не откатит, и план об этом знает
	_ = e.st.WriteProfile("sub", strings.Replace(goodConf(), "Endpoint = ", "Endpoint = 198.51.100.77:51820\n#", 1))
	_, m, _ := e.do("GET", "/api/copies", nil, nil)
	id := num(m["copies"].([]any)[0].(map[string]any)["id"])
	code, p, body := e.do("GET", "/api/copies/"+id+"/plan", nil, nil)
	if code != 200 || p["rules_now"] != "DIRECT one.example\n" || p["rules_was"] != "DIRECT two.example\n" {
		t.Fatalf("%d %s", code, body)
	}
	wantList(t, "подписка", p["tunnels"].(map[string]any)["same"], "sub")
	wantList(t, "разделы", p["changed"])
	if code, _, _ := e.do("GET", "/api/copies/999/plan", nil, nil); code != http.StatusNotFound {
		t.Fatalf("нет копии: %d", code)
	}
}
