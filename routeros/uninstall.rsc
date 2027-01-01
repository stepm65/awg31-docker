# ============================================================================
#  uninstall.rsc — полное удаление awg31 с роутера (откат install-container.rsc и
#  router-setup.rsc). Идемпотентно: повторный запуск безопасен.
#
#  Удаляет только объекты awg31 (по точным именам и комментариям awg31_*): контейнер awg31, его
#  veth-awg31 с адресами, списки envs/mounts, правила mangle/nat/filter (IPv4 и IPv6), маршруты и
#  таблицу маршрутизации awg31, Netwatch awg31_health, список адресов awg31-local и записи списка
#  awg31 с комментарием awg31*. Остальные контейнеры, правила и маркировка роутера не затрагиваются.
#
#  Полное удаление, без следов и без возможности вернуть туннели, ключи и пароль консоли:
#    :global AWG31PURGE true
#  Дополнительно удаляются: файлы (образ, данные, скачанные скрипты awg31), все записи списка awg31, в том
#  числе добавленные вручную, пользователь и группа awg31, сертификат awg31-www (служба www-ssl с ним
#  выключается), условие connection-mark=no-mark у fasttrack (если меток соединений больше никто не
#  ставит), наши записи в списках интерфейсов и сами списки WAN/LAN, если они пусты и не используются.
#  Если список адресов назывался иначе, задайте то же имя: :global AWG31LIST "my-vpn"
#  Запуск: /import uninstall.rsc
#
#  Не трогает никогда:
#   - /ipv6/settings forward (прежнее значение неизвестно) и RAM-диск tmp1;
#   - пакет container и device-mode: ими могут пользоваться другие контейнеры;
#   - журнал RouterOS и профиль на VPS: его удаляют в панели, иначе ключ продолжит действовать.
#  Без AWG31PURGE остаются и fasttrack, и списки интерфейсов, и подключение консоли (awg31, www-ssl).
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
  /tool/netwatch/remove [find comment=($pfx . "direct")]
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
:do { /system/scheduler/remove [find where name="awg31-boot" or name="awg31-continue" or name="awg31-undo"] } on-error={}
:do { /system/script/remove [find where name="awg31-continue" or name="awg31-undo" or name="awg31-rules-on"] } on-error={}
# Записи FWD ведут на контейнер: без него эти имена не открывались бы
:do { /ip/dns/static/remove [find comment~"^awg31"] } on-error={ :put "DNS: check /ip/dns/static/print where comment~\"awg31\"" }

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

:foreach k in={"-dev"; "-all"; "-direct"; "-hold"; "-bgp"} do={
  :do { /ip/firewall/address-list/remove [find where list=($alist . $k) comment~"^awg31"] } on-error={}
  :if ($purge) do={ :do { /ip/firewall/address-list/remove [find where list=($alist . $k) dynamic=no] } on-error={} }
}

# В консоли мог быть вписан другой список: записи контейнера узнаём по комментарию, в каком бы они ни были
:do { /ip/firewall/address-list/remove [find where comment~"^awg31"] } on-error={}
:do { /ipv6/firewall/address-list/remove [find where comment~"^awg31"] } on-error={}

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
  # скачанные скрипты: имена общие, поэтому смотрим, что внутри
  :foreach n in={"install.rsc"; "install-container.rsc"; "router-setup.rsc"; "check.rsc"; "uninstall.rsc"} do={
    :do {
      :local id [/file/find name=$n]
      :if ([:len $id] > 0) do={
        :if ([:typeof [:find [/file/get $id contents] "awg31"]] = "num") do={ /file/remove $id } else={ :put ("file " . $n . " is not ours, kept") }
      }
    } on-error={ :put ("file " . $n . ": check it in Files and remove it by hand") }
  }
  :local rest [:len [/file/find where name~"^awg31" or name~"/awg31"]]
  :if ($rest = 0) do={ :put "files: removed" } else={ :put ("files: " . $rest . " left, remove them in Winbox -> Files (or reboot: tmp1 is cleared)") }
} else={
  :put "files (image .tar, awg31/data with profiles and keys) are kept; to delete them: :global AWG31PURGE true, then /import uninstall.rsc"
}

# --- 7a. Остальные следы (только с AWG31PURGE true) ---
:local kept ""
:if ($purge) do={
  # подключение консоли к роутеру: служба, сертификат, пользователь
  :foreach id in=[/ip/service/find where name="www-ssl"] do={
    :do {
      :if ([:tostr [/ip/service/get $id certificate]] = "awg31-www") do={
        /ip/service/set $id disabled=yes certificate=none address=""
        :put "service www-ssl: switched off, it used the certificate awg31-www"
      }
    } on-error={}
  }
  :do { /certificate/remove [find name="awg31-www"] } on-error={ :put "certificate awg31-www: remove it by hand, something else uses it" }
  :do { /user/remove [find name="awg31"] } on-error={}
  :do { /user/group/remove [find name="awg31"] } on-error={ :put "user group awg31: kept, other users are in it" }
  :put "user, group and certificate of the console: removed"
  # fasttrack: условие добавил router-setup.rsc, оно нужно, только пока кто-то метит соединения
  :if ([:len [/ip/firewall/mangle/find where action=mark-connection]] = 0) do={
    :foreach id in=[/ip/firewall/filter/find where action=fasttrack-connection] do={
      :do { :if ([:tostr [/ip/firewall/filter/get $id connection-mark]] = "no-mark") do={ /ip/firewall/filter/set $id !connection-mark } } on-error={}
    }
  } else={ :set kept ($kept . " fasttrack rule (connection marks are still used);") }
  # списки интерфейсов: если на список ссылается чужое правило, не трогаем и свою запись в нём
  :global AWG31IIFLIST
  :local lists {"WAN"; "LAN"}
  :if ([:typeof $AWG31IIFLIST] = "str") do={ :if (([:pick $AWG31IIFLIST 0 5] = "awg31") && ([:len $AWG31IIFLIST] > 5)) do={ :set lists ($lists, $AWG31IIFLIST) } }
  :foreach l in=$lists do={
    :if ([:len [/interface/list/find name=$l]] > 0) do={
      :local used 0
      :do { :set used ($used + [:len [/ip/firewall/filter/find where in-interface-list~$l or out-interface-list~$l]]) } on-error={}
      :do { :set used ($used + [:len [/ip/firewall/nat/find where in-interface-list~$l or out-interface-list~$l]]) } on-error={}
      :do { :set used ($used + [:len [/ip/firewall/mangle/find where in-interface-list~$l or out-interface-list~$l]]) } on-error={}
      :do { :set used ($used + [:len [/ip/firewall/raw/find where in-interface-list~$l or out-interface-list~$l]]) } on-error={}
      :do { :set used ($used + [:len [/ipv6/firewall/filter/find where in-interface-list~$l or out-interface-list~$l]]) } on-error={}
      :do { :set used ($used + [:len [/ipv6/firewall/nat/find where in-interface-list~$l or out-interface-list~$l]]) } on-error={}
      :do { :set used ($used + [:len [/ipv6/firewall/mangle/find where in-interface-list~$l or out-interface-list~$l]]) } on-error={}
      :do { :if ([:tostr [/ip/neighbor/discovery-settings/get discover-interface-list]] ~ $l) do={ :set used ($used + 1) } } on-error={}
      :do { :if ([:tostr [/tool/mac-server/get allowed-interface-list]] ~ $l) do={ :set used ($used + 1) } } on-error={}
      :do { :if ([:tostr [/tool/mac-server/mac-winbox/get allowed-interface-list]] ~ $l) do={ :set used ($used + 1) } } on-error={}
      :if ($used = 0) do={
        :do { /interface/list/member/remove [find where list=$l comment~"^awg31"] } on-error={}
        :if ([:len [/interface/list/member/find list=$l]] = 0) do={ :do { /interface/list/remove [find name=$l]; :put ("interface list " . $l . ": removed, it was empty") } on-error={} }
      } else={
        :if ([:len [/interface/list/member/find where list=$l comment~"^awg31"]] > 0) do={ :set kept ($kept . " our entry in the interface list " . $l . " (your rules use the list);") }
      }
    }
  }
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
:do { :set left ($left + [:len [/ip/dns/static/find comment~"^awg31"]]) } on-error={}
:if ($purge) do={
  :do { :set left ($left + [:len [/user/find name="awg31"]] + [:len [/user/group/find name="awg31"]]) } on-error={}
  :do { :set left ($left + [:len [/certificate/find name="awg31-www"]]) } on-error={}
  :do { :set left ($left + [:len [/ip/firewall/address-list/find where list~("^" . $alist . "(-dev|-all|-direct|-hold|-bgp|-local)?\$")]]) } on-error={}
  :do { :set left ($left + [:len [/file/find where name~"^awg31" or name~"/awg31"]]) } on-error={}
}
:put "==="
:if ($left = 0) do={
  :if ($purge) do={ :put "DONE: awg31 is removed completely" } else={ :put "DONE: no awg31 objects left (container, veth, mangle/nat/filter, routes, table, netwatch)" }
} else={
  :put ("WARNING: " . $left . " awg31 objects left: /container/print, /interface/veth/print, /ip/firewall/mangle/print where comment~\"awg31\"")
}
:if ($purge) do={
  :if ([:len $kept] > 0) do={ :put ("Kept:" . $kept) }
  :put "Not touched: container package and device-mode, /ipv6/settings, old lines in /log"
  :put "Delete the client profile in the panel of your VPS too: its key works until then"
} else={
  :put "Not changed: fasttrack rule, /ipv6/settings, interface lists WAN/LAN, user awg31 and www-ssl, disk tmp1. To leave no traces: :global AWG31PURGE true, then /import uninstall.rsc"
}

# Настройки меню остаются, пока меню само переставляет контейнер (AWG31KEEPSET true)
:global AWG31KEEPSET
:local keepset false
:if ([:typeof $AWG31KEEPSET] = "bool") do={ :set keepset $AWG31KEEPSET }
:if (!$keepset) do={ :do { /system/script/remove [find name="awg31-settings"] } on-error={} }

# Переменные консоли удаляем последними: выше они ещё нужны
:do { /system/script/environment/remove [find where name~"^AWG31"] } on-error={}
}
