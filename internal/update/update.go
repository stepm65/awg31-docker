// Package update сообщает о новой версии: раз в сутки один запрос к GitHub за последним
// выпуском. Сам контейнер ничего не скачивает и не обновляет; в запросе нет ни версии, ни
// сведений об установке. Выключается в «Обслуживании» или UPDATE_CHECK=off.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"awg31/internal/store"
)

const (
	defaultURL  = "https://api.github.com/repos/stepm65/awg31-docker/releases/latest"
	releasePage = "https://github.com/stepm65/awg31-docker/releases/tag/v"
	period      = 24 * time.Hour
	retry       = 6 * time.Hour
	firstDelay  = 3 * time.Minute // после старта: дать подняться туннелям и сети
)

var reVersion = regexp.MustCompile(`^v?([0-9]{1,5})\.([0-9]{1,5})\.([0-9]{1,5})(-[0-9A-Za-z.]+)?$`)

// parse разбирает «0.9.12», «v0.9.12» и сборку «0.9.12-dev»; pre — есть суффикс.
func parse(s string) (v [3]int, pre, ok bool) {
	m := reVersion.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return v, false, false
	}
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, m[4] != "", true
}

// Newer сообщает, что latest новее current. Сборка с суффиксом старше выпуска того же номера.
// Для неизвестной версии (сборка «dev») ответ всегда «нет».
func Newer(latest, current string) bool {
	l, lpre, ok1 := parse(latest)
	c, cpre, ok2 := parse(current)
	if !ok1 || !ok2 || lpre {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return cpre
}

// Checker проверяет выпуски и помнит результат в state.json.
type Checker struct {
	Store   *store.Store
	Current string
	Off     bool // UPDATE_CHECK=off: из интерфейса не включается
	URL     string
	Client  *http.Client
	Logf    func(string, ...any)
	// OnNew вызывается один раз на каждую новую версию.
	OnNew func(version string)
	Now   func() time.Time
}

// View — состояние для интерфейса.
type View struct {
	Enabled   bool      `json:"enabled"`
	Locked    bool      `json:"locked"` // выключено переменной окружения
	Current   string    `json:"current"`
	Latest    string    `json:"latest,omitempty"`
	Available bool      `json:"available"`
	URL       string    `json:"url,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Checker) logf(f string, a ...any) {
	if c.Logf != nil {
		c.Logf(f, a...)
	}
}

// View возвращает состояние без обращения к сети.
func (c *Checker) View() View {
	u := c.Store.Snapshot().UpdateSettings()
	v := View{Enabled: !c.Off && !u.Off, Locked: c.Off, Current: c.Current, CheckedAt: u.CheckedAt}
	if _, _, ok := parse(u.Latest); ok {
		v.Latest = u.Latest
		if v.Enabled && Newer(u.Latest, c.Current) {
			v.Available, v.URL = true, releasePage+u.Latest
		}
	}
	return v
}

// SetEnabled включает или выключает проверку.
func (c *Checker) SetEnabled(on bool) error {
	if on && c.Off {
		return errors.New("проверка версий выключена переменной UPDATE_CHECK")
	}
	return c.Store.Update(func(s *store.State) error {
		u := s.UpdateSettings()
		u.Off = !on
		s.Update = &u
		return nil
	})
}

// Check спрашивает GitHub о последнем выпуске.
func (c *Checker) Check(ctx context.Context) error {
	if c.Off || c.Store.Snapshot().UpdateSettings().Off {
		return errors.New("проверка версий выключена")
	}
	latest, err := c.fetch(ctx)
	if err != nil {
		return err
	}
	fresh := false
	if err := c.Store.Update(func(s *store.State) error {
		u := s.UpdateSettings()
		u.Latest, u.CheckedAt = latest, c.now().UTC()
		if Newer(latest, c.Current) && u.Notified != latest {
			u.Notified, fresh = latest, true
		}
		s.Update = &u
		return nil
	}); err != nil {
		return err
	}
	if fresh {
		c.logf("new version available: %s (running %s)", latest, c.Current)
		if c.OnNew != nil {
			c.OnNew(latest)
		}
	}
	return nil
}

// errBuilding — тег уже поставлен, но образ и файлы ещё собираются (около 15 минут). SHA256SUMS
// появляется в релизе после публикации образа: без него обновляться рано.
type errBuilding string

func (v errBuilding) Error() string {
	return fmt.Sprintf("выпуск %s ещё собирается: проверьте позже", string(v))
}

func (c *Checker) fetch(ctx context.Context) (string, error) {
	url, client := c.URL, c.Client
	if url == "" {
		url = defaultURL
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "awg31-docker") // GitHub требует User-Agent; версию не сообщаем
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("GitHub не ответил: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub ответил кодом %d", resp.StatusCode)
	}
	var rel struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return "", errors.New("GitHub прислал непонятный ответ о выпусках")
	}
	if _, pre, ok := parse(rel.Tag); !ok || pre || rel.Draft || rel.Prerelease {
		return "", errors.New("GitHub прислал непонятный ответ о выпусках")
	}
	latest := strings.TrimPrefix(rel.Tag, "v")
	for _, a := range rel.Assets {
		if a.Name == "SHA256SUMS" && a.State == "uploaded" {
			return latest, nil
		}
	}
	return "", errBuilding(latest)
}

// due — пора ли проверять: время последней проверки хранится, и перезапуски лишних запросов
// не добавляют.
func (c *Checker) due() bool {
	u := c.Store.Snapshot().UpdateSettings()
	if c.Off || u.Off {
		return false
	}
	age := c.now().Sub(u.CheckedAt)
	return age >= period || age < 0
}

// Run проверяет версии, пока жив ctx. Сборка без номера версии ничего не спрашивает.
func (c *Checker) Run(ctx context.Context) {
	if _, _, ok := parse(c.Current); !ok || c.Off {
		return
	}
	t := time.NewTimer(firstDelay)
	defer t.Stop()
	failed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		next := time.Hour
		if c.due() {
			err := c.Check(ctx)
			var building errBuilding
			if errors.As(err, &building) {
				err = nil // не сбой: спросим через час
			}
			if err != nil {
				next = retry
				if !failed && ctx.Err() == nil {
					c.logf("version check failed (next try in 6 h): %v", err)
				}
			}
			failed = err != nil
		}
		t.Reset(next)
	}
}
