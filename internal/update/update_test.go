package update

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"awg31/internal/store"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		l, c string
		want bool
	}{
		{"0.9.12", "0.9.11", true}, {"0.10.0", "0.9.99", true}, {"1.0.0", "0.9.12", true},
		{"0.9.11", "0.9.11", false}, {"0.9.10", "0.9.11", false}, {"0.9.9", "0.9.11", false},
		{"0.9.12", "0.9.12-dev", true}, {"0.9.11", "0.9.12-dev", false},
		{"0.9.13-rc1", "0.9.11", false}, {"0.9.12", "dev", false}, {"x", "0.9.11", false},
	} {
		if got := Newer(c.l, c.c); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.l, c.c, got)
		}
	}
}

func TestCheck(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reply, code, hits := `{"tag_name":"v0.9.12","html_url":"https://evil.example/","assets":[{"name":"SHA256SUMS","state":"uploaded"}]}`, 200, 0
	var hdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		hdr = r.Header.Clone()
		w.WriteHeader(code)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	var seen []string
	c := &Checker{Store: st, Current: "0.9.11", URL: srv.URL, OnNew: func(v string) { seen = append(seen, v) }, Now: func() time.Time { return now }}
	if !c.due() || c.View().Available || !c.View().Enabled {
		t.Fatalf("до проверки: %+v", c.View())
	}
	ctx := context.Background()
	for range 2 { // вторая проверка о той же версии не сообщает
		if err := c.Check(ctx); err != nil {
			t.Fatal(err)
		}
	}
	v := c.View()
	if len(seen) != 1 || seen[0] != "0.9.12" || !v.Available || v.URL != releasePage+"0.9.12" || !v.CheckedAt.Equal(now) {
		t.Fatalf("%v %+v", seen, v)
	}
	if ua := hdr.Get("User-Agent"); strings.Contains(ua, "0.9.11") || ua == "" {
		t.Fatalf("User-Agent: %q", ua)
	}
	if c.due() {
		t.Fatal("чаще раза в сутки не проверяем")
	}
	now = now.Add(25 * time.Hour)
	if !c.due() {
		t.Fatal("через сутки пора")
	}
	// обновились: уведомления больше нет
	if v := (&Checker{Store: st, Current: "0.9.12"}).View(); v.Available {
		t.Fatalf("%+v", v)
	}
	for _, soon := range []string{`{"tag_name":"v0.9.13"}`, `{"tag_name":"v0.9.13","assets":[{"name":"a.tar","state":"uploaded"},{"name":"SHA256SUMS","state":"starter"}]}`} {
		reply = soon
		if err := c.Check(ctx); err == nil || !strings.Contains(err.Error(), "0.9.13 ещё собирается") || c.View().Latest != "0.9.12" || !c.due() {
			t.Fatalf("выпуск без SHA256SUMS принят: %v %+v", err, c.View())
		}
	}
	for _, bad := range []string{`{"tag_name":"latest"}`, `{"tag_name":"v0.9.13-rc1"}`, `{"tag_name":"v9.9.9","prerelease":true}`, `{"tag_name":"v1.0.0\"><script>"}`, `not json`} {
		reply = bad
		if c.Check(ctx) == nil {
			t.Errorf("принят ответ %s", bad)
		}
	}
	reply, code = `{}`, 403
	if err := c.Check(ctx); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("%v", err)
	}
	if c.View().Latest != "0.9.12" {
		t.Fatal("сбой не должен стирать прежний результат")
	}
	n := hits
	if err := c.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if c.Check(ctx) == nil || c.due() || hits != n || c.View().Available || c.View().Enabled {
		t.Fatal("выключенная проверка не ходит в сеть")
	}
	c.Off = true
	if c.SetEnabled(true) == nil || !c.View().Locked {
		t.Fatal("UPDATE_CHECK=off сильнее интерфейса")
	}
}
