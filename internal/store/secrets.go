package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Секреты в state.json (пароль роутера, токен и адрес уведомлений, токены подписок)
// лежат на диске зашифрованными: «enc:v1:» + base64(nonce ‖ AES-256-GCM). Ключ — 32
// случайных байта в отдельном файле secret.key (0600) рядом с state.json; в
// резервную копию он не входит. В памяти и в API хранилища секреты открытые.
//
// Что это даёт: state.json отдельно (из копии каталога, из письма в поддержку, из
// снимка диска без ключа) пароль роутера и токены не раскрывает. Чего не даёт:
// защиты от того, кто прочёл весь /data, ключ лежит там же. Закрытые ключи туннелей
// в profiles/*.conf остаются открытыми — awg-quick читает их как есть.
const (
	secretPrefix  = "enc:v1:"
	secretKeyFile = "secret.key"
)

var reSecretKeyHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// secretRef — одно секретное поле состояния: метка (она же AAD шифра, чтобы нельзя
// было подменить значение одного поля значением другого) и указатель на строку.
type secretRef struct {
	label string
	p     *string
}

// secretFields перечисляет секретные поля состояния. Для подписок указатели смотрят в
// копии структур, поэтому их нужно вернуть в карту: см. mapSecrets.
func secretFields(st *State) []secretRef {
	var out []secretRef
	if st.Router != nil {
		out = append(out, secretRef{"router.pass", &st.Router.Pass})
	}
	if st.Notify != nil {
		out = append(out, secretRef{"notify.token", &st.Notify.Token}, secretRef{"notify.url", &st.Notify.URL})
	}
	for i := range st.BGPFeeds {
		out = append(out, secretRef{"bgp.pass", &st.BGPFeeds[i].Pass})
	}
	return out
}

// mapSecrets применяет fn ко всем секретам состояния, включая токены подписок.
func mapSecrets(st *State, fn func(label string, v string) (string, error)) error {
	for _, f := range secretFields(st) {
		v, err := fn(f.label, *f.p)
		if err != nil {
			return err
		}
		*f.p = v
	}
	names := make([]string, 0, len(st.Subs))
	for n := range st.Subs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		sub := st.Subs[n]
		v, err := fn("sub.token", sub.Token)
		if err != nil {
			return err
		}
		sub.Token = v
		st.Subs[n] = sub
	}
	return nil
}

// hasSecrets — в состоянии есть непустые секреты.
func hasSecrets(st State) bool {
	found := false
	_ = mapSecrets(&st, func(_ string, v string) (string, error) {
		found = found || v != ""
		return v, nil
	})
	return found
}

// keyBox читает ключ шифрования; create — создать файл, если его нет.
func (s *Store) keyBox(create bool) (cipher.AEAD, error) {
	if s.aead != nil {
		return s.aead, nil
	}
	path := filepath.Join(s.dir, secretKeyFile)
	raw, err := os.ReadFile(path)
	var key []byte
	switch {
	case err == nil:
		h := strings.TrimSpace(string(raw))
		if !reSecretKeyHex.MatchString(h) {
			// сообщение попадает в журнал контейнера, где кириллица не читается
			return nil, fmt.Errorf("%s is corrupt (64 hex characters expected): the saved secrets cannot be read; delete the file and enter the router password and notification settings again", secretKeyFile)
		}
		key, _ = hex.DecodeString(h)
	case errors.Is(err, os.ErrNotExist) && create:
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := writeFileAtomic(path, []byte(hex.EncodeToString(key)+"\n")); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	s.aead = aead
	return aead, nil
}

func sealValue(a cipher.AEAD, label, plain string) (string, error) {
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := a.Seal(nonce, nonce, []byte(plain), []byte(label))
	return secretPrefix + base64.RawURLEncoding.EncodeToString(ct), nil
}

func openValue(a cipher.AEAD, label, enc string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(enc, secretPrefix))
	if err != nil || len(raw) < a.NonceSize()+a.Overhead() {
		return "", errors.New("malformed encrypted value")
	}
	pt, err := a.Open(nil, raw[:a.NonceSize()], raw[a.NonceSize():], []byte(label))
	if err != nil {
		return "", errors.New("cannot decrypt the value (wrong key or the value was altered)")
	}
	return string(pt), nil
}

// sealState шифрует секреты копии состояния перед записью на диск.
func (s *Store) sealState(st *State) error {
	if !hasSecrets(*st) {
		return nil // нечего шифровать: ключ без нужды не создаём
	}
	a, err := s.keyBox(true)
	if err != nil {
		return err
	}
	return mapSecrets(st, func(label, v string) (string, error) {
		if v == "" {
			return "", nil
		}
		return sealValue(a, label, v)
	})
}

// unsealState расшифровывает секреты после чтения state.json. Значения без префикса —
// открытые секреты от прежних версий: они остаются как есть, а migrate сообщает, что
// файл надо переписать. Значения, которые расшифровать не удалось (нет ключа,
// ключ другой, значение испорчено), очищаются, их метки попадают в lost.
func (s *Store) unsealState(st *State) (lost []string, migrate bool) {
	seen := map[string]bool{}
	_ = mapSecrets(st, func(label, v string) (string, error) {
		switch {
		case v == "":
			return "", nil
		case !strings.HasPrefix(v, secretPrefix):
			migrate = true
			return v, nil
		}
		a, err := s.keyBox(false)
		if err == nil {
			if pt, err := openValue(a, label, v); err == nil {
				return pt, nil
			}
		}
		if !seen[label] {
			seen[label] = true
			lost = append(lost, label)
		}
		return "", nil
	})
	return lost, migrate
}

// LostSecrets возвращает метки секретов, которые не удалось расшифровать при открытии
// (например, secret.key удалён или от другой установки): их надо ввести заново.
func (s *Store) LostSecrets() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.lost...)
}
