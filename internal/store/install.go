package store

import "regexp"

// Install — имена, выбранные в меню установки на роутере. Их передаёт install-container.rsc в
// переменных контейнера; без него (docker, /app) все пустые и действуют обычные.
type Install struct {
	Name   string `json:"name"`   // контейнер
	List   string `json:"list"`   // список адресов
	Prefix string `json:"prefix"` // начало комментариев правил
	Table  string `json:"table"`  // таблица маршрутов
}

const (
	defaultInstallName   = "awg31"
	defaultInstallPrefix = "awg31_"
)

var (
	installWord   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,63}$`)
	installPrefix = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_: -]{0,62}$`)
)

// NewInstall проверяет имена: они попадают в команды, которые человек вставляет в роутер. Негодное
// или не заданное заменяется обычным.
func NewInstall(name, list, prefix, table string) Install {
	i := Install{defaultInstallName, defaultInstallName, defaultInstallPrefix, defaultInstallName}
	if installWord.MatchString(name) {
		i.Name = name
	}
	if installWord.MatchString(list) {
		i.List = list
	}
	if installPrefix.MatchString(prefix) {
		i.Prefix = prefix
	}
	if installWord.MatchString(table) {
		i.Table = table
	}
	return i
}

// installList — список, с которым контейнер поставили в последний раз.
func (s State) installList() string {
	if s.InstallList == "" {
		return defaultInstallName
	}
	return s.InstallList
}

// SetInstallList запоминает список из установки. Имя, которое человек вписал в консоли сам, остаётся;
// меняется только прежнее имя из установки. Возвращает прежний список, если он сменился.
func (s *State) SetInstallList(list string) (old string) {
	was := s.installList()
	if list == was {
		return ""
	}
	if s.InstallList = list; list == defaultInstallName {
		s.InstallList = ""
	}
	if s.Router != nil && s.Router.AddressList == was {
		s.Router.AddressList = list
		return was
	}
	return ""
}

// AdoptInstall переводит настройки из копии на имена этого роутера: список, взятый из установки,
// заменяется здешним, а вписанный руками остаётся. Номера устройств продолжаются со здешнего.
func (s *State) AdoptInstall(here State) {
	s.SetInstallList(here.installList())
	s.DevSeq = max(s.DevSeq, here.lastDevice())
}
