package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"awg31/internal/conf"
)

// MaxProfiles — столько профилей можно завести. MaxBackupProfiles больше: копия прежней версии, где
// предела не было, должна восстанавливаться.
const (
	MaxProfiles       = 64
	MaxBackupProfiles = 256
)

// Замена всех профилей и настроек разом (восстановление копии). Новый набор пишется рядом, в
// profiles.new, и только потом каталоги меняются местами: до этого момента сбой ничего не портит.
// Порядок шагов:
//
//	profiles -> profiles.old, profiles.new -> profiles, state.json (с меткой RestoreID), удаление profiles.old
//
// Если питание пропало посередине, recoverProfiles при запуске по метке решает, чем закончить: метка
// каталога совпала с state.json — замена удалась, иначе возвращается прежний каталог.
const (
	profilesDir = "profiles"
	newDir      = "profiles.new"
	oldDir      = "profiles.old"
	restoreFile = ".restore-id"
)

// Staged — подготовленный, но ещё не применённый набор профилей.
type Staged struct {
	s     *Store
	id    string
	based map[string]string // профили, на которых собран набор; nil — неважно, какие были
	done  sync.Once
}

// ErrBusy — замена уже идёт: каталог profiles.new один на всех.
var ErrBusy = errors.New("уже идёт другое восстановление: дождитесь его конца")

func (t *Staged) release() { t.done.Do(t.s.staging.Unlock) }

// BasedOn запоминает, из каких профилей собран набор: если к замене они изменились (подписка принесла
// новый конфиг), Commit откажется, и свежий конфиг не пропадёт.
func (t *Staged) BasedOn(profiles map[string]string) { t.based = profiles }

// Stage проверяет профили и записывает их рядом с действующими. До Discard или Commit второй набор
// подготовить нельзя (ErrBusy).
func (s *Store) Stage(profiles map[string]string) (*Staged, error) {
	if !s.staging.TryLock() {
		return nil, ErrBusy
	}
	tmp := filepath.Join(s.dir, newDir)
	fail := func(err error) (*Staged, error) {
		_ = os.RemoveAll(tmp)
		s.staging.Unlock()
		return nil, err
	}
	if err := os.RemoveAll(tmp); err != nil {
		return fail(err)
	}
	if err := os.Mkdir(tmp, 0o700); err != nil {
		return fail(err)
	}
	for name, raw := range profiles {
		if !ValidName(name) {
			return fail(fmt.Errorf("недопустимое имя профиля «%s»", name))
		}
		if _, err := conf.Parse(raw); err != nil {
			return fail(fmt.Errorf("профиль %s: %w", name, err))
		}
		if err := writeFileAtomic(filepath.Join(tmp, name+".conf"), []byte(raw)); err != nil {
			return fail(fmt.Errorf("профиль %s: %w", name, err))
		}
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	if err := writeFileAtomic(filepath.Join(tmp, restoreFile), []byte(id)); err != nil {
		return fail(err)
	}
	return &Staged{s: s, id: id}, nil
}

// Discard убирает подготовленный набор.
func (t *Staged) Discard() {
	t.done.Do(func() {
		_ = os.RemoveAll(filepath.Join(t.s.dir, newDir))
		t.s.staging.Unlock()
	})
}

// Commit ставит подготовленный набор вместо действующего и меняет настройки. При ошибке остаются
// прежние профили и прежние настройки, а набор надо убрать (Discard).
func (t *Staged) Commit(fn func(*State) error) error {
	s := t.s
	cur, tmp, old := filepath.Join(s.dir, profilesDir), filepath.Join(s.dir, newDir), filepath.Join(s.dir, oldDir)
	s.profMu.Lock()
	defer s.profMu.Unlock()
	if t.based != nil {
		names, err := s.listProfiles()
		if err != nil {
			return err
		}
		same := len(names) == len(t.based)
		for _, n := range names {
			text, err := s.readProfile(n)
			if err != nil {
				return err
			}
			was, had := t.based[n]
			same = same && had && was == text
		}
		if !same {
			return errors.New("профили только что изменились: повторите")
		}
	}
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(cur, old); err != nil {
		return err
	}
	if err := os.Rename(tmp, cur); err != nil {
		return errors.Join(err, os.Rename(old, cur))
	}
	syncDir(s.dir)
	err := s.Update(func(st *State) error {
		if err := fn(st); err != nil {
			return err
		}
		st.RestoreID = t.id
		return nil
	})
	if err != nil {
		if rerr := os.Rename(cur, tmp); rerr != nil {
			return errors.Join(err, rerr)
		}
		return errors.Join(err, os.Rename(old, cur))
	}
	// метка убирается последней: пока цел прежний каталог, только по ней видно, что замена удалась
	if os.RemoveAll(old) == nil {
		_ = os.Remove(filepath.Join(cur, restoreFile))
	}
	t.release()
	return nil
}

// recoverProfiles заканчивает прерванную замену. restoreID — метка из state.json.
func recoverProfiles(dir, restoreID string) error {
	cur, tmp, old := filepath.Join(dir, profilesDir), filepath.Join(dir, newDir), filepath.Join(dir, oldDir)
	if _, err := os.Stat(old); err == nil {
		id, _ := os.ReadFile(filepath.Join(cur, restoreFile))
		if len(id) == 0 || string(id) != restoreID {
			// каталога ещё нет (или в нём новый набор, а настройки старые): возвращаем прежний
			if err := os.RemoveAll(cur); err != nil {
				return err
			}
			if err := os.Rename(old, cur); err != nil {
				return err
			}
		}
	}
	_ = os.RemoveAll(old)
	_ = os.RemoveAll(tmp)
	return nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
