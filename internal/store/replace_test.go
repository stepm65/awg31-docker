package store

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func profText(n int) string {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	return fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = 10.0.0.%d/32\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0\nEndpoint = 192.0.2.1:51820\n", key, n, key)
}

func names(t *testing.T, s *Store) string {
	t.Helper()
	n, err := s.ListProfiles()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(n, ",")
}

func openAt(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func leftovers(t *testing.T, dir string) {
	t.Helper()
	for _, d := range []string{newDir, oldDir, filepath.Join(profilesDir, restoreFile)} {
		if _, err := os.Stat(filepath.Join(dir, d)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("остался %s (%v)", d, err)
		}
	}
}

func TestReplaceIsAllOrNothing(t *testing.T) {
	dir := t.TempDir()
	s := openAt(t, dir)
	for i, n := range []string{"home", "work"} {
		if err := s.WriteProfile(n, profText(i+2)); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Update(func(st *State) error { st.Primary = "home"; return nil })

	// плохой профиль — ничего не подготовлено
	if _, err := s.Stage(map[string]string{"a": profText(9), "b": "мусор"}); err == nil {
		t.Fatal("непригодный профиль должен отвергаться")
	}
	leftovers(t, dir)

	// настройки не записались — прежний набор на месте
	st, err := s.Stage(map[string]string{"new": profText(9)})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Commit(func(*State) error { return errors.New("нет места") }); err == nil {
		t.Fatal("ошибка потерялась")
	}
	st.Discard()
	if names(t, s) != "home,work" || s.Snapshot().Primary != "home" {
		t.Fatalf("прежний набор пострадал: %s", names(t, s))
	}
	leftovers(t, dir)

	if st, err = s.Stage(map[string]string{"new": profText(9)}); err != nil {
		t.Fatal(err)
	}
	if err := st.Commit(func(x *State) error { x.Primary = "new"; return nil }); err != nil {
		t.Fatal(err)
	}
	leftovers(t, dir)
	if s = openAt(t, dir); names(t, s) != "new" || s.Snapshot().Primary != "new" {
		t.Fatalf("после замены: %s", names(t, s))
	}
}

// Питание пропало между шагами: при запуске набор либо целиком прежний, либо целиком новый.
func TestReplaceSurvivesPowerLoss(t *testing.T) {
	base := func(t *testing.T) (string, *Store) {
		dir := t.TempDir()
		s := openAt(t, dir)
		_ = s.WriteProfile("old", profText(2))
		_ = s.Update(func(st *State) error { st.Primary = "old"; return nil })
		if _, err := s.Stage(map[string]string{"new": profText(3)}); err != nil {
			t.Fatal(err)
		}
		return dir, s
	}
	mv := func(t *testing.T, dir, a, b string) {
		if err := os.Rename(filepath.Join(dir, a), filepath.Join(dir, b)); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		steps func(t *testing.T, dir string, s *Store)
		want  string
	}{
		"до замены":             {func(*testing.T, string, *Store) {}, "old"},
		"прежний каталог убран": {func(t *testing.T, d string, _ *Store) { mv(t, d, profilesDir, oldDir) }, "old"},
		"новый каталог, старые настройки": {func(t *testing.T, d string, _ *Store) {
			mv(t, d, profilesDir, oldDir)
			mv(t, d, newDir, profilesDir)
		}, "old"},
		"новые настройки, прежний каталог не удалён": {func(t *testing.T, d string, s *Store) {
			mv(t, d, profilesDir, oldDir)
			mv(t, d, newDir, profilesDir)
			id, _ := os.ReadFile(filepath.Join(d, profilesDir, restoreFile))
			_ = s.Update(func(st *State) error { st.RestoreID = string(id); st.Primary = "new"; return nil })
		}, "new"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, s := base(t)
			c.steps(t, dir, s)
			for range 2 { // второй запуск ничего не меняет
				s = openAt(t, dir)
				if names(t, s) != c.want || s.Snapshot().Primary != c.want {
					t.Fatalf("профили %s, основной %s, ожидалось %s", names(t, s), s.Snapshot().Primary, c.want)
				}
			}
			for _, d := range []string{newDir, oldDir} {
				if _, err := os.Stat(filepath.Join(dir, d)); err == nil {
					t.Errorf("остался %s", d)
				}
			}
		})
	}
}

func TestProfileLimit(t *testing.T) {
	s := openAt(t, t.TempDir())
	for i := range MaxProfiles {
		if err := s.WriteProfile(fmt.Sprintf("p%d", i), profText(2)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.WriteProfile("extra", profText(2)); err == nil {
		t.Error("65-й профиль заводить нельзя")
	}
	if err := s.WriteProfile("p0", profText(3)); err != nil {
		t.Errorf("уже заведённый изменить можно: %v", err)
	}
}

func TestOneReplaceAtATime(t *testing.T) {
	dir := t.TempDir()
	s := openAt(t, dir)
	_ = s.WriteProfile("a", profText(2))
	one, err := s.Stage(map[string]string{"one": profText(3)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stage(map[string]string{"two": profText(4)}); !errors.Is(err, ErrBusy) {
		t.Fatalf("второй набор: %v", err)
	}
	if err := one.Commit(func(*State) error { return nil }); err != nil || names(t, s) != "one" {
		t.Fatalf("первый пострадал: %v %s", err, names(t, s))
	}
	one.Discard() // лишний вызов не трогает чужой набор
	two, err := s.Stage(map[string]string{"two": profText(4)})
	if err != nil {
		t.Fatal(err)
	}
	one.Discard()
	// пока готовились, подписка принесла новый конфиг
	two.BasedOn(map[string]string{"one": profText(3)})
	_ = s.WriteProfile("one", profText(5))
	if err := two.Commit(func(*State) error { return nil }); err == nil || names(t, s) != "one" {
		t.Fatalf("свежий конфиг потерян: %v %s", err, names(t, s))
	}
	two.Discard()
	leftovers(t, dir)
	if _, err := s.Stage(map[string]string{"bad": "мусор"}); err == nil {
		t.Fatal("мусор принят")
	}
	if x, err := s.Stage(nil); err != nil {
		t.Fatalf("после отказа замок остался: %v", err)
	} else {
		x.Discard()
	}
}
