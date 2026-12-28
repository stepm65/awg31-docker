package store

import (
	"fmt"
	"strings"
	"time"
)

// Режимы группы туннелей.
const (
	GroupBalance = "balance" // новые соединения распределяются между исправными участниками
	GroupOrdered = "ordered" // трафик идёт через первого исправного участника по порядку списка
	GroupFastest = "fastest" // через исправного участника с лучшим пингом
)

// GroupAffinityClient — привязка клиента: все соединения клиента идут через один туннель.
const GroupAffinityClient = "client"

// Пределы: группа живёт в таблице маршрутов (150–169), а ECMP-маршрут с
// десятками веток ядро обрабатывает плохо.
const (
	MaxGroups       = 16
	MaxGroupMembers = 16
	MaxGroupWeight  = 100
)

// GroupMember — участник группы. Weight нужен только режиму balance (0 = 1).
type GroupMember struct {
	Name   string `json:"name"`
	Weight int    `json:"weight,omitempty"`
}

// W возвращает действующий вес участника.
func (m GroupMember) W() int {
	if m.Weight < 1 {
		return 1
	}
	return m.Weight
}

// Group — группа туннелей: на неё можно указывать в правилах (PROXY@имя) и
// назначать её основной. Порядок участников важен для режима ordered.
type Group struct {
	Name string `json:"name"`
	Mode string `json:"mode"` // balance | ordered | fastest
	// Affinity — как балансировка делит трафик: пусто — по соединениям (каждое соединение
	// может пойти через свой туннель); client — все соединения клиента через один туннель
	// (хеш по адресу источника, а на ядре без fib_multipath_hash_fields — по паре «клиент —
	// сервер»). Только для режима balance.
	Affinity string `json:"affinity,omitempty"`
	// Margin и Hold — только для fastest: на сколько процентов другой должен быть быстрее, чтобы
	// перейти на него, и сколько минут не переходить снова (0 — по умолчанию).
	Margin  int           `json:"margin,omitempty"`
	Hold    int           `json:"hold,omitempty"`
	Members []GroupMember `json:"members"`
}

// Fastest возвращает запас в процентах и паузу между переходами.
func (g Group) Fastest() (margin int, hold time.Duration) {
	margin, m := g.Margin, g.Hold
	if margin == 0 {
		margin = 30
	}
	if m == 0 {
		m = 10
	}
	return margin, time.Duration(m) * time.Minute
}

// Group возвращает группу по имени.
func (s State) Group(name string) (Group, bool) {
	for _, g := range s.Groups {
		if g.Name == name {
			return g, true
		}
	}
	return Group{}, false
}

// HasGroup сообщает, что группа с таким именем задана.
func (s State) HasGroup(name string) bool { _, ok := s.Group(name); return ok }

// ValidateGroups проверяет список групп целиком. Имя группы не должно совпадать
// с именем профиля: оно стоит там же, где имя туннеля (PROXY@имя).
func ValidateGroups(groups []Group, profiles []string) error {
	if len(groups) > MaxGroups {
		return fmt.Errorf("групп не больше %d", MaxGroups)
	}
	isProfile := map[string]bool{}
	for _, p := range profiles {
		isProfile[p] = true
	}
	names := map[string]bool{}
	for _, g := range groups {
		switch {
		case !ValidName(g.Name):
			return fmt.Errorf("имя группы «%s»: буквы, цифры, _ и -, до %d символов", g.Name, MaxNameLen)
		case isProfile[g.Name]:
			return fmt.Errorf("имя группы «%s» совпадает с профилем: правила PROXY@%s были бы неоднозначны", g.Name, g.Name)
		case names[strings.ToLower(g.Name)]:
			return fmt.Errorf("группа «%s» повторяется", g.Name)
		case g.Mode != GroupBalance && g.Mode != GroupOrdered && g.Mode != GroupFastest:
			return fmt.Errorf("группа «%s»: режим balance, ordered или fastest", g.Name)
		case g.Margin < 0 || g.Margin > 90 || g.Hold < 0 || g.Hold > 1440:
			return fmt.Errorf("группа «%s»: запас — до 90 процентов, пауза — до 1440 минут", g.Name)
		case g.Affinity != "" && g.Affinity != GroupAffinityClient:
			return fmt.Errorf("группа «%s»: привязка клиента — пусто или client", g.Name)
		case len(g.Members) > MaxGroupMembers:
			return fmt.Errorf("группа «%s»: не больше %d участников", g.Name, MaxGroupMembers)
		}
		names[strings.ToLower(g.Name)] = true
		seen := map[string]bool{}
		for _, m := range g.Members {
			switch {
			case !ValidName(m.Name):
				return fmt.Errorf("группа «%s»: недопустимое имя участника «%s»", g.Name, m.Name)
			case seen[m.Name]:
				return fmt.Errorf("группа «%s»: участник «%s» повторяется", g.Name, m.Name)
			case profiles != nil && !isProfile[m.Name]:
				return fmt.Errorf("группа «%s»: профиля «%s» нет", g.Name, m.Name)
			case m.Weight < 0 || m.Weight > MaxGroupWeight:
				return fmt.Errorf("группа «%s»: вес участника «%s» — от 1 до %d", g.Name, m.Name, MaxGroupWeight)
			}
			seen[m.Name] = true
		}
	}
	return nil
}

func cloneGroups(in []Group) []Group {
	if in == nil {
		return nil
	}
	out := make([]Group, len(in))
	for i, g := range in {
		out[i] = Group{Name: g.Name, Mode: g.Mode, Affinity: g.Affinity, Margin: g.Margin, Hold: g.Hold, Members: append([]GroupMember(nil), g.Members...)}
	}
	return out
}
