# ============================================================================
#  uninstall.rsc — полное удаление awg31 с роутера (откат install-container.rsc и
#  router-setup.rsc). Идемпотентно: повторный запуск безопасен.
#
#  Удаляет только объекты awg31 (по точным именам и комментариям awg31_*): контейнер awg31, его
#  veth-awg31 с адресами, списки envs/mounts, правила mangle/nat/filter (IPv4 и IPv6), маршруты и
#  таблицу маршрутизации awg31, Netwatch awg31_health, список адресов awg31-local и записи списка
#  awg31 с комментарием awg31*. Остальные контейнеры, правила и маркировка роутера не затрагиваются.
#
#  Файлы (образ .tar, каталог данных awg31/data с профилями и ключами) и ВСЕ записи списка awg31
#  (в том числе добавленные вручную) удаляются только с флагом:
#    :global AWG31PURGE true
#  Если список адресов назывался иначе, задайте то же имя: :global AWG31LIST "my-vpn"
#  Запуск: /import uninstall.rsc
#
#  Не трогает (скрипты могли это изменить, прежнее состояние им неизвестно):
#   - правило fasttrack: router-setup.rsc добавил ему connection-mark=no-mark; посмотрите
#     /ip/firewall/filter/print where action=fasttrack-connection и уберите условие, если его не
#     было раньше: /ip/firewall/filter/set <номер> !connection-mark
#   - /ipv6/settings forward=yes, списки интерфейсов WAN/LAN и RAM-диск tmp1.
#  Установленное через /app удаляется командами /app/print и /app/remove.
# ============================================================================
{
# Настройки, выбранные в меню install.rsc, лежат в /system/script "awg31-settings"; то, что задано
# переменной перед запуском, важнее их.
:if ([:len [/system/script/find name="awg31-settings"]] > 0) do={
  :do {
    :local saved [:parse [/system/script/get [find name="awg31-settings"] source]]
    $saved
  } on-error={ :put "WARNING: /system/script awg31-settings could not be read, using defaults" }
}
:global AWG31NAME
:local cname "awg31"
:if ([:typeof $AWG31NAME] = "str") do={ :if ([:len $AWG31NAME] > 0) do={ :set cname $AWG31NAME } }
:local vname ("veth-" . $cname)
# Имена на роутере: таблица маршрутов (она же метка соединений) и начало комментариев правил.
:global AWG31TABLE
:local tbl "awg31"
:if ([:typeof $AWG31TABLE] = "str") do={ :if ([:len $AWG31TABLE] > 0) do={ :set tbl $AWG31TABLE } }
:global AWG31PREFIX
:local pfx "awg31_"
:if ([:typeof $AWG31PREFIX] = "str") do={ :if ([:len $AWG31PREFIX] > 0) do={ :set pfx $AWG31PREFIX } }
:global AWG31PURGE
:local purge false
:if ([:typeof $AWG31PURGE] = "bool") do={ :set purge $AWG31PURGE }
:global AWG31LIST
:local alist "awg31"
:if ([:typeof $AWG31LIST] = "str") do={ :if ([:len $AWG31LIST] > 0) do={ :set alist $AWG31LIST } }
:put ("awg31 removal: address list " . $alist . ", delete files and the whole list: " . $purge)

# --- 1. Netwatch (чтобы он не переключал маршрут во время удаления) ---
:do {
  :local n [:len [/tool/netwatch/find comment=($pfx . "health")]]
  /tool/netwatch/remove [find comment=($pfx . "health")]
  :put ("netwatch: removed " . $n)
} on-error={ :put "netwatch: skipped" }

# Перехват DNS клиентов: сначала проба, потом правила — роутер сразу отвечает им сам
:do {
  /tool/netwatch/remove [find comment=($pfx . "homedns")]
  /ip/firewall/nat/remove [find comment~("^" . $pfx . "dns_")]
} on-error={}
# 0.10.0 переключала /ip/dns роутера на контейнер: возвращаем прежние серверы
:do {
  :local nw [/tool/netwatch/find comment=($pfx . "dns")]
  :if ([:len $nw] > 0) do={
    :local dnsip [:tostr [/tool/netwatch/get [:pick $nw 0] host]]
    :local undo [:parse [/tool/netwatch/get [:pick $nw 0] down-script]]
    /tool/netwatch/remove $nw
    :if ([:tostr [/ip/dns/get servers]] = $dnsip) do={ $undo }
    :put "home DNS: previous servers are restored"
  }
} on-error={ :put "home DNS: check /ip/dns/print, the servers were not restored" }
:do { /system/scheduler/remove [find where name="awg31-boot" or name="awg31-continue"] } on-error={}

# BGP из консоли («RouterOS», режим BGP): сосед, фильтр, правила и таблица
:do {
  :if ([:len [/routing/bgp/connection/find name="awg31"]] > 0) do={ :put "BGP: connection awg31 removed" }
  /routing/bgp/connection/remove [find name="awg31"]
  /routing/bgp/instance/remove [find name="awg31"]
  /routing/filter/rule/remove [find chain="awg31-in"]
  /routing/rule/remove [find comment="awg31_bgp"]
  /routing/table/remove [find name="awg31-bgp"]
} on-error={ :put "BGP: check /routing/bgp/connection/print" }

# --- 2. Контейнер: остановить, дождаться остановки, удалить ---
:do {
  :local cid [/container/find name=$cname]
  :if ([:len $cid] > 0) do={
    :do { /container/stop $cid } on-error={}
    :local t 0
    # остановлен — флаг stopped в print as-value: поиск по status= на CHR ничего не находит
    :local halted false
    :while (!$halted && ($t < 60)) do={
      :foreach r in=[/container/print as-value where name=$cname] do={
        :if ([:typeof ($r->"stopped")] != "nil") do={ :if ([:tostr ($r->"stopped")] = "true") do={ :set halted true } }
        :if ([:typeof ($r->"status")] != "nil") do={ :if ([:tostr ($r->"status")] = "stopped") do={ :set halted true } }
      }
      :if (!$halted) do={ :delay 1s; :set t ($t + 1) }
    }
    :do { /container/remove [find name=$cname] } on-error={ :put "container: remove failed, run /container/remove awg31 by hand" }
    :set t 0
    :while (([:len [/container/find name=$cname]] > 0) && ($t < 60)) do={
      :delay 1s
      :set t ($t + 1)
    }
    :put ("container " . $cname . ": removed")
  } else={
    :put ("container " . $cname . ": not found")
  }
} on-error={ :put "container: skipped (container package missing?)" }

# --- 3. Правила: mangle, nat, filter (сначала mangle: таблица awg31 нужна им как routing-mark) ---
:do { :local n [:len [/ip/firewall/mangle/find comment~("^" . $pfx)]]; /ip/firewall/mangle/remove [find comment~("^" . $pfx)]; :put ("ip mangle: removed " . $n) } on-error={ :put "ip mangle: skipped" }
:do { :local n [:len [/ip/firewall/nat/find comment~("^" . $pfx)]]; /ip/firewall/nat/remove [find comment~("^" . $pfx)]; :put ("ip nat: removed " . $n) } on-error={ :put "ip nat: skipped" }
:do { :local n [:len [/ip/firewall/filter/find comment~("^" . $pfx)]]; /ip/firewall/filter/remove [find comment~("^" . $pfx)]; :put ("ip filter: removed " . $n) } on-error={ :put "ip filter: skipped" }
:do { :local n [:len [/ipv6/firewall/mangle/find comment~("^" . $pfx)]]; /ipv6/firewall/mangle/remove [find comment~("^" . $pfx)]; :put ("ipv6 mangle: removed " . $n) } on-error={ :put "ipv6 mangle: skipped (IPv6 disabled)" }
:do { :local n [:len [/ipv6/firewall/nat/find comment~("^" . $pfx)]]; /ipv6/firewall/nat/remove [find comment~("^" . $pfx)]; :put ("ipv6 nat: removed " . $n) } on-error={ :put "ipv6 nat: skipped" }
:do { :local n [:len [/ipv6/firewall/filter/find comment~("^" . $pfx)]]; /ipv6/firewall/filter/remove [find comment~("^" . $pfx)]; :put ("ipv6 filter: removed " . $n) } on-error={ :put "ipv6 filter: skipped" }

# --- 4. Маршруты и таблица маршрутизации awg31 ---
:do { /ip/route/remove [find comment~("^" . $pfx)] } on-error={}
:do { /ipv6/route/remove [find comment~("^" . $pfx)] } on-error={}
:do {
  /routing/table/remove [find name=$tbl]
  :put ("routing table " . $tbl . ": removed")
} on-error={ :put ("routing table " . $tbl . ": not removed (is it still used by a rule of yours?)") }

# --- 5. Списки адресов ---
:do { /ip/firewall/address-list/remove [find where list="awg31-local" dynamic=no] } on-error={}
:do { /ipv6/firewall/address-list/remove [find where list="awg31-local" dynamic=no] } on-error={}
:if ($purge) do={
  :do { /ip/firewall/address-list/remove [find where list=$alist dynamic=no] } on-error={}
  :do { /ipv6/firewall/address-list/remove [find where list=$alist dynamic=no] } on-error={}
  :put ("address list " . $alist . ": removed (all entries)")
} else={
  :do { /ip/firewall/address-list/remove [find where list=$alist comment~"^awg31"] } on-error={}
  :do { /ipv6/firewall/address-list/remove [find where list=$alist comment~"^awg31"] } on-error={}
  :put ("address list " . $alist . ": removed entries with an awg31 comment (your own entries are kept; AWG31PURGE true removes all)")
}

:foreach k in={"-dev"; "-all"} do={ :do { /ip/firewall/address-list/remove [find where list=($alist . $k) comment~"^awg31"] } on-error={} }

# --- 6. Параметры контейнера и veth ---
:do { /container/envs/remove [find list=$cname] } on-error={}
:do { /container/mounts/remove [find list=($cname . "-data")] } on-error={}
:do { /ip/address/remove [find interface=$vname] } on-error={}
:do { /ipv6/address/remove [find interface=$vname] } on-error={}
:do { /interface/veth/remove [find name=$vname] } on-error={}
:put ("container envs/mounts, " . $vname . " and its addresses: removed")

# RAM-диск, который создаёт установка на встроенную память (в нём только временные файлы и образ)
:do { /disk/remove [find where slot="awg31ram"] } on-error={}

# --- 7. Файлы (только с AWG31PURGE true): образ, каталоги awg31 и данные ---
:if ($purge) do={
  :for pass from=1 to=3 do={
    :foreach f in=[/file/find where name~"^awg31" or name~"/awg31"] do={
      :do { /file/remove $f } on-error={}
    }
  }
  :local rest [:len [/file/find where name~"^awg31" or name~"/awg31"]]
  :if ($rest = 0) do={ :put "files: removed" } else={ :put ("files: " . $rest . " left, remove them in Winbox -> Files (or reboot: tmp1 is cleared)") }
} else={
  :put "files (image .tar, awg31/data with profiles and keys) are kept; to delete them: :global AWG31PURGE true, then /import uninstall.rsc"
}

# --- 8. Проверка ---
:local left 0
:do { :set left ($left + [:len [/container/find name=$cname]]) } on-error={}
:set left ($left + [:len [/interface/veth/find name=$vname]])
:set left ($left + [:len [/ip/firewall/mangle/find comment~("^" . $pfx)]])
:set left ($left + [:len [/ip/firewall/nat/find comment~("^" . $pfx)]])
:set left ($left + [:len [/ip/firewall/filter/find comment~("^" . $pfx)]])
:set left ($left + [:len [/ip/route/find comment~("^" . $pfx)]])
:set left ($left + [:len [/routing/table/find name=$tbl]])
:set left ($left + [:len [/tool/netwatch/find comment=($pfx . "health")]])
:do { :set left ($left + [:len [/ipv6/firewall/mangle/find comment~("^" . $pfx)]]) } on-error={}
:do { :set left ($left + [:len [/ipv6/firewall/nat/find comment~("^" . $pfx)]]) } on-error={}
:do { :set left ($left + [:len [/ipv6/firewall/filter/find comment~("^" . $pfx)]]) } on-error={}
:do { :set left ($left + [:len [/ipv6/route/find comment~("^" . $pfx)]]) } on-error={}
:put "==="
:if ($left = 0) do={
  :put "DONE: no awg31 objects left (container, veth, mangle/nat/filter, routes, table, netwatch)"
} else={
  :put ("WARNING: " . $left . " awg31 objects left: /container/print, /interface/veth/print, /ip/firewall/mangle/print where comment~\"awg31\"")
}
:put "Not changed: fasttrack rule, /ipv6/settings, interface lists WAN/LAN, disk tmp1 (see the header of uninstall.rsc)"

# Настройки меню остаются, пока меню само переставляет контейнер (AWG31KEEPSET true)
:global AWG31KEEPSET
:local keepset false
:if ([:typeof $AWG31KEEPSET] = "bool") do={ :set keepset $AWG31KEEPSET }
:if (!$keepset) do={ :do { /system/script/remove [find name="awg31-settings"] } on-error={} }

# Переменные консоли удаляем последними: выше они ещё нужны
:do { /system/script/environment/remove [find where name~"^AWG31"] } on-error={}
}
