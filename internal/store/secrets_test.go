package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testRouterPass = "r0uter-Pa$$ w0rd"
	testBotToken   = "123456:ABC-DEF-bot-token"
	testHookURL    = "https://hooks.example/services/T000/B000/XXXXsecretXXXX"
	testSubToken   = "sub-token-abcdef0123456789"
)

func withSecrets(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(st *State) error {
		r := DefaultRouter()
		r.Mode, r.Pass = RouterAddressList, testRouterPass
		st.Router = &r
		n := DefaultNotify()
		n.Enabled, n.Token, n.URL = true, testBotToken, testHookURL
		st.Notify = &n
		st.Subs["p1"] = Sub{URL: "https://panel.example/sub/x", Token: testSubToken, IntervalMin: 60}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSecretsAreEncryptedOnDiskAndOpenInMemory(t *testing.T) {
	dir := t.TempDir()
	s := withSecrets(t, dir)
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{testRouterPass, testBotToken, testHookURL, testSubToken, "XXXXsecretXXXX"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("секрет %q лежит в state.json открытым:\n%s", secret, raw)
		}
	}
	if strings.Count(string(raw), secretPrefix) != 4 {
		t.Fatalf("ждали четыре зашифрованных значения:\n%s", raw)
	}
	if got := s.Snapshot().RouterSettings().Pass; got != testRouterPass {
		t.Fatalf("в памяти пароль открытый: %q", got)
	}
	// после перезапуска всё читается обратно
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := s2.Snapshot()
	if st.RouterSettings().Pass != testRouterPass || st.NotifySettings().Token != testBotToken ||
		st.NotifySettings().URL != testHookURL || st.Subs["p1"].Token != testSubToken || len(s2.LostSecrets()) != 0 {
		t.Fatalf("секреты после перезапуска: %+v lost=%v", st, s2.LostSecrets())
	}
	for _, f := range []string{"state.json", secretKeyFile} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: права %v, ошибка %v", f, fi, err)
		}
	}
}

func TestSecretKeyIsNotCreatedWithoutSecrets(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(st *State) error { st.Primary = "a"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, secretKeyFile)); !os.IsNotExist(err) {
		t.Fatal("ключ создаётся только когда есть что шифровать")
	}
}

func TestSecretsEncryptedWithFreshNonceEachWrite(t *testing.T) {
	dir := t.TempDir()
	s := withSecrets(t, dir)
	read := func() string { b, _ := os.ReadFile(filepath.Join(dir, "state.json")); return string(b) }
	first := read()
	if err := s.Update(func(st *State) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if read() == first {
		t.Fatal("один и тот же шифртекст при повторной записи: nonce должен быть новым")
	}
}

func TestPlainSecretsFromOlderVersionAreEncryptedOnOpen(t *testing.T) {
	dir := t.TempDir()
	old := State{Subs: map[string]Sub{"p1": {URL: "https://x.example/s", Token: testSubToken, IntervalMin: 60}}, Up: map[string]bool{},
		Router: &Router{Mode: RouterAddressList, URL: "https://192.168.1.1", User: "u", Pass: testRouterPass}}
	raw, _ := json.Marshal(old)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().RouterSettings().Pass; got != testRouterPass || s.Snapshot().Subs["p1"].Token != testSubToken {
		t.Fatalf("прежние секреты читаются как есть: %q", got)
	}
	disk, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(disk), testRouterPass) || strings.Contains(string(disk), testSubToken) || !strings.Contains(string(disk), secretPrefix) {
		t.Fatalf("при открытии файл должен быть переписан с шифрованием:\n%s", disk)
	}
}

func TestMissingKeyDropsOnlySecrets(t *testing.T) {
	dir := t.TempDir()
	s := withSecrets(t, dir)
	_ = s.Update(func(st *State) error { st.Primary = "keep-me"; st.Priority = []string{"a", "b"}; return nil })
	if err := os.Remove(filepath.Join(dir, secretKeyFile)); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("потеря ключа не должна ломать запуск: %v", err)
	}
	st := s2.Snapshot()
	if st.Primary != "keep-me" || len(st.Priority) != 2 || st.RouterSettings().Mode != RouterAddressList {
		t.Fatalf("остальные настройки на месте: %+v", st)
	}
	if st.RouterSettings().Pass != "" || st.NotifySettings().Token != "" || st.NotifySettings().URL != "" || st.Subs["p1"].Token != "" {
		t.Fatalf("секреты без ключа очищены: %+v", st)
	}
	if got := strings.Join(s2.LostSecrets(), ","); got != "router.pass,notify.token,notify.url,sub.token" {
		t.Fatalf("потерянные секреты названы: %q", got)
	}
	// новые секреты сохраняются с новым ключом
	if err := s2.Update(func(st *State) error { st.Router.Pass = "new"; return nil }); err != nil {
		t.Fatal(err)
	}
	s3, _ := Open(dir)
	if s3.Snapshot().RouterSettings().Pass != "new" {
		t.Fatal("новый пароль после потери ключа")
	}
}

func TestWrongKeyAndCorruptKey(t *testing.T) {
	dir := t.TempDir()
	withSecrets(t, dir)
	keyPath := filepath.Join(dir, secretKeyFile)
	if err := os.WriteFile(keyPath, []byte(strings.Repeat("ab", 32)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil || s.Snapshot().RouterSettings().Pass != "" || len(s.LostSecrets()) == 0 {
		t.Fatalf("чужой ключ: секреты не читаются, запуск не ломается: %v %v", err, s.LostSecrets())
	}
	// испорченный ключ не перезаписывается молча
	if err := os.WriteFile(keyPath, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(func(st *State) error { st.Router.Pass = "x"; return nil })
	if err == nil || !strings.Contains(err.Error(), secretKeyFile+" is corrupt") {
		t.Fatalf("испорченный ключ даёт понятную ошибку, а не новый ключ: %v", err)
	}
	if b, _ := os.ReadFile(keyPath); string(b) != "not a key" {
		t.Fatal("испорченный файл ключа не трогаем")
	}
	if s.Snapshot().RouterSettings().Pass == "x" {
		t.Fatal("при ошибке записи состояние не меняется")
	}
}

func TestSecretsCannotBeSwappedBetweenFields(t *testing.T) {
	dir := t.TempDir()
	withSecrets(t, dir)
	path := filepath.Join(dir, "state.json")
	raw, _ := os.ReadFile(path)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	router := m["router"].(map[string]any)
	notify := m["notify"].(map[string]any)
	router["pass"], notify["token"] = notify["token"], router["pass"] // подмена значений местами
	raw, _ = json.Marshal(m)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := s.Snapshot()
	if st.RouterSettings().Pass != "" || st.NotifySettings().Token != "" {
		t.Fatalf("значение из другого поля не принимается: %q %q", st.RouterSettings().Pass, st.NotifySettings().Token)
	}
}

func TestEmptySecretsStayEmpty(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	_ = s.Update(func(st *State) error {
		r := DefaultRouter()
		st.Router = &r
		return nil
	})
	raw, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(raw), secretPrefix) {
		t.Fatalf("пустое значение не шифруется:\n%s", raw)
	}
}

func TestOnlyFilledSecretsAreEncrypted(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	_ = s.Update(func(st *State) error {
		r := DefaultRouter() // пароль не задан
		st.Router = &r
		st.Subs["p1"] = Sub{URL: "https://x.example/s", Token: testSubToken, IntervalMin: 60}
		return nil
	})
	raw, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Count(string(raw), secretPrefix) != 1 {
		t.Fatalf("зашифровано должно быть только значение токена:\n%s", raw)
	}
	past := time.Unix(1_600_000_000, 0)
	if err := os.Chtimes(filepath.Join(dir, "state.json"), past, past); err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(dir)
	if s2.Snapshot().RouterSettings().Pass != "" || len(s2.LostSecrets()) != 0 {
		t.Fatalf("пустой пароль остаётся пустым и не считается потерянным: %v", s2.LostSecrets())
	}
	if fi, _ := os.Stat(filepath.Join(dir, "state.json")); !fi.ModTime().Equal(past) {
		t.Fatal("при открытии без открытых секретов файл не переписывается")
	}
}
