package store

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Пределы справочника устройств.
const (
	MaxDevices       = 256
	MaxDeviceNameLen = 40
)

// Типы устройств: только для значка в интерфейсе.
var DeviceKinds = []string{"pc", "laptop", "phone", "tablet", "tv", "console", "speaker", "nas", "printer", "camera", "router", "wifi", "iot", "other"}

var reDeviceID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Device — устройство LAN: на него ссылаются правила (src=@id) и мониторинг.
// Addr — один IP или сеть (для группы адресов).
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Addr string `json:"addr"`
	Kind string `json:"kind,omitempty"`
	// Mode — куда идёт весь трафик устройства: "" — как у всех, "vpn", "vpn@туннель", "direct".
	Mode string `json:"mode,omitempty"`
	// Until — до какого времени действует режим (нулевое — постоянно), Back — что будет потом.
	Until time.Time `json:"until,omitzero"`
	Back  string    `json:"back,omitempty"`
}

// Режимы устройства.
const (
	DeviceVPN    = "vpn"
	DeviceDirect = "direct"
)

// ModeTunnel — туннель или группа из режима "vpn@имя".
func (d Device) ModeTunnel() string {
	t, _ := strings.CutPrefix(d.Mode, DeviceVPN+"@")
	if t == d.Mode {
		return ""
	}
	return t
}

func validMode(m string) bool {
	t, named := strings.CutPrefix(m, DeviceVPN+"@")
	return m == "" || m == DeviceVPN || m == DeviceDirect || (named && ValidName(t))
}

// Prefix возвращает адрес устройства как сеть (одиночный IP — /32 или /128).
func (d Device) Prefix() (netip.Prefix, bool) {
	s := strings.TrimSpace(d.Addr)
	if p, err := netip.ParsePrefix(s); err == nil && p.Bits() > 0 {
		return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()).Masked(), true
	}
	if a, err := netip.ParseAddr(s); err == nil && !a.Is4In6() && !a.IsUnspecified() {
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	return netip.Prefix{}, false
}

// ValidDeviceID проверяет идентификатор устройства.
func ValidDeviceID(id string) bool { return reDeviceID.MatchString(id) }

// lastDevice — наибольший номер, который когда-либо был у устройства: по счётчику, справочнику и исключениям.
func (s State) lastDevice() int {
	last := s.DevSeq
	see := func(id string) {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "d")); err == nil && id == "d"+strconv.Itoa(n) && n < 1<<30 {
			last = max(last, n)
		}
	}
	for _, d := range s.Devices {
		see(d.ID)
	}
	if s.VPNDown != nil {
		for _, id := range s.VPNDown.Except {
			see(id)
		}
	}
	return last
}

// NumberDevices выдаёт новым устройствам (без номера) номера, которых ещё ни у кого не было: по номеру
// устройство помнят правила и исключения.
func (s State) NumberDevices(in []Device) []Device {
	out := slices.Clone(in)
	next := State{DevSeq: s.lastDevice(), Devices: in}.lastDevice()
	for i := range out {
		if strings.TrimSpace(out[i].ID) == "" {
			next++
			out[i].ID = "d" + strconv.Itoa(next)
		}
	}
	return out
}

// SetDevices заменяет справочник. Исключения удалённых устройств уходят вместе с ними.
func (s *State) SetDevices(devs []Device) {
	s.DevSeq = max(s.lastDevice(), State{Devices: devs}.lastDevice())
	s.Devices = devs
	if s.VPNDown == nil {
		return
	}
	d := VPNDown{Direct: s.VPNDown.Direct}
	for _, id := range s.VPNDown.Except {
		if _, ok := s.DeviceByID(id); ok {
			d.Except = append(d.Except, id)
		}
	}
	s.VPNDown = &d
}

// NormalizeDevices выдаёт пустым идентификаторам свободные d1, d2, …, чистит имена и
// типы и проверяет список целиком.
func NormalizeDevices(in []Device) ([]Device, error) {
	if len(in) > MaxDevices {
		return nil, fmt.Errorf("устройств не больше %d", MaxDevices)
	}
	out := make([]Device, len(in))
	used := map[string]bool{}
	for i, d := range in {
		d.ID = strings.ToLower(strings.TrimSpace(d.ID))
		d.Name = strings.Join(strings.Fields(d.Name), " ")
		d.Addr = strings.TrimSpace(d.Addr)
		d.Mode = strings.TrimSpace(d.Mode)
		if d.Until.IsZero() || d.Mode == d.Back {
			d.Until, d.Back = time.Time{}, ""
		}
		if d.Kind == "" {
			d.Kind = "other"
		}
		out[i] = d
		if d.ID != "" {
			used[d.ID] = true
		}
	}
	next := 1
	for i := range out {
		if out[i].ID != "" {
			continue
		}
		for used[fmt.Sprintf("d%d", next)] {
			next++
		}
		out[i].ID = fmt.Sprintf("d%d", next)
		used[out[i].ID] = true
	}
	ids, addrs := map[string]bool{}, map[netip.Prefix]string{}
	kinds := map[string]bool{}
	for _, k := range DeviceKinds {
		kinds[k] = true
	}
	for _, d := range out {
		label := d.Name
		if label == "" {
			label = d.Addr
		}
		switch {
		case !ValidDeviceID(d.ID):
			return nil, fmt.Errorf("устройство «%s»: идентификатор — латиница, цифры, _ и -, до 32 символов", label)
		case ids[d.ID]:
			return nil, fmt.Errorf("идентификатор устройства «%s» повторяется", d.ID)
		case d.Name == "":
			return nil, fmt.Errorf("у устройства %s нет имени", d.Addr)
		case utf8.RuneCountInString(d.Name) > MaxDeviceNameLen:
			return nil, fmt.Errorf("имя устройства «%s» длиннее %d символов", d.Name, MaxDeviceNameLen)
		case strings.ContainsAny(d.Name, "|#\r\n"):
			return nil, fmt.Errorf("имя устройства «%s»: символы | и # не допускаются", d.Name)
		case !validMode(d.Mode) || !validMode(d.Back):
			return nil, fmt.Errorf("устройство «%s»: неизвестный режим", d.Name)
		case !kinds[d.Kind]:
			return nil, fmt.Errorf("устройство «%s»: неизвестный тип «%s»", d.Name, d.Kind)
		}
		p, ok := d.Prefix()
		if !ok {
			return nil, fmt.Errorf("устройство «%s»: адрес — IP или сеть, например 192.168.1.10 или 192.168.1.0/28", d.Name)
		}
		if other, dup := addrs[p]; dup {
			return nil, fmt.Errorf("адрес %s уже у устройства «%s»", p, other)
		}
		ids[d.ID], addrs[p] = true, d.Name
	}
	return out, nil
}

// DeviceByID возвращает устройство по идентификатору.
func (s State) DeviceByID(id string) (Device, bool) {
	for _, d := range s.Devices {
		if d.ID == id {
			return d, true
		}
	}
	return Device{}, false
}
