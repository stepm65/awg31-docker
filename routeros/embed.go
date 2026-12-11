// Package routeros встраивает в образ скрипт настройки роутера router-setup.rsc.
//
// Контейнер сам отдаёт его по /router-setup.rsc (см. internal/web): роутер выполняет
// `/tool/fetch` с адреса контейнера и `/import`, и версия скрипта всегда совпадает с версией
// образа. Файл один и тот же для релиза, для установки вручную и для встроенной копии.
package routeros

import _ "embed"

// RouterSetup — текст router-setup.rsc.
//
//go:embed router-setup.rsc
var RouterSetup string
