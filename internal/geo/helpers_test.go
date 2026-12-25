package geo

import (
	"context"
	"errors"
)

// Download скачивает базы по своим ссылкам (пустая ссылка — пропустить).
func (s *Store) Download(ctx context.Context, siteURL, ipURL string, allowHTTP bool) error {
	var err error
	for _, f := range []struct{ kind, url, path string }{{"geosite", siteURL, s.sitePath()}, {"geoip", ipURL, s.ipPath()}} {
		if f.url == "" {
			continue
		}
		if e := s.fetch(ctx, f.url, f.path, allowHTTP); e != nil {
			err = errors.Join(err, e)
		} else {
			s.noteSource(f.kind, f.url)
			if f.kind == "geosite" {
				s.PruneIcons()
			}
		}
	}
	return err
}

func refresh(s *Store) error {
	_, err := s.Refresh(context.Background(), Request{AllowHTTP: true})
	return err
}
