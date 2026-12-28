package store

import "regexp"

// Текст правил, а не сообщения: названия видны в редакторе и на английский не переводятся.

// managed — блоки правил, которыми сценарии отличаются друг от друга: чем блок узнаётся и каким
// создаётся. Остальные правила человека сценарий не меняет.
var managed = []struct {
	id   string
	cond *regexp.Regexp
	text string
}{
	{ScenarioRU, regexp.MustCompile(`^geoip:(\w+:)?ru$`), "#@ Россия | ru\nDIRECT geosite:loyalsoldier:category-ru\nDIRECT geoip:loyalsoldier:ru\n"},
	{ScenarioWhite, regexp.MustCompile(`^geoip:runetfreedom:ru-whitelist$`), "#@ Белые списки | ru\nDIRECT geosite:roscomvpn:whitelist\nDIRECT geoip:runetfreedom:ru-whitelist\n"},
}
