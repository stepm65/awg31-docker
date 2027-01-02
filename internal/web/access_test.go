package web

import (
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"awg31/internal/store"
)

func TestAccessList(t *testing.T) {
	open := false
	e := newEnv(t, func(c *Config) {
		c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
		c.OpenAccess = open
	})
	e.setup()
	from := func(ip, path string) (int, string) {
		t.Helper()
		r, _ := http.NewRequest("GET", e.ts.URL+path, nil)
		r.Header.Set("X-Forwarded-For", ip)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if c, _ := from("10.9.9.9", "/"); c != 200 {
		t.Fatalf("по умолчанию открыто всем: %d", c)
	}
	// свой адрес добавляется сам, повторы и длина /32 убираются
	code, v, raw := e.do("PUT", "/api/access", map[string]any{"on": true, "addrs": []string{"192.168.88.0/24", " 192.168.88.7/24 ", "10.1.1.1/32"}}, nil)
	if code != 200 || !slices.Equal(strs(v["addrs"]), []string{"127.0.0.1", "192.168.88.0/24", "10.1.1.1"}) {
		t.Fatalf("%d %s", code, raw)
	}
	for ip, want := range map[string]int{"192.168.88.20": 200, "10.1.1.1": 200, "10.1.1.2": 403, "fd00::1": 403} {
		for _, p := range []string{"/", "/api/auth/status", "/app.js"} {
			if c, b := from(ip, p); c != want || (want == 403 && strings.Contains(b, "<")) {
				t.Errorf("%s %s: %d вместо %d, %q", ip, p, c, want, b)
			}
		}
		if c, _ := from(ip, "/healthz"); c != 200 {
			t.Errorf("проба здоровья с %s: %d", ip, c)
		}
	}
	// скрипт и ответ об автоотмене роутеру нужны всегда: у них своя проверка
	if c, _ := from("192.168.253.1", "/router-undo"); c != 200 {
		t.Fatalf("роутер не узнал об автоотмене: %d", c)
	}
	for _, bad := range []string{"0.0.0.0/0", "::/0", "site.com", "192.168.1"} {
		if c, _, _ := e.do("PUT", "/api/access", map[string]any{"on": true, "addrs": []string{bad}}, nil); c != 400 {
			t.Errorf("%s: %d", bad, c)
		}
	}
	// копия с другого роутера список адресов не приносит
	if st := e.st.Snapshot(); st.Access == nil || !st.Access.On {
		t.Fatal("не сохранилось")
	}
	e.srv.cfg.OpenAccess = true
	if c, _ := from("10.1.1.2", "/"); c != 200 {
		t.Fatalf("AWG_UI_ALLOW=any: %d", c)
	}
	e.srv.cfg.OpenAccess = false
	if c, _, _ := e.do("PUT", "/api/access", map[string]any{"on": false, "addrs": []string{"192.168.88.0/24"}}, nil); c != 200 {
		t.Fatal(c)
	}
	if c, _ := from("10.1.1.2", "/"); c != 200 {
		t.Fatalf("выключено: %d", c)
	}
}

func TestAccessSurvivesRestore(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	set := func(a *store.Access, d *store.VPNDown) {
		_ = e.st.Update(func(s *store.State) error { s.Access, s.VPNDown = a, d; return nil })
	}
	set(&store.Access{On: true, Addrs: []string{"10.0.0.0/8", "127.0.0.1"}}, &store.VPNDown{Direct: true})
	e.st.Remember("rules", "", 0)
	set(&store.Access{On: true, Addrs: []string{"127.0.0.1"}}, nil)
	id := e.st.Copies()[0].ID
	if _, p, raw := e.do("GET", "/api/copies/"+strconv.Itoa(id)+"/plan", nil, nil); !slices.Contains(strs(p["changed"]), "router") {
		t.Fatalf("поведение без VPN — часть раздела RouterOS: %s", raw)
	}
	if c, _, raw := e.do("POST", "/api/copies/"+strconv.Itoa(id)+"/restore", nil, nil); c != 200 {
		t.Fatal(raw)
	}
	s := e.st.Snapshot()
	if len(s.Access.Addrs) != 1 || s.VPNDown == nil || !s.VPNDown.Direct {
		t.Fatalf("%+v %+v", s.Access, s.VPNDown)
	}
}

func TestPutDown(t *testing.T) {
	e := routerEnv(t, true)
	e.setup()
	_ = e.st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "tv", Name: "TV", Addr: "10.0.0.5"}}
		return nil
	})
	code, v, raw := e.do("PUT", "/api/router/down", map[string]any{"direct": false, "except": []string{"tv"}}, nil)
	if code != 200 || strs(v["down"].(map[string]any)["except"])[0] != "tv" {
		t.Fatalf("%d %s", code, raw)
	}
	if code, _, _ = e.do("PUT", "/api/router/down", map[string]any{"direct": true, "except": []string{"nope"}}, nil); code != 400 {
		t.Fatalf("неизвестное устройство: %d", code)
	}
	if code, v, _ = e.do("POST", "/api/router/check", nil, nil); code != 502 || v["error"] == "" {
		t.Fatalf("роутер не подключён: %d %v", code, v)
	}
}

func TestDeletedDeviceTakesItsExceptionAway(t *testing.T) {
	e := routerEnv(t, true)
	e.setup()
	dev := func(id, n, a string) map[string]any {
		return map[string]any{"id": id, "name": n, "addr": a, "kind": "tv"}
	}
	put := func(d ...any) map[string]any {
		t.Helper()
		if d == nil {
			d = []any{}
		}
		c, v, raw := e.do("PUT", "/api/devices", map[string]any{"devices": d}, nil)
		if c != 200 {
			t.Fatal(raw)
		}
		return v
	}
	put(dev("", "TV", "10.0.0.5"))
	for _, direct := range []bool{false, true} {
		id := e.st.Snapshot().Devices[0].ID
		if c, _, raw := e.do("PUT", "/api/router/down", map[string]any{"direct": direct, "except": []string{id}}, nil); c != 200 {
			t.Fatal(raw)
		}
		if _, v, _ := e.do("GET", "/api/devices", nil, nil); strs(v["down_except"])[0] != id {
			t.Fatalf("о потере исключения не предупредить: %v", v)
		}
		put()
		put(dev("", "PC", "10.0.0.9"))
		s := e.st.Snapshot()
		if s.Devices[0].ID == id || len(s.VPNDown.Except) != 0 || s.VPNDown.Direct != direct {
			t.Fatalf("новое устройство получило чужое исключение: %+v %+v", s.Devices, s.VPNDown)
		}
	}
}

func TestDeviceFate(t *testing.T) {
	e := routerEnv(t, true)
	if code, _, _ := e.do("GET", "/api/devices/tv/fate", nil, nil); code != 401 {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	_ = e.st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "tv", Name: "TV", Addr: "10.0.0.5"}, {ID: "pc", Name: "PC", Addr: "10.0.0.6", Mode: "vpn@lv"}}
		return nil
	})
	if code, _, _ := e.do("GET", "/api/devices/nope/fate", nil, nil); code != 404 {
		t.Fatalf("неизвестное устройство: %d", code)
	}
	code, v, raw := e.do("GET", "/api/devices/pc/fate", nil, nil)
	if code != 200 || v["now"] != "vpn" || v["tunnel"] != "lv" || v["whole"] != true || v["router"].(map[string]any)["state"] != "off" {
		t.Fatalf("%d %s", code, raw)
	}
	_ = e.st.Update(func(s *store.State) error { s.Pause = &store.Pause{}; return nil })
	if _, v, _ = e.do("GET", "/api/devices/pc/fate", nil, nil); v["now"] != "pause" {
		t.Fatalf("пауза: %v", v)
	}
}

func TestIdleAndConfigCheck(t *testing.T) {
	e := routerEnv(t, true)
	for _, p := range [][2]string{{"PUT", "/api/sessions/idle"}, {"POST", "/api/config/check"}} {
		if code, _, _ := e.do(p[0], p[1], map[string]any{}, nil); code != 401 {
			t.Fatalf("%s без входа: %d", p[1], code)
		}
	}
	e.setup()
	if code, _, _ := e.do("PUT", "/api/sessions/idle", map[string]any{"min": 7}, nil); code != 400 {
		t.Fatalf("7 минут: %d", code)
	}
	if _, v, _ := e.do("GET", "/api/status", nil, nil); v["idle"] != nil {
		t.Fatal("по умолчанию предела нет")
	}
	if code, v, raw := e.do("PUT", "/api/sessions/idle", map[string]any{"min": 15}, nil); code != 200 || v["idle"] != 15.0 || e.st.Snapshot().IdleMin != 15 {
		t.Fatalf("%d %s", code, raw)
	}
	code, v, raw := e.do("POST", "/api/config/check", map[string]any{"content": "[Interface]\nPostUp = id\n"}, nil)
	if code != 400 || v["error"] == nil {
		t.Fatalf("негодный конфиг: %d %s", code, raw)
	}
	if names, _ := e.st.ListProfiles(); len(names) != 0 {
		t.Fatalf("сохранилось: %v", names)
	}
}
