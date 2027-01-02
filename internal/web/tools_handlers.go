package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"awg31/internal/auth"
	"awg31/internal/bgpfeed"
	"awg31/internal/conf"
	"awg31/internal/geo"
	"awg31/internal/notify"
	"awg31/internal/ros"
	"awg31/internal/store"
	"awg31/internal/subfetch"
	"awg31/internal/subsync"
	"awg31/internal/tunnel"
	"awg31/internal/version"
)

// Формат резервной копии: настройки (без логина и пароля администратора) и профили.
const backupFormat = "awg31-backup"

type backupFile struct {
	Format   string            `json:"format"`
	Version  string            `json:"version"`
	Created  time.Time         `json:"created"`
	State    store.State       `json:"state"`
	Profiles map[string]string `json:"profiles"`
}

func attachment(w http.ResponseWriter, name, ctype string) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
}

// handleExportRules отдаёт текст правил маршрутизации файлом.
func (s *Server) handleExportRules(w http.ResponseWriter, _ *http.Request, _ string) {
	attachment(w, "awg31-rules-"+time.Now().Format("20060102")+".txt", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(s.cfg.Store.Snapshot().PolicySettings().Rules))
}

// handleBackup отдаёт резервную копию: в ней закрытые ключи профилей, пароль роутера и токен уведомлений.
// В копии все закрытые ключи и пароли, которых API иначе не отдаёт, поэтому одной сессии мало:
// нужен пароль, как и для восстановления.
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request, _ string) {
	var body struct {
		Password       string `json:"password"`
		BackupPassword string `json:"backup_password"` // им шифруется файл
	}
	if !decode(w, r, &body, 4096) {
		return
	}
	if err := auth.ValidatePassword(body.BackupPassword); err != nil {
		writeErr(w, http.StatusBadRequest, "пароль копии: "+err.Error())
		return
	}
	if !s.confirmPassword(w, r, body.Password) {
		return
	}
	st := s.cfg.Store.Snapshot()
	st.User, st.PassHash, st.LoginSeen, st.Pause, st.RestoreID = "", "", nil, nil, ""
	st.ScheduleOff = time.Time{}
	b := backupFile{Format: backupFormat, Version: version.Version, Created: time.Now().UTC(), State: st, Profiles: map[string]string{}}
	// Неполная копия хуже отказа: о пропаже узнали бы только при восстановлении.
	names, err := s.cfg.Store.ListProfiles()
	for _, n := range names {
		if err == nil {
			b.Profiles[n], err = s.cfg.Store.ReadProfile(n)
		}
	}
	if err == nil {
		err = checkBackup(b, s.cfg.AllowHTTPSubs)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "копия не сделана: "+err.Error())
		return
	}
	sealed, err := sealBackup(b, body.BackupPassword)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	data, err := json.MarshalIndent(sealed, "", " ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(data) > maxBackup-4096 { // 4096 — пароли и обёртка запроса при восстановлении
		writeErr(w, http.StatusInternalServerError, fmt.Sprintf("копия не сделана: она больше %d МиБ, и восстановить её не получится. Удалите лишние профили", maxBackup>>20))
		return
	}
	s.cfg.Logf("backup downloaded (%d profiles)", len(b.Profiles))
	attachment(w, "awg31-backup-"+time.Now().Format("20060102-1504")+".json", "application/json")
	_, _ = w.Write(data)
}

// maxBackup — предел файла копии. Полный набор (store.MaxProfiles профилей по conf.MaxSize) с шифрованием
// помещается; копия прежней версии с большим числом крупных профилей получит понятный отказ.
const maxBackup = 8 << 20

// handleRestore восстанавливает копию: туннели опускаются, профили и настройки
// заменяются (логин и пароль администратора остаются текущими), затем поднимаются
// туннели, отмеченные в копии. Нужен текущий пароль.
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request, _ string) {
	var body struct {
		Password       string          `json:"password"`
		BackupPassword string          `json:"backup_password"` // для зашифрованной копии
		Backup         json.RawMessage `json:"backup"`
	}
	if !decode(w, r, &body, maxBackup) {
		return
	}
	if !s.confirmPassword(w, r, body.Password) {
		return
	}
	b, err := openBackup(body.Backup, body.BackupPassword)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := checkBackup(b, s.cfg.AllowHTTPSubs); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Начатое доводится до конца, даже если страницу закрыли: на полпути туннели уже опущены, а
	// часть профилей удалена. Ответу нужен свой срок: обычный короче.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 4*time.Minute)
	defer cancel()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	if !s.restoring.TryLock() {
		writeErr(w, http.StatusConflict, store.ErrBusy.Error())
		return
	}
	defer s.restoring.Unlock()
	if err := s.remember("restore", ""); err != nil {
		writeErr(w, http.StatusInternalServerError, "восстановление: копия нынешних настроек не сохранилась, ничего не изменено: "+err.Error())
		return
	}
	if err := s.restore(ctx, b); err != nil {
		writeErr(w, http.StatusInternalServerError, "восстановление: "+err.Error())
		return
	}
	s.cfg.Logf("backup restored: %d profiles from %s (v%s)", len(b.Profiles), b.Created.Format(time.RFC3339), b.Version)
	writeJSON(w, http.StatusOK, map[string]any{"profiles": len(b.Profiles), "version": b.Version})
}

// confirmPassword — повторная проверка пароля перед опасным действием.
func (s *Server) confirmPassword(w http.ResponseWriter, r *http.Request, password string) bool {
	return s.checkPassword(w, r, password, true, func(bool, time.Duration) {
		writeErr(w, http.StatusForbidden, "неверный пароль администратора")
	})
}

// checkBackup проверяет копию теми же правилами, что и ввод в интерфейсе: файл могли подменить.
func checkBackup(b backupFile, allowHTTP bool) error {
	if len(b.Profiles) > store.MaxBackupProfiles {
		return fmt.Errorf("в копии больше %d профилей", store.MaxBackupProfiles)
	}
	names := make([]string, 0, len(b.Profiles))
	for n, raw := range b.Profiles {
		if !store.ValidName(n) {
			return fmt.Errorf("недопустимое имя профиля «%s»", n)
		}
		if _, err := conf.Parse(raw); err != nil {
			return fmt.Errorf("профиль %s: %w", n, err)
		}
		names = append(names, n)
	}
	if err := store.ValidateGroups(b.State.Groups, names); err != nil {
		return err
	}
	if _, err := store.NormalizeDevices(b.State.Devices); err != nil {
		return err
	}
	if err := store.ValidateSchedule(b.State.Schedule); err != nil {
		return err
	}
	if n := b.State.Notify; n != nil {
		if err := notify.Validate(*n, false); err != nil {
			return fmt.Errorf("уведомления: %w", err)
		}
	}
	if p := b.State.Policy; p != nil {
		if errs := validatePolicy(*p, allowHTTP); len(errs) > 0 {
			return fmt.Errorf("маршрутизация: %s", errs[0])
		}
	}
	if r := b.State.Router; r != nil {
		if errs := ros.Validate(*r); len(errs) > 0 {
			return fmt.Errorf("роутер: %s", errs[0])
		}
	}
	if err := bgpfeed.Validate(b.State.BGPFeeds); err != nil {
		return fmt.Errorf("BGP-серверы: %w", err)
	}
	if f := b.State.Failover; f != nil {
		if err := f.Validate(); err != nil {
			return fmt.Errorf("резервирование: %w", err)
		}
	}
	for n, sub := range b.State.Subs {
		if !store.ValidName(n) {
			return fmt.Errorf("недопустимое имя профиля «%s»", n)
		}
		if _, err := subfetch.ValidateURL(sub.URL, allowHTTP); err != nil {
			return fmt.Errorf("подписка %s: %w", n, err)
		}
		if _, err := subfetch.NormalizePin(sub.PinSHA256); err != nil {
			return fmt.Errorf("подписка %s: %w", n, err)
		}
		if sub.IntervalMin != 0 && (sub.IntervalMin < subsync.MinInterval || sub.IntervalMin > subsync.MaxInterval) {
			return fmt.Errorf("подписка %s: интервал: 0 (выключено) или от 5 до 10080 минут", n)
		}
	}
	return nil
}

// restore меняет профили и настройки на набор из копии. Новый набор сначала записывается рядом: если
// не хватило места или туннель не остановился, остаются прежние профили, настройки и туннели.
func (s *Server) restore(ctx context.Context, b backupFile) error {
	staged, err := s.cfg.Store.Stage(b.Profiles)
	if err != nil {
		return err
	}
	// back поднимает прежние туннели: до замены на диске ничего не изменилось
	back := func(err error) error {
		staged.Discard()
		if s.cfg.Autostart != nil {
			s.cfg.Autostart(ctx)
		}
		return fmt.Errorf("%w; прежние профили и настройки не изменены", err)
	}
	ifs, err := s.cfg.Tunnels.Status(ctx)
	if err != nil {
		return back(err)
	}
	for _, i := range ifs {
		if err := s.cfg.Tunnels.Down(ctx, i.Name); err != nil && !errors.Is(err, tunnel.ErrNotUp) {
			return back(fmt.Errorf("туннель %s не остановился: %w", i.Name, err))
		}
	}
	// настройки целиком, кроме входа администратора
	if err := staged.Commit(func(st *store.State) error {
		user, hash, seen, pause, here := st.User, st.PassHash, st.LoginSeen, st.Pause, *st
		*st = b.State
		st.User, st.PassHash, st.LoginSeen, st.Pause = user, hash, seen, pause
		st.IdleMin = here.IdleMin
		st.Access = here.Access // в копии адреса другой сети: с ними консоль закрылась бы от всех
		st.AdoptInstall(here)
		if st.Policy != nil { // копия могла быть снята до 0.9.18: теги без имени источника
			st.Policy.Rules = geo.NameTags(st.Policy.Rules, st.Policy.GeoSiteURL, st.Policy.GeoIPURL)
		}
		if st.Subs == nil {
			st.Subs = map[string]store.Sub{}
		}
		if st.Up == nil {
			st.Up = map[string]bool{}
		}
		return nil
	}); err != nil {
		return back(err)
	}
	if s.cfg.Policy != nil {
		_ = s.cfg.Policy.Reload()
	}
	if s.cfg.Router != nil {
		s.cfg.Router.Wake()
	}
	// 4. туннели из копии — вверх (как при запуске контейнера)
	if s.cfg.Autostart != nil {
		s.cfg.Autostart(ctx)
	}
	return nil
}
