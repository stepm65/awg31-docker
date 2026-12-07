package store

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func TestDeviceIDIsCreatedOnceAndKept(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.DeviceID()
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(id) {
		t.Fatalf("идентификатор: %q %v", id, err)
	}
	again, _ := s.DeviceID()
	if again != id {
		t.Fatal("повторный вызов должен вернуть тот же идентификатор")
	}
	// после перезапуска (новое хранилище на том же каталоге) он тот же
	s2, _ := Open(dir)
	if reopened, _ := s2.DeviceID(); reopened != id {
		t.Fatal("после перезапуска идентификатор изменился: привязка ссылки порвалась бы")
	}
	fi, err := os.Stat(filepath.Join(dir, "device-id"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("права файла %v, ожидалось 0600", fi.Mode().Perm())
	}
}

func TestDeviceIDDiffersBetweenDevices(t *testing.T) {
	a, _ := Open(t.TempDir())
	b, _ := Open(t.TempDir())
	ia, _ := a.DeviceID()
	ib, _ := b.DeviceID()
	if ia == ib {
		t.Fatal("у разных устройств идентификаторы должны различаться")
	}
}

func TestDeviceIDConcurrentCallsAgree(t *testing.T) {
	s, _ := Open(t.TempDir())
	const n = 16
	ids := make([]string, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids[i], _ = s.DeviceID()
		}(i)
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("параллельные вызовы дали разные идентификаторы: %v", ids)
		}
	}
}

// Повреждённый файл не перезаписывается молча: новый идентификатор разорвал бы привязку.
func TestDeviceIDCorruptFileIsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	path := filepath.Join(dir, "device-id")
	if err := os.WriteFile(path, []byte("not an id\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeviceID(); err == nil {
		t.Fatal("повреждённый файл должен давать ошибку")
	} else if strings.ContainsAny(err.Error(), "абвгдежзийклмнопрстуфхцчшщъыьэюя") {
		t.Fatalf("ошибка попадает в журнал и не должна содержать кириллицу: %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "not an id\n" {
		t.Fatal("файл не должен перезаписываться")
	}
}

// Идентификатор лежит отдельным файлом, а не в state.json: резервная копия
// (она сериализует состояние) его не содержит.
func TestDeviceIDIsNotPartOfState(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	id, _ := s.DeviceID()
	if err := s.Update(func(st *State) error { st.Primary = "x"; return nil }); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(raw), id) {
		t.Fatal("идентификатор устройства попал в state.json (а значит, в резервную копию)")
	}
}
