package geo

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Кеш значков — один файл <Dir>/icons.cache: на RouterOS каталог данных виден в Files, и сотни
// мелких файлов там мешают. Записи только дописываются, для сайта действует последняя:
//
//	длина имени (1) | имя | время, unix (8) | размер (4) | картинка
//
// Размер 0 — «значка нет». Оборванная или испорченная запись отбрасывается вместе с хвостом файла.
const (
	iconMagic     = "awgicon1"
	iconFile      = "icons.cache"
	iconCacheSize = 32 << 20 // предел всего файла
)

type iconRec struct {
	off  int64 // где лежит картинка
	size int64
	at   time.Time
}

type iconCache struct {
	f     *os.File
	idx   map[string]iconRec
	end   int64
	stale bool // в файле есть записи, которые уже не действуют
}

// openIcons открывает кеш и читает указатель; картинки остаются на диске. Вызывается под iconMu.
func (s *Store) openIcons() (*iconCache, error) {
	if s.icons != nil {
		return s.icons, nil
	}
	dir := s.scratch()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if dir != s.Dir { // значки перешли в оперативную память: прежний файл только занимает место
		_ = os.Remove(filepath.Join(s.Dir, iconFile))
	}
	f, err := os.OpenFile(filepath.Join(dir, iconFile), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	c := &iconCache{f: f, idx: map[string]iconRec{}}
	if err := c.scan(); err != nil {
		f.Close()
		return nil, err
	}
	s.icons = c
	s.importOldIcons(c)
	return c, nil
}

func (c *iconCache) scan() error {
	st, err := c.f.Stat()
	if err != nil {
		return err
	}
	r := bufio.NewReader(io.NewSectionReader(c.f, 0, st.Size()))
	head := make([]byte, len(iconMagic))
	if _, err := io.ReadFull(r, head); err != nil || string(head) != iconMagic {
		if err := c.f.Truncate(0); err != nil {
			return err
		}
		if _, err := c.f.WriteAt([]byte(iconMagic), 0); err != nil {
			return err
		}
		c.end = int64(len(iconMagic))
		return nil
	}
	c.end = int64(len(iconMagic))
	for {
		n, err := r.ReadByte()
		if err != nil {
			break
		}
		b := make([]byte, int(n)+12)
		if _, err := io.ReadFull(r, b); err != nil {
			break
		}
		site, size := string(b[:n]), int64(binary.BigEndian.Uint32(b[int(n)+8:]))
		off := c.end + 1 + int64(len(b))
		if !IconSite(site) || size > maxIconSize || off+size > st.Size() {
			break
		}
		if _, err := r.Discard(int(size)); err != nil {
			break
		}
		if _, dup := c.idx[site]; dup {
			c.stale = true
		}
		c.idx[site] = iconRec{off: off, size: size, at: time.Unix(int64(binary.BigEndian.Uint64(b[n:])), 0)}
		c.end = off + size
	}
	if c.end < st.Size() {
		return c.f.Truncate(c.end)
	}
	return nil
}

// put дописывает запись; пустые data означают «значка нет».
func (c *iconCache) put(site string, data []byte, at time.Time) error {
	if c.end+int64(len(data)) > iconCacheSize {
		return errors.New("кеш значков заполнен")
	}
	b := make([]byte, 0, len(site)+13+len(data))
	b = append(append(b, byte(len(site))), site...)
	b = binary.BigEndian.AppendUint64(b, uint64(at.Unix()))
	b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
	b = append(b, data...)
	if _, err := c.f.WriteAt(b, c.end); err != nil {
		_ = c.f.Truncate(c.end)
		return err
	}
	if _, dup := c.idx[site]; dup {
		c.stale = true
	}
	c.idx[site] = iconRec{off: c.end + int64(len(b)-len(data)), size: int64(len(data)), at: at}
	c.end += int64(len(b))
	return nil
}

// get возвращает картинку; found без data — известно, что значка нет.
func (c *iconCache) get(site string) (data []byte, at time.Time, found bool) {
	r, ok := c.idx[site]
	if !ok {
		return nil, time.Time{}, false
	}
	data = make([]byte, r.size)
	if _, err := c.f.ReadAt(data, r.off); err != nil {
		return nil, time.Time{}, false
	}
	return data, r.at, true
}

// compactIcons переписывает файл без устаревших записей и сайтов, для которых keep отвечает «нет».
func (s *Store) compactIcons(keep func(site string) bool) error {
	old := s.icons
	path := filepath.Join(s.scratch(), iconFile)
	f, err := os.OpenFile(path+".tmp", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	fail := func(err error) error { f.Close(); _ = os.Remove(path + ".tmp"); return err }
	if _, err := f.WriteAt([]byte(iconMagic), 0); err != nil {
		return fail(err)
	}
	c := &iconCache{f: f, idx: map[string]iconRec{}, end: int64(len(iconMagic))}
	for site := range old.idx {
		if !keep(site) {
			continue
		}
		if data, at, ok := old.get(site); ok {
			if err := c.put(site, data, at); err != nil {
				return fail(err)
			}
		}
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return fail(err)
	}
	old.f.Close()
	s.icons = c
	return nil
}

// importOldIcons переносит значки из каталога icons, где до 0.9.14 на каждый сайт был свой файл.
// Каталог удаляется, только если перенеслось всё.
func (s *Store) importOldIcons(c *iconCache) {
	dir := filepath.Join(s.Dir, "icons")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		name := e.Name()
		site, isImg := strings.CutSuffix(name, ".img")
		if !isImg {
			site, _ = strings.CutSuffix(name, ".none")
		}
		st, err := e.Info()
		if site == name || !IconSite(site) || err != nil || !st.Mode().IsRegular() || st.Size() > maxIconSize {
			continue
		}
		if _, ok := c.idx[site]; ok {
			continue
		}
		var data []byte
		if isImg {
			if data, err = os.ReadFile(filepath.Join(dir, name)); err != nil || iconType(data) == "" {
				continue
			}
		}
		if c.put(site, data, st.ModTime()) != nil {
			return
		}
	}
	if c.f.Sync() == nil {
		_ = os.RemoveAll(dir)
	}
}

// PrepareIcons открывает кеш при запуске: старый каталог значков исчезает сразу, а не при первом
// открытии каталога сервисов.
func (s *Store) PrepareIcons() {
	// недокачанное, если контейнер остановили во время загрузки: на внутренней памяти каждый мегабайт на счету
	for _, dir := range []string{s.Dir, s.scratch()} {
		left, _ := filepath.Glob(filepath.Join(dir, ".geo-*"))
		for _, f := range left {
			_ = os.Remove(f)
		}
	}
	s.iconMu.Lock()
	defer s.iconMu.Unlock()
	_, _ = s.openIcons()
}

// PruneIcons удаляет из кеша значки сайтов, которых больше нет в загруженной базе geosite (после
// смены источника или обновления списка). Без базы ничего не трогает.
func (s *Store) PruneIcons() {
	// значки есть только у источников вида IPList: встроенного и заданного своей ссылкой
	cats := append(append([]string(nil), s.SourceCategories("geosite", "iplist")...), s.Categories("geosite")...)
	if len(cats) == 0 {
		return
	}
	have := make(map[string]bool, len(cats))
	for _, c := range cats {
		have[c] = true
	}
	s.iconMu.Lock()
	defer s.iconMu.Unlock()
	c, err := s.openIcons()
	if err != nil {
		return
	}
	drop := c.stale
	for site := range c.idx {
		drop = drop || !have[site]
	}
	if drop {
		_ = s.compactIcons(func(site string) bool { return have[site] })
	}
}
