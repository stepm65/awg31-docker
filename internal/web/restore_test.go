package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Копия либо полная, либо её нет; то, что скачалось, восстанавливается.
func TestBackupIsCompleteOrRefused(t *testing.T) {
	e := policyEnv(t, true)
	e.setup()
	for i := range 64 {
		if err := e.st.WriteProfile(fmt.Sprintf("p%d", i), goodConf()); err != nil {
			t.Fatal(err)
		}
	}
	// 65-й лежит с прежней версии, где предела не было
	src, _ := os.ReadFile(filepath.Join(e.st.Dir(), "profiles", "p0.conf"))
	if err := os.WriteFile(filepath.Join(e.st.Dir(), "profiles", "legacy.conf"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	resp, err := e.backup("correct horse battery")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", err, resp)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	_ = e.st.DeleteProfile("legacy")
	restore := func() (int, string) {
		code, _, body := e.do("POST", "/api/backup/restore", map[string]any{"password": "correct horse battery", "backup_password": copyPassword, "backup": json.RawMessage(raw)}, nil)
		return code, string(body)
	}
	if code, body := restore(); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if n, _ := e.st.ListProfiles(); len(n) != 65 {
		t.Fatalf("восстановлено %d профилей", len(n))
	}

	// испорченный профиль: копия не выдаётся
	bad := filepath.Join(e.st.Dir(), "profiles", "p1.conf")
	if err := os.WriteFile(bad, []byte("мусор"), 0o600); err != nil {
		t.Fatal(err)
	}
	if resp, err = e.backup("correct horse battery"); err != nil || resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("неполная копия выдана: %v %v", err, resp.StatusCode)
	}
	txt, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(txt), "p1") {
		t.Errorf("не сказано, что с профилем: %s", txt)
	}
}
