// Package store хранит состояние приложения и профили туннелей на диске.
//
// Все файлы создаются с правами 0600, каталоги — 0700, запись атомарная
// (временный файл + fsync + rename), поэтому обрыв питания роутера не оставляет
// наполовину записанный конфиг.
package store

import (
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"awg31/internal/conf"
)

// ErrNotFound — профиль не найден.
var ErrNotFound = errors.New("профиль не найден")

// MaxNameLen — ограничение Linux на имя интерфейса (IFNAMSIZ-1); awg-quick берёт имя из файла.
const MaxNameLen = 15

var reName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`)

// ValidName проверяет имя профиля (оно же имя интерфейса).
func ValidName(name string) bool { return reName.MatchString(name) }

// Sub — настройки подписки профиля. Токен наружу не отдаётся.
type Sub struct {
	URL         string    `json:"url"`
	Token       string    `json:"token,omitempty"`
	PinSHA256   string    `json:"pin_sha256,omitempty"`
	InsecureTLS bool      `json:"insecure_tls,omitempty"`
	IntervalMin int       `json:"interval_min"`
	ETag        string    `json:"etag,omitempty"`
	LastSync    time.Time `json:"last_sync,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
	// LastNotice — замечание после успешной синхронизации (например, что из
	// конфига удалены хуки). Не ошибка.
	LastNotice string `json:"last_notice,omitempty"`
	// Usage — трафик, лимит и срок из заголовка Subscription-Userinfo последнего ответа
	// сервера подписки (панель 1.3+); nil — сервер их не присылает.
	Usage *SubUsage `json:"usage,omitempty"`
	// WarnTraffic и WarnExpire — о чём уже предупредили: 1 — скоро кончится, 2 — кончилось.
	WarnTraffic int `json:"warn_traffic,omitempty"`
	WarnExpire  int `json:"warn_expire,omitempty"`
}

// SubUsage — сведения подписки для карточки на «Обзоре»: трафик за период, лимит
// (0 — без лимита), срок окончания (Unix, 0 — бессрочно) и когда они получены.
type SubUsage struct {
	Upload   int64     `json:"upload"`
	Download int64     `json:"download"`
	Total    int64     `json:"total"`
	Expire   int64     `json:"expire"`
	Title    string    `json:"title,omitempty"`
	At       time.Time `json:"at"`
}

// Режимы резервирования туннелей.
const (
	FailoverOff     = "off"     // переключение только вручную
	FailoverStandby = "standby" // все туннели из списка подняты, основной меняется мгновенно
	FailoverSwitch  = "switch"  // поднят только основной, при сбое поднимается следующий
)

// Failover — настройки резервирования (этап 2: Multi-Tunnel + failover).
type Failover struct {
	Mode            string `json:"mode"`              // off | standby | switch
	Trigger         string `json:"trigger"`           // handshake | probe | hybrid
	IntervalSec     int    `json:"interval_sec"`      // период проверки
	Threshold       int    `json:"threshold"`         // столько неудач подряд — туннель неисправен
	CooldownSec     int    `json:"cooldown_sec"`      // пауза для неисправного туннеля
	HandshakeMaxAge int    `json:"handshake_max_age"` // рукопожатие старше — неудача
	GraceSec        int    `json:"grace_sec"`         // столько секунд после подъёма ждём первого рукопожатия
	ProbeTarget     string `json:"probe_target"`      // IP:порт (до 4 через запятую) для TCP-пробы через туннель; хватает ответа любого
	Failback        bool   `json:"failback"`          // возвращаться к более приоритетному туннелю
}

// DefaultFailover — значения по умолчанию (как в a-amneziawg-mikrotik).
func DefaultFailover() Failover {
	return Failover{Mode: FailoverOff, Trigger: "hybrid", IntervalSec: 15, Threshold: 3, CooldownSec: 180,
		HandshakeMaxAge: 190, GraceSec: 35, ProbeTarget: "1.1.1.1:443, 8.8.8.8:443"}
}

// Validate проверяет настройки резервирования.
func (f Failover) Validate() error {
	switch f.Mode {
	case FailoverOff, FailoverStandby, FailoverSwitch:
	default:
		return fmt.Errorf("режим: off, standby или switch")
	}
	switch f.Trigger {
	case "handshake", "probe", "hybrid":
	default:
		return fmt.Errorf("признак сбоя: handshake, probe или hybrid")
	}
	switch {
	case f.IntervalSec < 5 || f.IntervalSec > 3600:
		return fmt.Errorf("период проверки: 5–3600 секунд")
	case f.Threshold < 1 || f.Threshold > 20:
		return fmt.Errorf("порог неудач: 1–20")
	case f.CooldownSec < 0 || f.CooldownSec > 86400:
		return fmt.Errorf("пауза: 0–86400 секунд")
	case f.HandshakeMaxAge < 130 || f.HandshakeMaxAge > 3600:
		// рукопожатие обновляется раз в ~2 минуты, меньший порог даёт ложные сбои
		return fmt.Errorf("максимальный возраст рукопожатия: 130–3600 секунд")
	case f.GraceSec < 5 || f.GraceSec > 600:
		return fmt.Errorf("ожидание первого рукопожатия: 5–600 секунд")
	}
	if f.Trigger != "handshake" {
		if err := ValidProbeTarget(f.ProbeTarget); err != nil {
			return err
		}
	}
	return nil
}

// MaxProbeTargets — сколько адресов можно указать для пробы.
const MaxProbeTargets = 4

// ProbeTargets разбирает список целей пробы («1.1.1.1:443, 8.8.8.8:443»; разделитель — запятая
// или пробел) без повторов. Ошибка — в списке нет адресов или он некорректен.
func ProbeTargets(t string) ([]string, error) {
	fields := strings.FieldsFunc(t, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' })
	var out []string
	seen := map[netip.AddrPort]bool{}
	for _, f := range fields {
		ap, err := netip.ParseAddrPort(f)
		if err != nil || ap.Port() == 0 || ap.Addr().IsUnspecified() {
			return nil, fmt.Errorf("цель пробы %q: IP-адрес и порт, например 1.1.1.1:443", f)
		}
		if seen[ap] {
			continue
		}
		seen[ap] = true
		out = append(out, ap.String())
	}
	switch {
	case len(out) == 0:
		return nil, fmt.Errorf("цель пробы: IP-адрес и порт, например 1.1.1.1:443")
	case len(out) > MaxProbeTargets:
		return nil, fmt.Errorf("целей пробы не больше %d", MaxProbeTargets)
	}
	return out, nil
}

// ValidProbeTarget проверяет список целей пробы: только IP:порт (имя хоста не допускается —
// его пришлось бы разрешать через неисправный туннель).
func ValidProbeTarget(t string) error {
	_, err := ProbeTargets(t)
	return err
}

// Policy — маршрутизация по правилам и DNS (этап 3). Проверяется пакетом policy.
type Policy struct {
	Enabled bool `json:"enabled"`
	// Scenario — выбор «Что идёт через VPN»: pick, ru, all, white; пусто — не выбирали. Правила и
	// действие по умолчанию записаны отдельно, а здесь — нужно ли роутеру отдавать весь трафик.
	Scenario      string `json:"scenario,omitempty"`
	DefaultAction string `json:"default_action"` // proxy | direct
	Rules         string `json:"rules"`
	ProxyDNS      string `json:"proxy_dns"`  // через VPN: IP[:порт] или https://…/dns-query, через запятую
	DirectDNS     string `json:"direct_dns"` // мимо VPN; ещё tls://хост и отпечаток: …#sha256=…
	// Hosts — статические записи: имя и его адреса, без запросов к DNS.
	Hosts []DNSHost `json:"dns_hosts,omitempty"`
	// LocalNames — домашние имена через запятую («lan, home.arpa»): их знает роутер.
	LocalNames string `json:"dns_local,omitempty"`
	// ResolveOff — контейнер не узнаёт сам адреса доменов из правил (по умолчанию узнаёт).
	ResolveOff     bool   `json:"dns_resolve_off,omitempty"`
	GeoSiteURL     string `json:"geosite_url"`
	GeoIPURL       string `json:"geoip_url"`
	GeoUpdateHours int    `json:"geo_update_hours"` // 0 — обновлять только вручную
	// GeoKeepFull — хранить базы целиком; по умолчанию на диск попадают только
	// категории из правил (флеш-память роутеров, см. geo/compact.go).
	GeoKeepFull bool `json:"geo_keep_full,omitempty"`
	// GeoExtra — дополнительные наборы geodata: в правилах geosite:тег:категория.
	GeoExtra []GeoExtra `json:"geo_extra,omitempty"`
}

// Scenarios — допустимые значения Policy.Scenario.
var Scenarios = []string{"", "pick", "ru", "all", "white"}

// WholeLAN — выбран сценарий, при котором роутер отдаёт контейнеру весь трафик сети.
func (p Policy) WholeLAN() bool { return p.Scenario != "" && p.Scenario != "pick" }

// DNSHost — статическая запись DNS (проверяется пакетом dns).
type DNSHost struct {
	Name string `json:"name"`
	IPs  string `json:"ips"` // через запятую
}

// GeoExtra — дополнительный набор geodata (проверяется пакетом geo).
type GeoExtra struct {
	Tag  string `json:"tag"`
	URL  string `json:"url"`
	Kind string `json:"kind"` // geosite | geoip
}

// DefaultPolicy — значения по умолчанию (как в a-amneziawg-mikrotik).
func DefaultPolicy() Policy {
	return Policy{DefaultAction: "proxy", ProxyDNS: "1.1.1.1, 8.8.8.8", DirectDNS: "77.88.8.8, 1.1.1.1",
		GeoSiteURL:     "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat",
		GeoIPURL:       "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat",
		GeoUpdateHours: 24}
}

// newPolicy — настройки новой установки: DNS сразу шифрованный. DefaultPolicy остаётся прежней: по
// ней живут установки, где эти настройки ни разу не сохраняли, и обновление их не меняет.
func newPolicy() *Policy {
	p := DefaultPolicy()
	p.ProxyDNS = "https://cloudflare-dns.com/dns-query, https://dns.quad9.net/dns-query"
	p.DirectDNS = "https://common.dot.dns.yandex.net/dns-query"
	return &p
}

// PolicySettings возвращает действующие настройки политики.
func (s State) PolicySettings() Policy {
	if s.Policy == nil {
		return DefaultPolicy()
	}
	return *s.Policy
}

// BGPFeed — внешний BGP-сервер, от которого контейнер получает списки сетей (пакет bgpfeed).
type BGPFeed struct {
	ID       string `json:"id"`   // имя в правилах: geoip:bgp:<id>:<список>
	Name     string `json:"name"` // подпись
	Addr     string `json:"addr"` // IPv4 или IPv4:порт
	RemoteAS uint32 `json:"remote_as"`
	LocalAS  uint32 `json:"local_as"`
	RouterID string `json:"router_id,omitempty"` // случайный, свой у каждой установки
	Via      string `json:"via"`                 // vpn | direct | auto (сначала VPN)
	Pass     string `json:"pass,omitempty"`      // TCP MD5; никогда не отдаётся через API
	Limit    int    `json:"limit"`               // предел сетей
	Off      bool   `json:"off,omitempty"`
}

// Режимы интеграции с RouterOS.
const (
	RouterOff         = "off"
	RouterAddressList = "address_list" // сети PROXY и выученные адреса — в address-list роутера
	RouterBGP         = "bgp"          // сети PROXY — маршрутами по BGP
)

// Router — интеграция с RouterOS 7 через REST API (этап 4).
type Router struct {
	Mode        string `json:"mode"`
	URL         string `json:"url"`
	User        string `json:"user"`
	Pass        string `json:"pass,omitempty"` // никогда не отдаётся через API
	PinSHA256   string `json:"pin_sha256,omitempty"`
	Insecure    bool   `json:"insecure,omitempty"`
	AddressList string `json:"address_list"`
	SyncDNS     bool   `json:"sync_dns"`               // static FWD на контейнер для доменных правил
	ForwardTo   string `json:"forward_to,omitempty"`   // IP контейнера для FWD и BGP (пусто — сам)
	StaticLimit int    `json:"static_limit"`           // предел сетей из правил и geoip
	DynamicMin  int    `json:"dynamic_minutes"`        // срок выученных адресов в address-list
	DomainLimit int    `json:"domain_limit"`           // предел имён для FWD
	BGPLocalAS  uint32 `json:"bgp_local_as,omitempty"` // AS контейнера
	BGPRemoteAS uint32 `json:"bgp_remote_as,omitempty"`
	BGPPeer     string `json:"bgp_peer,omitempty"` // IP роутера (пусто — шлюз LAN)
}

// DefaultRouter — значения по умолчанию.
func DefaultRouter() Router {
	return Router{Mode: RouterOff, URL: "https://192.168.253.1", User: "awg31", AddressList: "awg31",
		StaticLimit: 20000, DynamicMin: 60, DomainLimit: 1000, BGPLocalAS: 65031, BGPRemoteAS: 65030}
}

// RouterSettings возвращает действующие настройки интеграции.
func (s State) RouterSettings() Router {
	if s.Router == nil {
		r := DefaultRouter()
		r.AddressList = s.installList()
		return r
	}
	return *s.Router
}

// Notify — уведомления о событиях (исходящий HTTP POST; входящих команд нет).
// Проверяется пакетом notify. Token и URL — секреты: наружу через API не отдаются.
type Notify struct {
	Enabled bool     `json:"enabled"`
	Kind    string   `json:"kind"`              // telegram | json | text
	Token   string   `json:"token,omitempty"`   // telegram: токен бота
	ChatID  string   `json:"chat_id,omitempty"` // telegram: чат, группа или @канал
	URL     string   `json:"url,omitempty"`     // json, text: адрес приёма (в нём бывает токен)
	Name    string   `json:"name,omitempty"`    // подпись в начале сообщения (имя роутера)
	Lang    string   `json:"lang,omitempty"`    // ru | en
	Mute    []string `json:"mute,omitempty"`    // типы событий, о которых не сообщать
}

// DefaultNotify — значения по умолчанию: выключено.
func DefaultNotify() Notify { return Notify{Kind: "telegram", Lang: "ru"} }

// NotifySettings возвращает действующие настройки уведомлений.
func (s State) NotifySettings() Notify {
	if s.Notify == nil {
		return DefaultNotify()
	}
	n := *s.Notify
	n.Mute = append([]string(nil), n.Mute...)
	return n
}

// UpdateState — проверка новых версий: настройка и последний ответ.
type UpdateState struct {
	Off       bool      `json:"off,omitempty"`
	Latest    string    `json:"latest,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
	Notified  string    `json:"notified,omitempty"` // версия, о которой уже сообщили
}

// UpdateSettings возвращает состояние проверки версий (по умолчанию включена).
func (s State) UpdateSettings() UpdateState {
	if s.Update == nil {
		return UpdateState{}
	}
	return *s.Update
}

// State — содержимое state.json.
type State struct {
	RestoreID string `json:"restore_id,omitempty"` // метка последнего восстановления (replace.go)

	User     string          `json:"user,omitempty"`
	PassHash string          `json:"pass_hash,omitempty"`
	Subs     map[string]Sub  `json:"subs,omitempty"`
	Up       map[string]bool `json:"up,omitempty"` // какие туннели поднимать при старте

	// Failover — настройки резервирования; nil — значения по умолчанию.
	Failover *Failover `json:"failover,omitempty"`
	// Priority — порядок туннелей для резервирования (первый — самый
	// приоритетный). Пусто — все профили по имени.
	Priority []string `json:"priority,omitempty"`
	// Primary — основной туннель, выбранный вручную или последним переключением.
	Primary string `json:"primary,omitempty"`
	// Policy — маршрутизация по правилам и DNS; nil — значения по умолчанию.
	Policy *Policy `json:"policy,omitempty"`
	// Router — интеграция с RouterOS; nil — выключена.
	Router *Router `json:"router,omitempty"`
	// Groups — группы туннелей (балансировка и резерв по порядку).
	Groups []Group `json:"groups,omitempty"`
	// Devices — справочник устройств LAN (правила по устройствам, мониторинг).
	Devices []Device `json:"devices,omitempty"`
	// Notify — уведомления о событиях; nil — выключены.
	Notify *Notify `json:"notify,omitempty"`
	// Update — проверка новых версий; nil — включена, ещё не проверялось.
	Update *UpdateState `json:"update,omitempty"`
	// Inbound — профили, из туннелей которых разрешены новые соединения к домашней сети и консоли.
	Inbound map[string]bool `json:"inbound,omitempty"`
	// InboundCon — открыта ли из туннеля консоль контейнера. Нет записи — как у доступа к дому: до 0.12
	// это была одна настройка, и у тех, кто ею пользуется, вход не должен пропасть.
	InboundCon map[string]bool `json:"inbound_console,omitempty"`
	// InboundNet — профили, которым вместе с доступом к дому открыт и выход в интернет через него.
	InboundNet map[string]bool `json:"inbound_net,omitempty"`
	// BGPFeeds — внешние BGP-серверы со списками сетей.
	BGPFeeds []BGPFeed `json:"bgp_feeds,omitempty"`
	// Pause — VPN на паузе; nil — нет.
	Pause *Pause `json:"pause,omitempty"`
	// Schedule — расписание сценариев (schedule.go). ScheduleOff — до какого времени оно не действует:
	// человек сам выбрал другое, и до конца текущей строки остаётся его выбор.
	Schedule    []Slot    `json:"schedule,omitempty"`
	ScheduleOff time.Time `json:"schedule_off,omitzero"`
	// LoginSeen — адреса, с которых уже входили в консоль (последний — первым).
	LoginSeen []string `json:"login_seen,omitempty"`
	// InstallList — список адресов из последней установки, если он не обычный (install.go).
	InstallList string `json:"install_list,omitempty"`
	// NoUndo — после установки через меню роутер не выключает правила сам, если ему не ответили.
	NoUndo bool `json:"no_undo,omitempty"`
	// VPNDown — что делать с трафиком из правил, пока VPN не работает; nil — блокировать.
	VPNDown *VPNDown `json:"vpn_down,omitempty"`
	// DevSeq — наибольший выданный номер устройства: номер удалённого не достаётся новому.
	DevSeq int `json:"dev_seq,omitempty"`
	// Access — с каких адресов открывается консоль; nil — с любых.
	Access *Access `json:"access,omitempty"`
	// IdleMin — через сколько минут без действий выходить из консоли; 0 — только по сроку входа.
	IdleMin int `json:"idle_min,omitempty"`
}

// IdleChoices — что можно выбрать в IdleMin.
var IdleChoices = []int{0, 15, 60}

// Pause — трафик клиентов временно идёт мимо VPN. Until — до какого времени; нулевое — пока не включат.
type Pause struct {
	Until time.Time `json:"until"`
}

// FailoverSettings возвращает действующие настройки резервирования.
func (s State) FailoverSettings() Failover {
	if s.Failover == nil {
		return DefaultFailover()
	}
	return *s.Failover
}

// Configured сообщает, задан ли пароль администратора.
func (s State) Configured() bool { return s.User != "" && s.PassHash != "" }

func (s State) clone() State {
	c := State{RestoreID: s.RestoreID, User: s.User, PassHash: s.PassHash, Subs: map[string]Sub{}, Up: map[string]bool{},
		Priority: append([]string(nil), s.Priority...), Primary: s.Primary, Groups: cloneGroups(s.Groups),
		Devices: append([]Device(nil), s.Devices...), BGPFeeds: append([]BGPFeed(nil), s.BGPFeeds...),
		LoginSeen: append([]string(nil), s.LoginSeen...), Schedule: append([]Slot(nil), s.Schedule...), ScheduleOff: s.ScheduleOff,
		InstallList: s.InstallList, NoUndo: s.NoUndo, VPNDown: s.VPNDown, DevSeq: s.DevSeq, Access: s.Access, IdleMin: s.IdleMin}
	if s.Failover != nil {
		f := *s.Failover
		c.Failover = &f
	}
	if s.Policy != nil {
		p := *s.Policy
		p.GeoExtra = append([]GeoExtra(nil), p.GeoExtra...)
		p.Hosts = append([]DNSHost(nil), p.Hosts...)
		c.Policy = &p
	}
	if s.Router != nil {
		r := *s.Router
		c.Router = &r
	}
	if s.Notify != nil {
		n := *s.Notify
		n.Mute = append([]string(nil), n.Mute...)
		c.Notify = &n
	}
	if s.Pause != nil {
		p := *s.Pause
		c.Pause = &p
	}
	if s.Update != nil {
		u := *s.Update
		c.Update = &u
	}
	for k, v := range s.Subs {
		c.Subs[k] = v
	}
	for k, v := range s.Up {
		c.Up[k] = v
	}
	if len(s.Inbound) > 0 {
		c.Inbound = maps.Clone(s.Inbound)
	}
	if len(s.InboundCon) > 0 {
		c.InboundCon = maps.Clone(s.InboundCon)
	}
	if len(s.InboundNet) > 0 {
		c.InboundNet = maps.Clone(s.InboundNet)
	}
	return c
}

// Store — хранилище в каталоге dir.
type Store struct {
	dir  string
	mu   sync.RWMutex
	st   State
	aead cipher.AEAD // ключ секретов (secrets.go), читается лениво
	// profMu — каталог профилей: при восстановлении копии он меняется целиком
	profMu  sync.RWMutex
	staging sync.Mutex // готовится замена всех профилей (replace.go)
	lost    []string   // секреты, которые не удалось расшифровать при открытии
}

// Open открывает (и при необходимости создаёт) хранилище.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "profiles"), 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, st: State{Subs: map[string]Sub{}, Up: map[string]bool{}}}
	raw, err := os.ReadFile(s.statePath())
	switch {
	case err == nil:
		if err := json.Unmarshal(raw, &s.st); err != nil {
			return nil, fmt.Errorf("state.json повреждён: %w", err)
		}
		if s.st.Subs == nil {
			s.st.Subs = map[string]Sub{}
		}
		if s.st.Up == nil {
			s.st.Up = map[string]bool{}
		}
		var migrate bool
		s.lost, migrate = s.unsealState(&s.st)
		if migrate && len(s.lost) == 0 {
			// открытые секреты от прежней версии: переписываем файл с шифрованием
			_ = s.Update(func(*State) error { return nil })
		}
	case errors.Is(err, os.ErrNotExist):
		s.st.Policy = newPolicy()
	default:
		return nil, err
	}
	if err := recoverProfiles(dir, s.st.RestoreID); err != nil {
		return nil, fmt.Errorf("профили после прерванного восстановления: %w", err)
	}
	return s, nil
}

func (s *Store) statePath() string { return filepath.Join(s.dir, "state.json") }

// Dir возвращает корневой каталог данных.
func (s *Store) Dir() string { return s.dir }

// Snapshot возвращает копию состояния.
func (s *Store) Snapshot() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.st.clone()
}

// Update применяет fn к копии состояния и сохраняет результат. При ошибке fn
// или записи состояние не меняется.
func (s *Store) Update(fn func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.st.clone()
	if err := fn(&next); err != nil {
		return err
	}
	disk := next.clone()
	if err := s.sealState(&disk); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(s.statePath(), raw); err != nil {
		return err
	}
	s.st = next
	return nil
}

func (s *Store) profilePath(name string) string {
	return filepath.Join(s.dir, "profiles", name+".conf")
}

// ListProfiles возвращает имена профилей по алфавиту.
func (s *Store) ListProfiles() ([]string, error) {
	s.profMu.RLock()
	defer s.profMu.RUnlock()
	return s.listProfiles()
}

func (s *Store) listProfiles() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "profiles"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".conf")
		if ok && e.Type().IsRegular() && ValidName(n) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names, nil
}

// ReadProfile возвращает текст профиля.
func (s *Store) ReadProfile(name string) (string, error) {
	if !ValidName(name) {
		return "", fmt.Errorf("недопустимое имя профиля (разрешено [a-zA-Z0-9_-], до %d символов)", MaxNameLen)
	}
	s.profMu.RLock()
	defer s.profMu.RUnlock()
	return s.readProfile(name)
}

func (s *Store) readProfile(name string) (string, error) {
	raw, err := os.ReadFile(s.profilePath(name))
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotFound
	}
	return string(raw), err
}

// WriteProfile проверяет конфиг и атомарно сохраняет его.
func (s *Store) WriteProfile(name, content string) error {
	if !ValidName(name) {
		return fmt.Errorf("недопустимое имя профиля (разрешено [a-zA-Z0-9_-], до %d символов)", MaxNameLen)
	}
	if _, err := conf.Parse(content); err != nil {
		return err
	}
	if _, ok := s.Snapshot().Group(name); ok {
		return fmt.Errorf("имя «%s» занято группой туннелей", name)
	}
	s.profMu.Lock()
	defer s.profMu.Unlock()
	if _, err := os.Stat(s.profilePath(name)); errors.Is(err, os.ErrNotExist) {
		if names, err := s.listProfiles(); err != nil {
			return err
		} else if len(names) >= MaxProfiles {
			return fmt.Errorf("профилей уже %d, больше завести нельзя", len(names))
		}
	}
	return writeFileAtomic(s.profilePath(name), []byte(content))
}

// DeleteProfile удаляет профиль и связанные с ним записи состояния.
func (s *Store) DeleteProfile(name string) error {
	if !ValidName(name) {
		return fmt.Errorf("недопустимое имя профиля")
	}
	s.profMu.Lock()
	defer s.profMu.Unlock()
	if err := os.Remove(s.profilePath(name)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	return s.Update(func(st *State) error {
		delete(st.Subs, name)
		delete(st.Up, name)
		delete(st.Inbound, name)
		delete(st.InboundNet, name)
		delete(st.InboundCon, name)
		kept := st.Priority[:0]
		for _, n := range st.Priority {
			if n != name {
				kept = append(kept, n)
			}
		}
		st.Priority = kept
		if st.Primary == name {
			st.Primary = ""
		}
		for i := range st.Groups {
			kept := st.Groups[i].Members[:0:0]
			for _, m := range st.Groups[i].Members {
				if m.Name != name {
					kept = append(kept, m)
				}
			}
			st.Groups[i].Members = kept
		}
		return nil
	})
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// InboundConsole — из туннеля name открыта консоль контейнера.
func (s State) InboundConsole(name string) bool {
	if v, ok := s.InboundCon[name]; ok {
		return v
	}
	return s.Inbound[name]
}
