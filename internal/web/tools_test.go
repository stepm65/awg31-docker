package web

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"awg31/internal/store"
)

func TestBackupRestoreRoundTrip(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	if err := e.st.WriteProfile("main", goodConf()); err != nil {
		t.Fatal(err)
	}
	_ = e.st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "pc", Name: "PC", Addr: "10.0.0.2", Kind: "pc"}}
		p := store.DefaultPolicy()
		p.Rules = "DIRECT example.com src=@pc\n"
		s.Policy = &p
		return nil
	})
	resp, err := e.client.Get(e.ts.URL + "/api/backup")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Disposition"), "awg31-backup-") || strings.Contains(string(raw), "pass_hash") {
		t.Fatalf("%d %s\n%s", resp.StatusCode, resp.Header.Get("Content-Disposition"), raw)
	}
	// всё поменялось после копии
	_ = e.st.DeleteProfile("main")
	_ = e.st.WriteProfile("other", goodConf())
	_ = e.st.Update(func(s *store.State) error { s.Devices = nil; s.Policy = nil; return nil })

	var backup json.RawMessage = raw
	if code, _, _ := e.do("POST", "/api/backup/restore", map[string]any{"password": "wrong password!!", "backup": backup}, nil); code != http.StatusForbidden {
		t.Fatalf("без пароля: %d", code)
	}
	if code, _, raw := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup": json.RawMessage(`{"format":"x"}`)}, nil); code != http.StatusBadRequest {
		t.Fatalf("не копия: %d %s", code, raw)
	}
	code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup": backup}, nil)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	names, _ := e.st.ListProfiles()
	snap := e.st.Snapshot()
	if strings.Join(names, ",") != "main" || len(snap.Devices) != 1 || !strings.Contains(snap.PolicySettings().Rules, "src=@pc") || !snap.Configured() {
		t.Fatalf("профили %v, состояние %+v", names, snap)
	}
	// вход администратора не сбит восстановлением
	if code, _, _ := e.do("GET", "/api/status", nil, nil); code != 200 {
		t.Fatalf("сессия: %d", code)
	}
	// экспорт правил
	resp, _ = e.client.Get(e.ts.URL + "/api/policy/export")
	txt, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(txt) != "DIRECT example.com src=@pc\n" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("%q", txt)
	}
}

func TestRouteTestWithDevice(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	_ = e.st.Update(func(s *store.State) error {
		s.Devices = []store.Device{{ID: "pc", Name: "PC", Addr: "10.0.0.2", Kind: "pc"}}
		p := store.DefaultPolicy()
		p.Enabled, p.DefaultAction = true, "proxy"
		p.Rules = "#@ Игры\nDIRECT example.com src=@pc port=443\n\n#@ Общее\nDROP example.com\n"
		s.Policy = &p
		return nil
	})
	_ = e.srv.cfg.Policy.Reload()
	_, m, _ := e.do("POST", "/api/policy/test", map[string]any{"query": "www.example.com", "src": "@pc", "port": 443}, nil)
	if m["action"] != "DIRECT" || m["rule"] != "Игры" {
		t.Fatalf("%v", m)
	}
	_, m, _ = e.do("POST", "/api/policy/test", map[string]any{"query": "www.example.com"}, nil)
	if m["action"] != "DROP" || m["rule"] != "Общее" {
		t.Fatalf("%v", m)
	}
	if code, _, _ := e.do("POST", "/api/policy/test", map[string]any{"query": "x.com", "src": "@nope"}, nil); code != http.StatusBadRequest {
		t.Fatalf("%d", code)
	}
}

// ID устройства привязывает ссылку подписки к этому контейнеру. В резервную копию
// он не входит (копию можно положить на другой роутер, и она не должна выдать его
// за прежний), а восстановление не меняет ID на месте.
func TestBackupDoesNotCarryDeviceID(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	id, err := e.st.DeviceID()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := e.client.Get(e.ts.URL + "/api/backup")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.Contains(string(raw), id) || strings.Contains(string(raw), "device") {
		t.Fatalf("в резервной копии не должно быть идентификатора устройства: %d %s", resp.StatusCode, raw)
	}
	code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup": json.RawMessage(raw)}, nil)
	if code != 200 {
		t.Fatalf("восстановление: %d %s", code, body)
	}
	if after, err := e.st.DeviceID(); err != nil || after != id {
		t.Fatalf("после восстановления ID изменился: %q -> %q (%v)", id, after, err)
	}
}

// Секреты на диске зашифрованы, ключ лежит отдельным файлом. Резервная копия
// переносима: в ней секреты открытые (как и закрытые ключи туннелей), ключа в ней нет,
// а после восстановления на диск они снова ложатся зашифрованными.
func TestBackupCarriesSecretsButNotTheirKey(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	if err := e.st.Update(func(s *store.State) error {
		r := store.DefaultRouter()
		r.Mode, r.Pass = store.RouterAddressList, "router-secret-pass"
		s.Router = &r
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(e.st.Dir(), "secret.key"))
	if err != nil {
		t.Fatalf("ключ секретов создан: %v", err)
	}
	resp, err := e.client.Get(e.ts.URL + "/api/backup")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(raw), "router-secret-pass") || strings.Contains(string(raw), "enc:v1:") || strings.Contains(string(raw), strings.TrimSpace(string(key))) {
		t.Fatalf("в копии секреты открытые и без ключа: %s", raw)
	}
	// на другом контейнере будет другой ключ: после восстановления секрет читается и лежит зашифрованным
	if err := os.Remove(filepath.Join(e.st.Dir(), "secret.key")); err != nil {
		t.Fatal(err)
	}
	code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup": json.RawMessage(raw)}, nil)
	if code != 200 {
		t.Fatalf("восстановление: %d %s", code, body)
	}
	if got := e.st.Snapshot().RouterSettings().Pass; got != "router-secret-pass" {
		t.Fatalf("после восстановления пароль: %q", got)
	}
	disk, _ := os.ReadFile(filepath.Join(e.st.Dir(), "state.json"))
	if strings.Contains(string(disk), "router-secret-pass") || !strings.Contains(string(disk), "enc:v1:") {
		t.Fatalf("на диске после восстановления секрет зашифрован: %s", disk)
	}
}
