package web

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"

	"awg31/internal/auth"
)

// sealedBackup — резервная копия, зашифрованная паролем копии: PBKDF2-HMAC-SHA256 и AES-256-GCM.
// Версия и дата открыты, чтобы их было видно до ввода пароля, но подделать их нельзя: они входят в
// проверяемые данные.
type sealedBackup struct {
	Format  string    `json:"format"`
	Version string    `json:"version"`
	Created time.Time `json:"created"`
	Sealed  *sealed   `json:"encrypted"`
}

type sealed struct {
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       []byte `json:"salt"`
	Nonce      []byte `json:"nonce"`
	Data       []byte `json:"data"`
}

const backupKDF = "pbkdf2-sha256"

func (b sealedBackup) label() []byte {
	return []byte(b.Format + "\n" + b.Version + "\n" + b.Created.UTC().Format(time.RFC3339Nano))
}

func backupCipher(password string, salt []byte, iter int) (cipher.AEAD, error) {
	key, err := auth.DeriveKey(password, salt, iter)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealBackup(b backupFile, password string) (sealedBackup, error) {
	out := sealedBackup{Format: b.Format, Version: b.Version, Created: b.Created}
	plain, err := json.Marshal(b)
	if err != nil {
		return out, err
	}
	x := &sealed{KDF: backupKDF, Iterations: auth.Iterations, Salt: make([]byte, 16)}
	if _, err := rand.Read(x.Salt); err != nil {
		return out, err
	}
	a, err := backupCipher(password, x.Salt, x.Iterations)
	if err != nil {
		return out, err
	}
	x.Nonce = make([]byte, a.NonceSize())
	if _, err := rand.Read(x.Nonce); err != nil {
		return out, err
	}
	x.Data = a.Seal(nil, x.Nonce, plain, out.label())
	out.Sealed = x
	return out, nil
}

var errBackupPassword = errors.New("неверный пароль копии или файл повреждён")

// openBackup читает копию: зашифрованную — паролем, прежнюю открытую — как есть.
func openBackup(raw []byte, password string) (backupFile, error) {
	var b backupFile
	var s sealedBackup
	if err := json.Unmarshal(raw, &s); err != nil || s.Format != backupFormat {
		return b, errors.New("это не резервная копия awg31")
	}
	if s.Sealed != nil {
		if password == "" {
			return b, errors.New("копия зашифрована: введите пароль копии")
		}
		if s.Sealed.KDF != backupKDF {
			return b, errors.New("копия зашифрована неизвестным способом: нужна более новая версия awg31")
		}
		a, err := backupCipher(password, s.Sealed.Salt, s.Sealed.Iterations)
		if err != nil {
			return b, err
		}
		if len(s.Sealed.Nonce) != a.NonceSize() {
			return b, errBackupPassword
		}
		if raw, err = a.Open(nil, s.Sealed.Nonce, s.Sealed.Data, s.label()); err != nil {
			return b, errBackupPassword
		}
	}
	if err := json.Unmarshal(raw, &b); err != nil || b.Format != backupFormat {
		return b, errors.New("это не резервная копия awg31")
	}
	return b, nil
}
