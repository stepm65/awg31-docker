package geo

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// ErrNoIcon — у сайта нет пригодного значка (или сервер списков его не отдал).
var ErrNoIcon = errors.New("значка нет")

const (
	maxIconSize   = 256 << 10
	iconRetryAt   = 24 * time.Hour // как часто повторять поиск значка, которого не нашли
	iconFetchSlot = 4              // сколько значков качается одновременно
)

var (
	iconSem    = make(chan struct{}, iconFetchSlot)
	iconSiteRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(\.[a-z0-9-]+)+$`)
)

// IconBase выводит адрес сервера списков из ссылки на geosite.dat: у IPList она вида
// https://host/?format=geosite&data=domains, и значки лежат там же, в /favicon?site=<сайт>.
// Для любой другой ссылки (Loyalsoldier и т. п.) значков нет, и возвращается пустая строка.
func IconBase(geositeURL string, allowHTTP bool) string {
	u, err := url.Parse(strings.TrimSpace(geositeURL))
	if err != nil || ValidURL(geositeURL, allowHTTP) != nil || (u.Path != "" && u.Path != "/") || u.Query().Get("format") != "geosite" {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/"
}

// IconSite говорит, похож ли тег на имя сайта (telegram.org), а не на группу (messengers).
func IconSite(tag string) bool { return len(tag) <= 64 && iconSiteRe.MatchString(tag) }

// Icon возвращает значок сайта с сервера списков и его тип. Значки кешируются на диске (см.
// iconcache.go); найденное хранится постоянно, ненайденное перепроверяется раз в сутки. Скачивается
// не больше четырёх значков одновременно, размер ограничен, принимаются только растровые картинки
// (png, jpeg, gif, webp, ico): страница-заглушка или svg вместо значка отбрасывается.
func (s *Store) Icon(ctx context.Context, base, site string, allowHTTP bool) ([]byte, string, error) {
	if !IconSite(site) {
		return nil, "", ErrNoIcon
	}
	if data, at, ok := s.cachedIcon(site); ok {
		if ct := iconType(data); ct != "" {
			return data, ct, nil
		}
		if len(data) == 0 && time.Since(at) < iconRetryAt {
			return nil, "", ErrNoIcon
		}
	}
	if err := ValidURL(base, allowHTTP); err != nil {
		return nil, "", err
	}
	select {
	case iconSem <- struct{}{}:
		defer func() { <-iconSem }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	data, err := s.fetchIcon(ctx, strings.TrimRight(base, "/")+"/favicon?site="+url.QueryEscape(site))
	if err != nil && !errors.Is(err, ErrNoIcon) {
		return nil, "", err // сбой сети: ничего не запоминаем, в следующий раз попробуем снова
	}
	s.iconMu.Lock()
	defer s.iconMu.Unlock()
	// Не записалось (нет места) — не беда: картинка отдаётся, в следующий раз скачается снова.
	if c, cerr := s.openIcons(); cerr == nil {
		_ = c.put(site, data, time.Now())
	}
	if err != nil {
		return nil, "", ErrNoIcon
	}
	return data, iconType(data), nil
}

func (s *Store) cachedIcon(site string) ([]byte, time.Time, bool) {
	s.iconMu.Lock()
	defer s.iconMu.Unlock()
	c, err := s.openIcons()
	if err != nil {
		return nil, time.Time{}, false
	}
	return c.get(site)
}

func (s *Store) fetchIcon(ctx context.Context, rawURL string) ([]byte, error) {
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNoIcon
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ответ %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIconSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxIconSize || iconType(data) == "" {
		return nil, ErrNoIcon
	}
	return data, nil
}

// iconType определяет тип картинки по содержимому, а не по заголовку сервера: у сервера
// списков встречаются страницы вместо значков. Пустая строка — не картинка или заглушка 1×1.
func iconType(data []byte) string {
	if len(data) < 24 {
		return ""
	}
	ct := http.DetectContentType(data)
	switch ct {
	case "image/png":
		if binary.BigEndian.Uint32(data[16:20]) <= 1 && binary.BigEndian.Uint32(data[20:24]) <= 1 {
			return "" // прозрачный пиксель вместо значка
		}
	case "image/jpeg", "image/gif", "image/webp", "image/x-icon", "image/vnd.microsoft.icon":
	default:
		return ""
	}
	return ct
}
