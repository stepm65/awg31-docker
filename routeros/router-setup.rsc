# ============================================================================
#  router-setup.rsc — маршрутизация RouterOS через контейнер awg31
#  Идемпотентно: повторный запуск ничего не дублирует.
#
#  Что делает:
#   - таблица маршрутизации awg31: default -> контейнер + blackhole-страховка
#     (если контейнер или туннель недоступен, трафик из списка не уходит мимо VPN);
#   - mangle: в туннель идёт трафик клиентов к адресам из address-list «awg31» (с любого
#     интерфейса, кроме veth контейнера). Правила awg31 ставятся выше остальных mangle-правил
#     в порядке accept_veth, accept_container, mark_conn, mark_dev, mark_all, back, hold, direct, route (свои метки
#     роутера не перехватывают этот трафик);
#   - mark_dev и mark_all: весь интернет-трафик устройств из списка «awg31-dev» и, если консоль
#     включила сценарий «весь трафик», всей сети LAN («awg31-all»). Оба списка заполняет контейнер,
#     пока они пусты, правила ничего не ловят. Только IPv4;
#   - hold и direct: что делать, пока VPN не работает. По умолчанию трафик из правил блокируется. Кого
#     пускать напрямую, выбирают в консоли: контейнер заполняет списки «awg31-direct» (пускать) и «awg31-hold»
#     (всё равно блокировать), а правило direct включает Netwatch, только пока нет живого туннеля;
#   - bgp_stop: в режиме BGP маршруты остановленного контейнера пропадают. Контейнер держит копию списка
#     («awg31-bgp»), и правило не выпускает эти адреса в WAN мимо него, кроме тех, кого можно пускать
#     напрямую («awg31-direct»). В других режимах список пуст и правило ничего не ловит;
#   - fasttrack не перехватывает помеченные соединения;
#   - srcnat для самого контейнера, разрешение ему выхода в интернет (правила awg31_icmp и
#     awg31_out только для его veth) и запрет новых соединений к нему с WAN;
#   - заготовка Netwatch по пробе здоровья :8081 (выключена);
#   - DNS-запросы клиентов к роутеру — в контейнер, пока работает VPN (AWG31HOMEDNS "router");
#     серверы и DoH самого роутера (/ip/dns) не меняются никогда;
#   - то же для IPv6, если он включён на роутере; если выключен, прежние правила IPv6 убираются.
#
#  container IP определяется сам: по veth контейнера (veth-awg31 из install-container.rsc,
#  veth-app-awg31 из /app в сети internal); если veth не найден — адрес, который назвал сам
#  контейнер (AWG31IPHINT: его подставляет скрипт, отданный контейнером), иначе 192.168.253.2.
#  Задать вручную нужно только при другом имени veth или для /app в сети lan (там адрес выдаёт DHCP):
#    :global AWG31IP "172.18.0.2"
#  IPv6: для veth-awg31 и адреса по умолчанию используется fd00:192:168:253::2. Для /app IPv6
#  выключен (роутер не выдаёт veth своего адреса IPv6); включить или отключить явно:
#    :global AWG31IP6 "fd00:172:18:0::2"   (или "" — без IPv6)
#
#  Свой address-list вместо «awg31» (тот же, что указан на странице «RouterOS»
#  в консоли контейнера; пригодится, если список у вас уже есть):
#    :global AWG31LIST "my-vpn"
#
#  Откуда приходит трафик клиентов. По умолчанию — с любого интерфейса, кроме veth контейнера:
#  клиенты за другим маршрутизатором (OSPF, VLAN, туннель) работают без настройки, а пакеты
#  самого контейнера, включая ответы из туннеля, правило awg31_accept_veth пропускает первым.
#  Режим AWG31ALL по умолчанию ограничен списком «LAN»: иначе в туннель попал бы весь интернет-
#  трафик ваших других контейнеров. Ограничить источники своим списком интерфейсов, либо «!WAN»
#  (всё, кроме WAN):
#    :global AWG31IIFLIST "awg31-in"
#  Список создаётся пустым, если его нет: добавьте в него интерфейсы
#    /interface/list/member/add list=awg31-in interface=<интерфейс к клиентам>
#  Вернуть значение по умолчанию: :global AWG31IIFLIST ""
#
#  Весь интернет-трафик LAN через контейнер (тогда решают правила на странице
#  «Маршрутизация»: geosite, geoip, домены), а не только список awg31:
#    :global AWG31ALL true
#  Частные сети (RFC 1918, CGNAT, link-local, multicast) в контейнер не идут.
#  Имена и прочее (их же задаёт меню install.rsc и хранит в /system/script "awg31-settings"):
#    :global AWG31NAME "awg31"       контейнер; veth называется veth-<имя>
#    :global AWG31TABLE "awg31"      таблица маршрутов и метка соединений
#    :global AWG31PREFIX "awg31_"    начало комментариев правил
#    :global AWG31V6 "off"           не трогать IPv6
#    :global AWG31HOMEDNS "router"   клиенты спрашивают DNS у роутера: их запросы идут в контейнер, пока
#                                    работает VPN; "off" — не трогать (дома свой DNS, например AdGuard)
#  Запуск: /import router-setup.rsc
#
#  ВНИМАНИЕ: скрипт не проверялся на живом роутере; логика повторяет
#  router-setup.rsc из a-amneziawg-mikrotik.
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
# IPv6: если он выключен на роутере, в IPv6 ничего не создаём. Иначе — как задано (AWG31V6 "on"/"off").
:global AWG31V6
:local v6 true
:if ([:typeof $AWG31V6] = "str") do={ :if ($AWG31V6 = "off") do={ :set v6 false } }
:do { :if ([:tostr [/ipv6/settings/get disable-ipv6]] = "true") do={ :set v6 false } } on-error={ :set v6 false }
:global AWG31IP
:local ip ""
:local ipFrom "default"
:if ([:typeof $AWG31IP] = "str") do={ :if ([:len $AWG31IP] > 0) do={ :set ip $AWG31IP; :set ipFrom "AWG31IP" } }
# Адрес контейнера берём у его veth. Адреса veth бывают списком «IPv4,IPv6»: берём элемент без «:».
:if ([:len $ip] = 0) do={
  :foreach vn in={$vname; "veth-app-awg31"} do={
    :if ([:len $ip] = 0) do={
      :local vid [/interface/veth/find where name=$vn]
      :if ([:len $vid] > 0) do={
        :foreach e in=[:toarray [/interface/veth/get [:pick $vid 0] address]] do={
          :local sl [:find $e "/"]
          :if (([:len $ip] = 0) && ([:typeof $sl] = "num") && ([:typeof [:find $e ":"]] = "nil")) do={
            :set ip [:pick $e 0 $sl]
            :set ipFrom $vn
          }
        }
      }
    }
  }
}
:global AWG31IPHINT
:if (([:len $ip] = 0) && ([:typeof $AWG31IPHINT] = "str")) do={ :if ([:len $AWG31IPHINT] > 0) do={ :set ip $AWG31IPHINT; :set ipFrom "container" } }
:if ([:len $ip] = 0) do={ :set ip "192.168.253.2" }
# IPv6 только там, где его выдаёт install-container.rsc (veth-awg31 и адрес по умолчанию) либо
# задан явно: для /app у роутера нет адреса IPv6 на veth, и маршрут через контейнер не заработал бы.
:global AWG31IP6
:local ip6 ""
:if (($ipFrom = "default") || ($ipFrom = $vname)) do={
  :local d1 [:find $ip "."]
  :if ([:typeof $d1] = "num") do={
    :local d2 [:find $ip "." ($d1 + 1)]
    :local d3 [:find $ip "." ($d2 + 1)]
    :set ip6 ("fd00:" . [:pick $ip 0 $d1] . ":" . [:pick $ip ($d1 + 1) $d2] . ":" . [:pick $ip ($d2 + 1) $d3] . "::" . [:pick $ip ($d3 + 1) [:len $ip]])
  }
}
:if ([:typeof $AWG31IP6] = "str") do={ :set ip6 $AWG31IP6 }
:if (!$v6) do={ :set ip6 "" }
:global AWG31ALL
:local all false
:if ([:typeof $AWG31ALL] = "bool") do={ :set all $AWG31ALL }
:global AWG31LIST
:local alist "awg31"
:if ([:typeof $AWG31LIST] = "str") do={ :if ([:len $AWG31LIST] > 0) do={ :set alist $AWG31LIST } }
:global AWG31IIFLIST
:local iifl ""
:if ($all) do={ :set iifl "LAN" }
:if ([:typeof $AWG31IIFLIST] = "str") do={ :if ([:len $AWG31IIFLIST] > 0) do={ :set iifl $AWG31IIFLIST } }
:local v6txt "off"
:if ([:len $ip6] > 0) do={ :set v6txt $ip6 }
:put ("container IP: " . $ip . " (" . $ipFrom . "), IPv6: " . $v6txt)
:if ([:len $iifl] > 0) do={
  :put ("client traffic is taken from interface list: " . $iifl)
} else={
  :put "client traffic is taken from any interface except the container veth"
}
:if ($all) do={ :put "mode: ALL LAN internet traffic goes through the container" } else={ :put ("mode: only addresses from the list " . $alist) }

# --- 0. Список «не уводить»: частные и служебные сети ---
:foreach n in={"10.0.0.0/8";"172.16.0.0/12";"192.168.0.0/16";"100.64.0.0/10";"169.254.0.0/16";"224.0.0.0/4";"127.0.0.0/8"} do={
  :if ([:len [/ip/firewall/address-list/find list="awg31-local" address=$n]] = 0) do={
    /ip/firewall/address-list/add list="awg31-local" address=$n comment="awg31: do not send to container"
  }
}

# --- 1. Списки интерфейсов (стандартные LAN/WAN) ---
:if ([:len [/interface/list/find name="WAN"]] = 0) do={ /interface/list/add name="WAN"; :put "+ list WAN created (add your WAN ports to it!)" }
:if ([:len [/interface/list/find name="LAN"]] = 0) do={ /interface/list/add name="LAN"; :put "+ list LAN created (add your bridge/LAN to it!)" }
# Пустой WAN (чистый CHR, сброс без defconf): без него не работают awg31_nat и awg31_out,
# у контейнера нет интернета. Берём интерфейс активного маршрута по умолчанию.
:if ([:len [/interface/list/member/find list="WAN"]] = 0) do={
  :local wif ""
  :do {
    :foreach r in=[/ip/route/find where dst-address="0.0.0.0/0" active routing-table="main"] do={
      :if ([:len $wif] = 0) do={
        :local g [:tostr [/ip/route/get $r immediate-gw]]
        :local p [:find $g "%"]
        :if ([:typeof $p] = "num") do={ :set g [:pick $g ($p + 1) [:len $g]] }
        :if ([:len [/interface/find name=$g]] > 0) do={ :set wif $g }
      }
    }
  } on-error={}
  :if (([:len $wif] > 0) && ([:len [/interface/list/member/find list="LAN" interface=$wif]] = 0)) do={
    /interface/list/member/add list="WAN" interface=$wif comment="awg31: default route interface"
    :put ("+ list WAN was empty: added " . $wif . " (interface of the default route)")
  } else={
    :put "WARNING: list WAN is empty and the default route interface was not found: add your WAN port, e.g. /interface/list/member/add list=WAN interface=ether1"
  }
}
:if ([:len $iifl] > 0) do={
  :if (([:pick $iifl 0 1] != "!") && ([:len [/interface/list/find name=$iifl]] = 0)) do={
    /interface/list/add name=$iifl
    :put ("+ interface list " . $iifl . " created (empty): add the interfaces client traffic comes in on")
  }
}

# --- 2. Таблица и маршруты ---
:if ([:len [/routing/table/find name=$tbl]] = 0) do={ /routing/table/add name=$tbl fib; :put ("+ routing table " . $tbl) }
:if ([:len [/ip/route/find comment=($pfx . "default")]] = 0) do={
  /ip/route/add dst-address=0.0.0.0/0 gateway=$ip routing-table=$tbl comment=($pfx . "default")
  :put ("+ default -> " . $ip . " in table " . $tbl)
} else={
  /ip/route/set [find comment=($pfx . "default")] gateway=$ip
}
:if ([:len [/ip/route/find comment=($pfx . "bh")]] = 0) do={
  /ip/route/add blackhole dst-address=0.0.0.0/0 distance=254 routing-table=$tbl comment=($pfx . "bh")
  :put ("+ blackhole in table " . $tbl . " (no tunnel = no leak around the VPN)")
}

# --- 3. fasttrack не должен съедать помеченные соединения ---
:do { /ip/firewall/filter/set [find where action=fasttrack-connection] connection-mark=no-mark } on-error={}

# --- 3a. veth контейнера (ищется по адресу): нужен правилам mangle и firewall ---
# Не добавляйте veth контейнера в списки WAN или LAN: из WAN forward режется, а у LAN
# свои mangle-правила.
:local vif ""
:do {
  :local vid [/interface/veth/find where address~("^" . $ip . "/")]
  :if ([:len $vid] > 0) do={ :set vif [/interface/veth/get [:pick $vid 0] name] }
} on-error={}

# --- 4. mangle: выборочная маршрутизация по address-list (по умолчанию «awg31») ---
# Порядок правил сверху вниз: awg31_accept_veth, awg31_accept_container, awg31_mark_conn,
# awg31_mark_dev, awg31_mark_all, awg31_back, awg31_hold, awg31_direct, awg31_route. mark_conn обязан стоять выше route: иначе первый пакет соединения (SYN) не
# получает routing-mark и уходит мимо контейнера, а остальные пакеты уходят в контейнер.
# accept_veth пропускает всё, что пришло из контейнера: без него ответы из туннеля (метка
# соединения awg31) снова получали бы routing-mark и возвращались в контейнер.
:if ([:len [/ip/firewall/mangle/find comment=($pfx . "accept_container")]] = 0) do={
  /ip/firewall/mangle/add chain=prerouting action=accept src-address=$ip comment=($pfx . "accept_container")
}
:if ([:len $vif] > 0) do={
  :if ([:len [/ip/firewall/mangle/find comment=($pfx . "accept_veth")]] = 0) do={
    /ip/firewall/mangle/add chain=prerouting action=accept in-interface=$vif comment=($pfx . "accept_veth")
  } else={
    /ip/firewall/mangle/set [find comment=($pfx . "accept_veth")] in-interface=$vif
  }
}
:if ([:len [/ip/firewall/mangle/find comment=($pfx . "mark_conn")]] = 0) do={
  /ip/firewall/mangle/add chain=prerouting action=mark-connection connection-mark=no-mark \
    connection-state=new dst-address-type=!local dst-address-list=$alist new-connection-mark=$tbl passthrough=yes \
    comment=($pfx . "mark_conn")
}
# Устройства, весь трафик которых идёт через контейнер, и вся сеть: источники из списков контейнера
:foreach k in={"dev"; "all"} do={
  :local c ($pfx . "mark_" . $k)
  :if ([:len [/ip/firewall/mangle/find comment=$c]] = 0) do={
    /ip/firewall/mangle/add chain=prerouting action=mark-connection connection-mark=no-mark connection-state=new \
      dst-address-type=!local src-address-list=($alist . "-" . $k) dst-address-list="!awg31-local" new-connection-mark=$tbl passthrough=yes comment=$c
  } else={
    /ip/firewall/mangle/set [find comment=$c] src-address-list=($alist . "-" . $k)
  }
}
# VPN не работает: hold — то же, что route, для тех, кого напрямую не пускать; direct (выключено, его
# включает Netwatch) пропускает остальных из своего списка мимо контейнера. Ответы на такие соединения
# приходят с WAN уже не от устройства, а от сайта: back не даёт отправить их в контейнер
:if ([:len [/ip/firewall/mangle/find comment=($pfx . "back")]] = 0) do={
  /ip/firewall/mangle/add chain=prerouting action=accept connection-mark=$tbl in-interface-list=WAN comment=($pfx . "back")
}
:if ([:len [/ip/firewall/mangle/find comment=($pfx . "hold")]] = 0) do={
  /ip/firewall/mangle/add chain=prerouting action=mark-routing connection-mark=$tbl src-address-list=($alist . "-hold") \
    new-routing-mark=$tbl passthrough=no comment=($pfx . "hold")
} else={
  /ip/firewall/mangle/set [find comment=($pfx . "hold")] src-address-list=($alist . "-hold")
}
:if ([:len [/ip/firewall/mangle/find comment=($pfx . "direct")]] = 0) do={
  /ip/firewall/mangle/add chain=prerouting action=accept connection-mark=$tbl src-address-list=($alist . "-direct") \
    disabled=yes comment=($pfx . "direct")
} else={
  /ip/firewall/mangle/set [find comment=($pfx . "direct")] src-address-list=($alist . "-direct")
}
# режим «весь трафик»: вместо списка — всё, кроме awg31-local
:if ($all) do={
  /ip/firewall/mangle/set [find comment=($pfx . "mark_conn")] dst-address-list="!awg31-local"
} else={
  /ip/firewall/mangle/set [find comment=($pfx . "mark_conn")] dst-address-list=$alist
}
:if ([:len [/ip/firewall/mangle/find comment=($pfx . "route")]] = 0) do={
  /ip/firewall/mangle/add chain=prerouting action=mark-routing connection-mark=$tbl \
    new-routing-mark=$tbl passthrough=no comment=($pfx . "route")
}
:if ([:len [/ip/firewall/mangle/find comment=($pfx . "accept_container")]] > 0) do={
  /ip/firewall/mangle/set [find comment=($pfx . "accept_container")] src-address=$ip
}
# Источники трафика: по умолчанию любой интерфейс; AWG31IIFLIST (и режим AWG31ALL) ограничивают.
# Повторный запуск перенастраивает уже созданные правила.
:if ([:len $iifl] > 0) do={
  /ip/firewall/mangle/set [find comment=($pfx . "mark_conn")] in-interface-list=$iifl
  /ip/firewall/mangle/set [find comment=($pfx . "mark_dev")] in-interface-list=$iifl
  /ip/firewall/mangle/set [find comment=($pfx . "mark_all")] in-interface-list=$iifl
  /ip/firewall/mangle/set [find comment=($pfx . "hold")] in-interface-list=$iifl
  /ip/firewall/mangle/set [find comment=($pfx . "direct")] in-interface-list=$iifl
  /ip/firewall/mangle/set [find comment=($pfx . "route")] in-interface-list=$iifl
} else={
  # вся сеть — только LAN: иначе в туннель попали бы и другие контейнеры роутера
  /ip/firewall/mangle/set [find comment=($pfx . "mark_all")] in-interface-list="LAN"
  :do { /ip/firewall/mangle/set [find comment=($pfx . "mark_dev")] !in-interface-list } on-error={}
  :do { /ip/firewall/mangle/set [find comment=($pfx . "mark_conn")] !in-interface-list } on-error={}
  :do { /ip/firewall/mangle/set [find comment=($pfx . "hold")] !in-interface-list } on-error={}
  :do { /ip/firewall/mangle/set [find comment=($pfx . "direct")] !in-interface-list } on-error={}
  :do { /ip/firewall/mangle/set [find comment=($pfx . "route")] !in-interface-list } on-error={}
}

# --- 4a. Порядок: правила awg31 стоят выше остальных mangle-правил ---
# Если на роутере уже есть своя маркировка (другой VPN, SMTP и т.п.), её правила с accept или
# passthrough=no останавливают обработку раньше нас, и трафик к адресам из списка не доходит до
# awg31. Список awg31 пользователь задаёт явно, поэтому его трафик обрабатывается первым.
# Оставить правила в конце цепочки: :global AWG31LAST true
:global AWG31LAST
:local last false
:if ([:typeof $AWG31LAST] = "bool") do={ :set last $AWG31LAST }
:if (!$last) do={
  # 1) блок правил awg31 — в начало цепочки
  :foreach c in={"route";"direct";"hold";"back";"mark_all";"mark_dev";"mark_conn";"accept_container";"accept_veth"} do={
    :local id [/ip/firewall/mangle/find comment=($pfx . $c)]
    :if ([:len $id] > 0) do={
      :do { /ip/firewall/mangle/move numbers=$id destination=[:pick [/ip/firewall/mangle/find] 0] } on-error={}
    }
  }
  # 2) порядок внутри блока задаём относительно самих правил (move X Y ставит X перед Y), чтобы
  #    результат не зависел от того, какое правило RouterOS считает «первым»
  :local rt [:pick [/ip/firewall/mangle/find comment=($pfx . "route")] 0]
  :foreach c in={"accept_veth";"accept_container";"mark_conn";"mark_dev";"mark_all";"back";"hold";"direct"} do={
    :local id [/ip/firewall/mangle/find comment=($pfx . $c)]
    :if ([:len $id] > 0) do={ :do { /ip/firewall/mangle/move numbers=[:pick $id 0] destination=$rt } on-error={} }
  }
  :put "+ container mangle rules are above all other mangle rules: accept_veth, accept_container, mark_conn, mark_dev, mark_all, back, hold, direct, route"
}

# --- 5. srcnat контейнера, выход контейнера в интернет и защита консоли от WAN ---
:if ([:len [/ip/firewall/nat/find comment=($pfx . "nat")]] = 0) do={
  /ip/firewall/nat/add chain=srcnat action=masquerade src-address=$ip out-interface-list=WAN comment=($pfx . "nat")
} else={
  /ip/firewall/nat/set [find comment=($pfx . "nat")] src-address=$ip
}
# Контейнеру нужен выход наружу (подписка панели, рукопожатия с VPS). Стандартный firewall
# режет ICMP к роутеру и forward с интерфейса вне LAN, поэтому разрешаем только veth контейнера.
:if ([:len $vif] > 0) do={
  :local first [/ip/firewall/filter/find]
  :if ([:len [/ip/firewall/filter/find comment=($pfx . "icmp")]] = 0) do={
    :if ([:len $first] > 0) do={
      /ip/firewall/filter/add chain=input action=accept protocol=icmp in-interface=$vif comment=($pfx . "icmp") place-before=[:pick $first 0]
    } else={
      /ip/firewall/filter/add chain=input action=accept protocol=icmp in-interface=$vif comment=($pfx . "icmp")
    }
  } else={
    /ip/firewall/filter/set [find comment=($pfx . "icmp")] in-interface=$vif
  }
  :if ([:len [/ip/firewall/filter/find comment=($pfx . "out")]] = 0) do={
    :if ([:len $first] > 0) do={
      /ip/firewall/filter/add chain=forward action=accept in-interface=$vif out-interface-list=WAN comment=($pfx . "out") place-before=[:pick $first 0]
    } else={
      /ip/firewall/filter/add chain=forward action=accept in-interface=$vif out-interface-list=WAN comment=($pfx . "out")
    }
  } else={
    /ip/firewall/filter/set [find comment=($pfx . "out")] in-interface=$vif
  }
  # REST API (443) и BGP (179) роутера — только контейнеру: стандартный firewall режет вход не из LAN
  :if ([:len [/ip/firewall/filter/find comment=($pfx . "api")]] = 0) do={
    :if ([:len $first] > 0) do={
      /ip/firewall/filter/add chain=input action=accept protocol=tcp dst-port=443,179 src-address=$ip in-interface=$vif comment=($pfx . "api") place-before=[:pick $first 0]
    } else={
      /ip/firewall/filter/add chain=input action=accept protocol=tcp dst-port=443,179 src-address=$ip in-interface=$vif comment=($pfx . "api")
    }
  } else={
    /ip/firewall/filter/set [find comment=($pfx . "api")] src-address=$ip in-interface=$vif
  }
  :put ("+ firewall: container (" . $vif . ") may reach the internet, REST API and BGP of the router: " . $pfx . "icmp, " . $pfx . "out, " . $pfx . "api")
} else={
  :put "WARNING: container veth not found by address. If the container has no internet, allow forward from its veth to WAN in /ip/firewall/filter"
}
:if ([:len [/ip/firewall/filter/find comment=($pfx . "no_wan")]] = 0) do={
  :local first [/ip/firewall/filter/find]
  :if ([:len $first] > 0) do={
    /ip/firewall/filter/add chain=forward action=drop connection-state=new in-interface-list=WAN dst-address=$ip \
      comment=($pfx . "no_wan") place-before=[:pick $first 0]
  } else={
    /ip/firewall/filter/add chain=forward action=drop connection-state=new in-interface-list=WAN dst-address=$ip \
      comment=($pfx . "no_wan")
  }
  :put "+ new connections from WAN to the container are blocked (console and probe from LAN only)"
} else={
  /ip/firewall/filter/set [find comment=($pfx . "no_wan")] dst-address=$ip
}

# Режим BGP: адреса из списка контейнера не уходят в WAN мимо него (см. начало файла). Контейнер узнаём по
# адресу, а не по veth: правило с veth остановленного контейнера RouterOS считает недействительным
:if ([:len [/ip/firewall/filter/find comment=($pfx . "bgp_stop")]] = 0) do={
  :local first [/ip/firewall/filter/find]
  :if ([:len $first] > 0) do={
    /ip/firewall/filter/add chain=forward action=drop src-address=("!" . $ip) out-interface-list=WAN dst-address-list=($alist . "-bgp") \
      src-address-list=("!" . $alist . "-direct") comment=($pfx . "bgp_stop") place-before=[:pick $first 0]
  } else={
    /ip/firewall/filter/add chain=forward action=drop src-address=("!" . $ip) out-interface-list=WAN dst-address-list=($alist . "-bgp") \
      src-address-list=("!" . $alist . "-direct") comment=($pfx . "bgp_stop")
  }
} else={
  /ip/firewall/filter/set [find comment=($pfx . "bgp_stop")] src-address=("!" . $ip) dst-address-list=($alist . "-bgp") src-address-list=("!" . $alist . "-direct")
}

# --- 5a. Режим сервера (выключено): входящий UDP 51821 с WAN -> контейнер:51820 ---
:if ([:len [/ip/firewall/nat/find comment=($pfx . "server_dstnat")]] = 0) do={
  /ip/firewall/nat/add chain=dstnat action=dst-nat in-interface-list=WAN protocol=udp dst-port=51821 \
    to-addresses=$ip to-ports=51820 disabled=yes comment=($pfx . "server_dstnat")
  :local first [/ip/firewall/filter/find comment=($pfx . "no_wan")]
  /ip/firewall/filter/add chain=forward action=accept connection-nat-state=dstnat in-interface-list=WAN dst-address=$ip \
    protocol=udp dst-port=51820 disabled=yes comment=($pfx . "server_accept") place-before=[:pick $first 0]
  :put ("+ server mode rules (" . $pfx . "server_*, disabled)")
} else={
  /ip/firewall/nat/set [find comment=($pfx . "server_dstnat")] to-addresses=$ip
  /ip/firewall/filter/set [find comment=($pfx . "server_accept")] dst-address=$ip
}

# --- 6. IPv6: та же схема для таблицы awg31 (если IPv6 на роутере включён) ---
:if ([:len $ip6] > 0) do={
  :do {
    /ipv6/settings/set forward=yes
    :if ([:len [/ipv6/route/find comment=($pfx . "default")]] = 0) do={
      /ipv6/route/add dst-address=::/0 gateway=$ip6 routing-table=$tbl comment=($pfx . "default")
      /ipv6/route/add blackhole dst-address=::/0 distance=254 routing-table=$tbl comment=($pfx . "bh")
      :put ("+ IPv6 default -> " . $ip6 . " in table " . $tbl . " (+blackhole)")
    } else={
      /ipv6/route/set [find comment=($pfx . "default")] gateway=$ip6
    }
    :if ([:len [/ipv6/firewall/mangle/find comment=($pfx . "mark_conn")]] = 0) do={
      /ipv6/firewall/mangle/add chain=prerouting action=accept src-address=$ip6 comment=($pfx . "accept_container")
      /ipv6/firewall/mangle/add chain=prerouting action=mark-connection connection-mark=no-mark \
        connection-state=new dst-address-type=!local dst-address-list=$alist new-connection-mark=$tbl passthrough=yes \
        comment=($pfx . "mark_conn")
      /ipv6/firewall/mangle/add chain=prerouting action=mark-routing connection-mark=$tbl \
        new-routing-mark=$tbl passthrough=no comment=($pfx . "route")
    } else={
      :if (!$all) do={ /ipv6/firewall/mangle/set [find comment=($pfx . "mark_conn")] dst-address-list=$alist }
    }
    :if ([:len $vif] > 0) do={
      :if ([:len [/ipv6/firewall/mangle/find comment=($pfx . "accept_veth")]] = 0) do={
        /ipv6/firewall/mangle/add chain=prerouting action=accept in-interface=$vif comment=($pfx . "accept_veth")
      } else={
        /ipv6/firewall/mangle/set [find comment=($pfx . "accept_veth")] in-interface=$vif
      }
    }
    :if ([:len $iifl] > 0) do={
      /ipv6/firewall/mangle/set [find comment=($pfx . "mark_conn")] in-interface-list=$iifl
      /ipv6/firewall/mangle/set [find comment=($pfx . "route")] in-interface-list=$iifl
    } else={
      :do { /ipv6/firewall/mangle/set [find comment=($pfx . "mark_conn")] !in-interface-list } on-error={}
      :do { /ipv6/firewall/mangle/set [find comment=($pfx . "route")] !in-interface-list } on-error={}
    }
    :if ([:len [/ipv6/firewall/nat/find comment=($pfx . "nat")]] = 0) do={
      /ipv6/firewall/nat/add chain=srcnat action=masquerade src-address=$ip6 out-interface-list=WAN comment=($pfx . "nat")
    }
    :if ([:len [/ipv6/firewall/filter/find comment=($pfx . "no_wan")]] = 0) do={
      /ipv6/firewall/filter/add chain=forward action=drop connection-state=new in-interface-list=WAN dst-address=$ip6 \
        comment=($pfx . "no_wan")
    }
    :if (!$last) do={
      :foreach c in={"route";"mark_conn";"accept_container";"accept_veth"} do={
        :local id [/ipv6/firewall/mangle/find comment=($pfx . $c)]
        :if ([:len $id] > 0) do={
          :do { /ipv6/firewall/mangle/move numbers=$id destination=[:pick [/ipv6/firewall/mangle/find] 0] } on-error={}
        }
      }
      :local rt6 [:pick [/ipv6/firewall/mangle/find comment=($pfx . "route")] 0]
      :local mk6 [:pick [/ipv6/firewall/mangle/find comment=($pfx . "mark_conn")] 0]
      :local ac6 [:pick [/ipv6/firewall/mangle/find comment=($pfx . "accept_container")] 0]
      :do { /ipv6/firewall/mangle/move numbers=$mk6 destination=$rt6 } on-error={}
      :do { /ipv6/firewall/mangle/move numbers=$ac6 destination=$mk6 } on-error={}
      :local av6 [/ipv6/firewall/mangle/find comment=($pfx . "accept_veth")]
      :if ([:len $av6] > 0) do={ :do { /ipv6/firewall/mangle/move numbers=[:pick $av6 0] destination=$ac6 } on-error={} }
    }
    :put "+ IPv6: route, mangle, NAT and WAN protection"
  } on-error={ :put "IPv6 is unavailable on the router: IPv6 part skipped" }
} else={
  # IPv6 не нужен: убираем то, что прежние версии добавляли, не глядя на настройку роутера
  :local gone 0
  :do {
    :set gone ([:len [/ipv6/firewall/mangle/find comment~("^" . $pfx)]] + [:len [/ipv6/firewall/nat/find comment~("^" . $pfx)]] + [:len [/ipv6/firewall/filter/find comment~("^" . $pfx)]] + [:len [/ipv6/route/find comment~("^" . $pfx)]])
    :if ($gone > 0) do={
      /ipv6/firewall/mangle/remove [find comment~("^" . $pfx)]
      /ipv6/firewall/nat/remove [find comment~("^" . $pfx)]
      /ipv6/firewall/filter/remove [find comment~("^" . $pfx)]
      /ipv6/route/remove [find comment~("^" . $pfx)]
      :put ("- IPv6 is off: removed " . $gone . " IPv6 rules and routes of the container")
    }
  } on-error={}
}

# --- 7. Netwatch по пробе здоровья (выключен; включите, когда туннель заработает) ---
:if ([:len [/tool/netwatch/find comment=($pfx . "health")]] = 0) do={
  /tool/netwatch/add type=http-get host=$ip port=8081 interval=15s disabled=yes comment=($pfx . "health") \
    down-script=("/ip/route/disable [find comment=\"" . $pfx . "default\"]") \
    up-script=("/ip/route/enable [find comment=\"" . $pfx . "default\"]")
  :put ("+ netwatch " . $pfx . "health (disabled=yes)")
} else={
  /tool/netwatch/set [find comment=($pfx . "health")] host=$ip
}

# --- 7a. Кого пускать напрямую, пока VPN не работает ---
# Сами списки ведёт контейнер; пока список direct пуст, скрипты ничего не меняют. Старые соединения шли
# другой дорогой и сами не оживут, поэтому при переключении их разрываем. Имена из правил, которые роутер
# спрашивает у контейнера (FWD), отдаём самому роутеру, только если напрямую пускают всех: иначе
# устройство, которое надо блокировать, узнало бы адреса, которых нет в списке.
:local q "\""
:local m "/ip/firewall/mangle/"
:local al "/ip/firewall/address-list/find list="
:local cut (":if ([:len [" . $al . $q . $alist . "-direct" . $q . "]] > 0) do={ :do { /ip/firewall/connection/remove [find connection-mark=" . $q . $tbl . $q . "] } on-error={} }")
:local ds "[find where type=FWD and comment~\"^awg31\"]"
:local down ($m . "enable [find comment=" . $q . $pfx . "direct" . $q . "]\r\n" . $cut . "\r\n:if (([:len [" . $al . $q . $alist . "-direct" . $q . " address=" . $q . "0.0.0.0/1" . $q . "]] > 0) && ([:len [" . $al . $q . $alist . "-hold" . $q . "]] = 0)) do={ /ip/dns/static/disable " . $ds . " }")
:local up ($m . "disable [find comment=" . $q . $pfx . "direct" . $q . "]\r\n" . $cut . "\r\n/ip/dns/static/enable " . $ds)
# новая проба сразу выполнит нужный скрипт
/tool/netwatch/remove [find comment=($pfx . "direct")]
/tool/netwatch/add type=http-get host=$ip port=8081 interval=15s comment=($pfx . "direct") up-script=$up down-script=$down
# После загрузки роутера Netwatch по умолчанию молчит 5 минут. Старые версии этого поля не знают
:do {
  :local early [:parse "/tool/netwatch/set \$1 startup-delay=1m"]
  $early [/tool/netwatch/find comment=($pfx . "direct")]
} on-error={}

# --- 8. DNS дома ---
# /ip/dns (серверы и DoH роутера) скрипт не меняет. AWG31HOMEDNS "router": запросы клиентов к адресу
# роутера уходят в контейнер правилом dstnat, и он видит имена сайтов. Netwatch держит правило
# включённым, только пока есть живой туннель (проба здоровья отвечает 200); иначе клиентам отвечает
# сам роутер, как раньше. "off": ничего (дома свой DNS-сервер, например AdGuard).
:global AWG31HOMEDNS
:local home ""
:if ([:typeof $AWG31HOMEDNS] = "str") do={ :set home $AWG31HOMEDNS }
# 0.10.0 переключала серверы в /ip/dns: возвращаем прежние и убираем её Netwatch
:do {
  :local nw [/tool/netwatch/find comment=($pfx . "dns")]
  :if ([:len $nw] > 0) do={
    :local back [/tool/netwatch/get [:pick $nw 0] down-script]
    :local was [:tostr [/tool/netwatch/get [:pick $nw 0] host]]
    /tool/netwatch/remove $nw
    :if ([:tostr [/ip/dns/get servers]] = $was) do={
      :local undo [:parse $back]
      $undo
    }
    :put "- DNS of the router: servers and DoH are back as they were before 0.10.0, they are not changed any more"
  }
} on-error={ :put "WARNING: check /ip/dns/print, the previous servers could not be restored" }
:if ($home = "router") do={
  # только с домашних интерфейсов: заданный список, иначе всё, кроме WAN и самого контейнера
  :local src $iifl
  :if ([:len $src] = 0) do={ :set src "!WAN" }
  :local wan [:len [/interface/list/member/find list="WAN"]]
  :if (($src = "!WAN") && ($wan = 0)) do={
    :put "WARNING: home DNS is not set up: interface list WAN is empty, so the rule would also answer the internet. Add the WAN port to the list and run the script again"
  } else={
    :foreach pr in={"udp"; "tcp"} do={
      :local c ($pfx . "dns_" . $pr)
      :if ([:len [/ip/firewall/nat/find comment=$c]] = 0) do={
        /ip/firewall/nat/add chain=dstnat action=dst-nat protocol=$pr dst-port=53 dst-address-type=local in-interface-list=$src \
          to-addresses=$ip disabled=yes comment=$c
      } else={
        /ip/firewall/nat/set [find comment=$c] in-interface-list=$src to-addresses=$ip
      }
      # запросы самого контейнера к роутеру (домашние имена) возвращать ему же нельзя
      /ip/firewall/nat/set [find comment=$c] src-address=("!" . $ip)
      # выше чужих правил для порта 53 (например, redirect на сам роутер)
      :do { /ip/firewall/nat/move numbers=[find comment=$c] destination=[:pick [/ip/firewall/nat/find] 0] } on-error={}
      # контейнер спрашивает у роутера домашние имена (поле в консоли): стандартный firewall это режет
      :local ci ($pfx . "dns_in_" . $pr)
      :if ([:len [/ip/firewall/filter/find comment=$ci]] = 0) do={
        :local first [/ip/firewall/filter/find]
        :if ([:len $first] > 0) do={
          /ip/firewall/filter/add chain=input action=accept protocol=$pr dst-port=53 src-address=$ip comment=$ci place-before=[:pick $first 0]
        } else={
          /ip/firewall/filter/add chain=input action=accept protocol=$pr dst-port=53 src-address=$ip comment=$ci
        }
      } else={
        /ip/firewall/filter/set [find comment=$ci] src-address=$ip
      }
    }
    :local on ("/ip/firewall/nat/enable [find comment~\"^" . $pfx . "dns_\"]")
    :local off ("/ip/firewall/nat/disable [find comment~\"^" . $pfx . "dns_\"]")
    # новая проба сразу выполнит нужный скрипт: правило включится, если VPN уже работает
    /tool/netwatch/remove [find comment=($pfx . "homedns")]
    /tool/netwatch/add type=http-get host=$ip port=8081 interval=15s comment=($pfx . "homedns") up-script=$on down-script=$off
    :do {
      :local early [:parse "/tool/netwatch/set \$1 startup-delay=1m"]
      $early [/tool/netwatch/find comment=($pfx . "homedns")]
    } on-error={}
    :put ("+ home DNS: requests of your devices to the router go to the container while the VPN works (" . $pfx . "dns_udp, " . $pfx . "dns_tcp)")
  }
}
:if ($home = "off") do={
  :if ([:len [/tool/netwatch/find comment=($pfx . "homedns")]] > 0) do={ :put "- home DNS: the router answers your devices itself again" }
  /tool/netwatch/remove [find comment=($pfx . "homedns")]
  /ip/firewall/nat/remove [find comment~("^" . $pfx . "dns_")]
  /ip/firewall/filter/remove [find comment~("^" . $pfx . "dns_in_")]
}

:put "==="
:put "DONE. Add addresses that must go through the VPN like this:"
:put ("  /ip/firewall/address-list/add list=" . $alist . " address=example.com")
:if ([:len $ip6] > 0) do={ :put ("  /ipv6/firewall/address-list/add list=" . $alist . " address=example.com") }
:put ("Netwatch: /tool/netwatch/enable [find comment=\"" . $pfx . "health\"]")
:put ("Check the mangle order: /ip/firewall/mangle/print where comment~\"^" . $pfx . "\" (accept_veth, accept_container, mark_conn, mark_dev, mark_all, back, hold, direct, route)")
:if ($home != "router") do={ :put ("Own DNS server at home (AdGuard, Pi-hole): set its upstream to " . $ip . " and the servers it uses now as fallback; do not change bootstrap") }
:put ("Server mode: /ip/firewall/nat/enable [find comment=\"" . $pfx . "server_dstnat\"]; /ip/firewall/filter/enable [find comment=\"" . $pfx . "server_accept\"]")
}
