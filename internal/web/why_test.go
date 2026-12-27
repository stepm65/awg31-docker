package web

import (
	"net/netip"
	"testing"
	"time"

	"awg31/internal/policy"
	"awg31/internal/store"
)

func whyChecks(m map[string]any) map[string]string {
	out := map[string]string{}
	for _, c := range m["checks"].([]any) {
		c := c.(map[string]any)
		out[c["id"].(string)] = c["state"].(string) + " " + c["key"].(string)
	}
	return out
}

// Разбор пути называет место обрыва.
func TestWhyNamesTheBreak(t *testing.T) {
	e := policyEnv(t, true)
	if code, _, _ := e.do("POST", "/api/policy/why", map[string]any{"query": "203.0.113.5"}, nil); code != 401 {
		t.Fatalf("без входа: %d", code)
	}
	e.setup()
	p := store.DefaultPolicy()
	p.Enabled, p.DefaultAction = true, "direct"
	p.Rules = "PROXY 203.0.113.0/24\nDROP 198.51.100.0/24\nPROXY youtube.com\n"
	if code, _, raw := e.do("PUT", "/api/policy", p, nil); code != 200 {
		t.Fatal(raw)
	}
	ask := func(q string, port int) map[string]string {
		t.Helper()
		code, m, raw := e.do("POST", "/api/policy/why", map[string]any{"query": q, "port": port, "proto": "tcp"}, nil)
		if code != 200 {
			t.Fatalf("%s: %d %s", q, code, raw)
		}
		return whyChecks(m)
	}
	// туннеля нет: kill switch не выпускает, до сайта дело не доходит
	c := ask("203.0.113.5", 443)
	if c["rule"] != "ok ruleProxy" || c["tunnel"][:3] != "bad" || c["site"] != "" {
		t.Errorf("VPN без туннеля: %v", c)
	}
	if c = ask("198.51.100.1", 443); c["rule"] != "bad ruleDrop" || c["tunnel"] != "" || c["site"] != "" {
		t.Errorf("заблокировано: %v", c)
	}
	// loopback не проверяется: иначе через разбор можно было бы опрашивать сам контейнер
	if c = ask("127.0.0.1", 1); c["rule"] != "ok ruleDirect" || c["site"] != "bad siteFail" {
		t.Errorf("loopback: %v", c)
	}
	if code, _, _ := e.do("POST", "/api/policy/why", map[string]any{"query": ""}, nil); code != 400 {
		t.Errorf("пустой запрос: %d", code)
	}
}

// Имя под правилом, а адрес контейнеру неизвестен: ядро пропустит его мимо VPN.
func TestWhyRuleNeedsKnownAddress(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	p := store.DefaultPolicy()
	p.Enabled, p.DefaultAction, p.Rules = true, "direct", "PROXY youtube.com\n"
	if code, _, raw := e.do("PUT", "/api/policy", p, nil); code != 200 {
		t.Fatal(raw)
	}
	addr := []netip.Addr{netip.MustParseAddr("203.0.113.80")}
	run := func() (got string) {
		rep := whyReply{testReply: e.srv.explain(testQuery{"www.youtube.com", netip.Addr{}, "tcp", 443})}
		e.srv.whyRule(rep, addr, func(_, state, key string, _ map[string]any) { got = state + " " + key })
		return got
	}
	if got := run(); got != "bad ruleNoIP" {
		t.Errorf("адрес неизвестен: %s", got)
	}
	e.srv.cfg.Policy.Learn(policy.Proxy, "", "domain:youtube.com", addr, time.Hour)
	if got := run(); got != "ok ruleProxy" {
		t.Errorf("адрес известен: %s", got)
	}
}
