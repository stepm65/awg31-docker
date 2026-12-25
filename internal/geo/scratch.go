package geo

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"time"
)

// На встроенной памяти роутера запись — это износ, а место на счету. Если задан CacheDir (каталог в
// оперативной памяти), скачиваемое и значки живут там, а в Dir попадают только готовые списки, и
// только когда их содержимое изменилось. Поэтому после перезагрузки правила работают сразу.

// scratch — каталог для недокачанного и для кеша значков.
func (s *Store) scratch() string {
	if s.CacheDir != "" && os.MkdirAll(s.CacheDir, 0o700) == nil {
		return s.CacheDir
	}
	return s.Dir
}

// install ставит готовый файл tmp на место dst. Внутри одного каталога это переименование; из
// другого файл копируется, а если содержимое то же, обновляется только время проверки.
func install(tmp, dst string) error {
	if filepath.Dir(tmp) == filepath.Dir(dst) {
		return os.Rename(tmp, dst)
	}
	defer os.Remove(tmp)
	if sameFile(tmp, dst) {
		now := time.Now()
		return os.Chtimes(dst, now, now)
	}
	in, err := os.Open(tmp)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(dst), ".geo-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(out.Name(), 0o600)
	}
	if err != nil {
		return err
	}
	return os.Rename(out.Name(), dst)
}

func sameFile(a, b string) bool {
	x, err1 := os.Open(a)
	if err1 != nil {
		return false
	}
	defer x.Close()
	y, err2 := os.Open(b)
	if err2 != nil {
		return false
	}
	defer y.Close()
	sx, err1 := x.Stat()
	sy, err2 := y.Stat()
	if err1 != nil || err2 != nil || sx.Size() != sy.Size() {
		return false
	}
	p, q := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, e1 := io.ReadFull(x, p)
		m, _ := io.ReadFull(y, q)
		if !bytes.Equal(p[:n], q[:m]) {
			return false
		}
		if e1 != nil {
			return e1 == io.EOF || e1 == io.ErrUnexpectedEOF
		}
	}
}
