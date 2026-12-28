package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Копии перед изменениями: /data/history/<номер>.json. Хранятся последние MaxCopies и не больше
// maxCopiesSize байт. Содержимое зашифровано ключом secret.key: в копии есть и закрытые ключи туннелей,
// в том числе уже удалённых. Открыто только то, что видно в списке.
const (
	MaxCopies     = 10
	maxCopiesSize = 2 << 20
	copyLabel     = "history"
)

// Copy — сведения о копии: что собирались изменить и сколько тогда было правил и туннелей.
type Copy struct {
	ID      int       `json:"id"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Name    string    `json:"name,omitempty"`
	Rules   int       `json:"rules"`
	Tunnels int       `json:"tunnels"`
}

type copyFile struct {
	Copy
	Data string `json:"data"`
}

// CopyBody — содержимое копии. Логина и пароля администратора в ней нет.
type CopyBody struct {
	State    State             `json:"state"`
	Profiles map[string]string `json:"profiles"`
}

// ErrNoCopy — копии нет (вытеснена новыми) или она не читается.
var ErrNoCopy = errors.New("копия не найдена или повреждена")

func (s *Store) copiesDir() string { return filepath.Join(s.dir, "history") }
func (s *Store) copyPath(id int) string {
	return filepath.Join(s.copiesDir(), fmt.Sprintf("%06d.json", id))
}
func (s *Store) readCopy(id int) (c copyFile, err error) {
	raw, err := os.ReadFile(s.copyPath(id))
	if err == nil {
		err = json.Unmarshal(raw, &c)
	}
	c.ID = id
	return c, err
}

// copyIDs — номера копий по возрастанию.
func (s *Store) copyIDs() (ids []int) {
	entries, _ := os.ReadDir(s.copiesDir())
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if id, err := strconv.Atoi(n); ok && err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// settled убирает из состояния то, что меняется само: по нему видно, правил ли настройки человек.
func (b CopyBody) settled() CopyBody {
	st := b.State.clone()
	st.Update, st.Pause, st.Primary, st.Up, st.ScheduleOff = nil, nil, "", nil, time.Time{}
	for n, x := range st.Subs {
		st.Subs[n] = Sub{URL: x.URL, Token: x.Token, PinSHA256: x.PinSHA256, InsecureTLS: x.InsecureTLS, IntervalMin: x.IntervalMin}
	}
	return CopyBody{st, b.Profiles}
}

// Remember сохраняет нынешние настройки и профили перед изменением. Если с прошлой копии ничего не
// изменилось, новая её заменяет: одинаковые копии не вытесняют полезные.
func (s *Store) Remember(kind, name string, rules int) error {
	s.profMu.RLock() // порядок замков везде один: сначала профили, потом настройки
	defer s.profMu.RUnlock()
	names, err := s.listProfiles()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := CopyBody{State: s.st.clone(), Profiles: map[string]string{}}
	b.State.User, b.State.PassHash, b.State.LoginSeen, b.State.Pause = "", "", nil, nil
	b.State.ScheduleOff, b.State.RestoreID = time.Time{}, ""
	for _, n := range names {
		if b.Profiles[n], err = s.readProfile(n); err != nil {
			return err
		}
	}
	plain, err := json.Marshal(b)
	if err != nil {
		return err
	}
	ids, next := s.copyIDs(), 1
	if len(ids) > 0 {
		next = ids[len(ids)-1] + 1
		if last, err := s.openCopy(next - 1); err == nil {
			var now CopyBody // через JSON: пустые списки и время сравниваются одинаково
			if json.Unmarshal(plain, &now) == nil && reflect.DeepEqual(last.settled(), now.settled()) {
				_ = os.Remove(s.copyPath(next - 1)) // та же копия, но с новым названием
				ids = ids[:len(ids)-1]
			}
		}
	}
	a, err := s.keyBox(true)
	if err != nil {
		return err
	}
	c := copyFile{Copy: Copy{ID: next, At: time.Now().UTC(), Kind: kind, Name: name, Rules: rules, Tunnels: len(names)}}
	if c.Data, err = sealValue(a, copyLabel, string(plain)); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.copiesDir(), 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic(s.copyPath(next), raw); err != nil {
		return err
	}
	size := int64(0)
	ids = append(ids, next)
	for i := len(ids) - 1; i >= 0; i-- {
		if fi, err := os.Stat(s.copyPath(ids[i])); err == nil {
			size += fi.Size()
		}
		if n := len(ids) - i; n > MaxCopies || (n > 1 && size > maxCopiesSize) {
			_ = os.Remove(s.copyPath(ids[i]))
		}
	}
	return nil
}

// Copies возвращает список копий, последняя — первой.
func (s *Store) Copies() []Copy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out, ids := []Copy{}, s.copyIDs()
	for i := len(ids) - 1; i >= 0; i-- {
		if c, err := s.readCopy(ids[i]); err == nil {
			out = append(out, c.Copy)
		}
	}
	return out
}

// OpenCopy расшифровывает копию.
func (s *Store) OpenCopy(id int) (CopyBody, error) {
	s.mu.Lock() // ключ читается лениво
	defer s.mu.Unlock()
	return s.openCopy(id)
}

func (s *Store) openCopy(id int) (b CopyBody, err error) {
	c, err := s.readCopy(id)
	if err != nil {
		return b, ErrNoCopy
	}
	a, err := s.keyBox(false)
	if err != nil {
		return b, ErrNoCopy
	}
	plain, err := openValue(a, copyLabel, c.Data)
	if err != nil || json.Unmarshal([]byte(plain), &b) != nil {
		return b, ErrNoCopy
	}
	return b, nil
}
