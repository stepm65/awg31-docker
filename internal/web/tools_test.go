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
	resp, err := e.backup("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Disposition"), "awg31-backup-") || strings.Contains(string(openCopy(t, raw)), "pass_hash") {
		t.Fatalf("%d %s\n%s", resp.StatusCode, resp.Header.Get("Content-Disposition"), raw)
	}
	// всё поменялось после копии
	_ = e.st.DeleteProfile("main")
	_ = e.st.WriteProfile("other", goodConf())
	_ = e.st.Update(func(s *store.State) error { s.Devices = nil; s.Policy = nil; return nil })

	var backup json.RawMessage = raw
	if code, _, _ := e.do("POST", "/api/backup/restore", map[string]any{"password": "wrong password!!", "backup_password": copyPassword, "backup": backup}, nil); code != http.StatusForbidden {
		t.Fatalf("без пароля: %d", code)
	}
	if code, _, raw := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup_password": copyPassword, "backup": json.RawMessage(`{"format":"x"}`)}, nil); code != http.StatusBadRequest {
		t.Fatalf("не копия: %d %s", code, raw)
	}
	code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup_password": copyPassword, "backup": backup}, nil)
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
	resp, err := e.backup("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.Contains(string(openCopy(t, raw)), id) || strings.Contains(string(openCopy(t, raw)), `"device_id"`) {
		t.Fatalf("в резервной копии не должно быть идентификатора устройства: %d %s", resp.StatusCode, raw)
	}
	code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup_password": copyPassword, "backup": json.RawMessage(raw)}, nil)
	if code != 200 {
		t.Fatalf("восстановление: %d %s", code, body)
	}
	if after, err := e.st.DeviceID(); err != nil || after != id {
		t.Fatalf("после восстановления ID изменился: %q -> %q (%v)", id, after, err)
	}
}

// Секреты на диске зашифрованы, ключ лежит отдельным файлом. Резервная копия
// переносима: её защищает пароль копии, ключа контейнера в ней нет,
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
	resp, err := e.backup("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(raw), "router-secret-pass") {
		t.Fatalf("секрет в файле копии открытым текстом: %s", raw)
	}
	if in := string(openCopy(t, raw)); !strings.Contains(in, "router-secret-pass") || strings.Contains(in, "enc:v1:") || strings.Contains(in, strings.TrimSpace(string(key))) {
		t.Fatalf("в копии секреты открытые и без ключа: %s", raw)
	}
	// на другом контейнере будет другой ключ: после восстановления секрет читается и лежит зашифрованным
	if err := os.Remove(filepath.Join(e.st.Dir(), "secret.key")); err != nil {
		t.Fatal(err)
	}
	code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup_password": copyPassword, "backup": json.RawMessage(raw)}, nil)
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

// Копия без пароля бесполезна, подмена видна, а прежние открытые копии восстанавливаются.
func TestBackupIsSealed(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	_ = e.st.WriteProfile("main", goodConf())
	const admin = "correct horse battery"
	if code, _, _ := e.do("POST", "/api/backup", map[string]any{"password": admin, "backup_password": "short"}, nil); code != http.StatusBadRequest {
		t.Fatalf("короткий пароль копии: %d", code)
	}
	resp, err := e.backup(admin)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(raw), "PrivateKey") || !strings.Contains(string(raw), `"encrypted"`) {
		t.Fatalf("копия открыта: %s", raw)
	}
	restore := func(raw []byte, pw string) (int, string) {
		code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": admin, "backup_password": pw, "backup": json.RawMessage(raw)}, nil)
		return code, body
	}
	var s sealedBackup
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	change := func(fn func(*sealedBackup)) []byte {
		c := s
		x := *s.Sealed
		c.Sealed = &x
		fn(&c)
		out, _ := json.Marshal(c)
		return out
	}
	for name, c := range map[string]struct {
		raw []byte
		pw  string
	}{
		"без пароля":      {raw, ""},
		"не тот пароль":   {raw, "another password"},
		"другая версия":   {change(func(b *sealedBackup) { b.Version = "9.9.9" }), copyPassword},
		"слабый ключ":     {change(func(b *sealedBackup) { b.Sealed.Iterations = 1 }), copyPassword},
		"долгий ключ":     {change(func(b *sealedBackup) { b.Sealed.Iterations = 1 << 30 }), copyPassword},
		"обрезана":        {change(func(b *sealedBackup) { b.Sealed.Data = b.Sealed.Data[:20] }), copyPassword},
		"короткий nonce":  {change(func(b *sealedBackup) { b.Sealed.Nonce = []byte{1} }), copyPassword},
		"неизвестный KDF": {change(func(b *sealedBackup) { b.Sealed.KDF = "md5" }), copyPassword},
	} {
		if code, body := restore(c.raw, c.pw); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if code, body := restore(raw, copyPassword); code != 200 {
		t.Fatalf("верный пароль: %d %s", code, body)
	}
	if code, body := restore(openCopy(t, raw), ""); code != 200 {
		t.Fatalf("прежняя открытая копия: %d %s", code, body)
	}
}
