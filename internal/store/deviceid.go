package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// deviceIDFile — файл с идентификатором устройства в каталоге данных.
const deviceIDFile = "device-id"

var reDeviceIDHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

var deviceIDMu sync.Mutex

// DeviceID возвращает постоянный идентификатор этого контейнера: 32 случайных
// байта в hex. Он создаётся при первом обращении и лежит отдельным файлом
// (0600) рядом с state.json, а не в состоянии, поэтому в резервную копию не
// попадает и восстановление копии с другого устройства его не подменяет.
//
// Нужен для привязки ссылки подписки панели к одному роутеру: панель запоминает
// хэш идентификатора у первого, кто забрал конфиг. Случайное значение, а не
// MAC или machine-id: MAC контейнера в Docker меняется при пересоздании, а в
// образе FROM scratch нет machine-id.
//
// Повреждённый файл не перезаписывается (новый идентификатор молча разорвал бы
// привязку): возвращается ошибка, файл можно удалить вручную.
func (s *Store) DeviceID() (string, error) {
	deviceIDMu.Lock()
	defer deviceIDMu.Unlock()

	path := filepath.Join(s.dir, deviceIDFile)
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		id := strings.TrimSpace(string(raw))
		if !reDeviceIDHex.MatchString(id) {
			// на английском: сообщение попадает в журнал контейнера, где кириллица не читается
			return "", fmt.Errorf("%s is corrupt (64 hex characters expected): delete it to create a new ID", deviceIDFile)
		}
		return id, nil
	case !errors.Is(err, os.ErrNotExist):
		return "", err
	}

	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b[:])
	if err := writeFileAtomic(path, []byte(id+"\n")); err != nil {
		return "", err
	}
	return id, nil
}
