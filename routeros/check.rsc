# ============================================================================
#  check.rsc — проверка установки awg31 на роутере. Только читает настройки, ничего не меняет.
#
#  /tool/fetch url="https://raw.githubusercontent.com/stepm65/awg31-docker/v0.19.1/routeros/check.rsc" dst-path=awg31-check.rsc check-certificate=yes-without-crl; /import awg31-check.rsc
#
#  Строки: [ OK ] всё хорошо, [FAIL] не работает (справа — что сделать), [WARN] стоит посмотреть,
#  [ -- ] сведения, [ ?? ] роутер не ответил на вопрос (другая версия RouterOS).
#  Паролей, ключей и внешних адресов в выводе нет: его можно прислать целиком.
#
#  Имена контейнера, таблицы и списков берутся из ответов меню (/system/script "awg31-settings");
#  если их задавали переменными AWG31NAME, AWG31TABLE, AWG31PREFIX, AWG31LIST, задайте те же.
#  Каждая проверка стоит в своём :do, чтобы незнакомое поле не останавливало остальные.
# ============================================================================

# Без пакета container RouterOS не разобрал бы основной блок: сообщаем об этом раньше.
{
:if ([:len [/system/package/find name="container"]] = 0) do={
  :put "[FAIL]  container package is not installed -> run install.rsc, it installs the package"
  :error "container package is not installed"
}
}

{
:local clean ([:len [/system/script/environment/find where name~"^AWG31"]] = 0)
:if ([:len [/system/script/find name="awg31-settings"]] > 0) do={
  :do {
    :local saved [:parse [/system/script/get [find name="awg31-settings"] source]]
    $saved
  } on-error={}
}
:global AWG31NAME
:local cname "awg31"
:if ([:typeof $AWG31NAME] = "str") do={ :if ([:len $AWG31NAME] > 0) do={ :set cname $AWG31NAME } }
:local vname ("veth-" . $cname)
:global AWG31TABLE
:local tbl "awg31"
:if ([:typeof $AWG31TABLE] = "str") do={ :if ([:len $AWG31TABLE] > 0) do={ :set tbl $AWG31TABLE } }
:global AWG31PREFIX
:local pfx "awg31_"
:if ([:typeof $AWG31PREFIX] = "str") do={ :if ([:len $AWG31PREFIX] > 0) do={ :set pfx $AWG31PREFIX } }
:global AWG31LIST
:local alist "awg31"
:if ([:typeof $AWG31LIST] = "str") do={ :if ([:len $AWG31LIST] > 0) do={ :set alist $AWG31LIST } }
:global AWG31HOMEDNS
:local home "off"
:if ([:typeof $AWG31HOMEDNS] = "str") do={ :if ($AWG31HOMEDNS = "router") do={ :set home "router" } }
:local ver "0.19.1"
:local image "ghcr.io/stepm65/awg31-docker:0.19.1"
:local fail 0
:local warn 0
:local skip 0

:put ("awg31 check " . $ver . "   RouterOS " . [/system/resource/get version] . "   " . [/system/resource/get architecture-name] . "   " . [/system/resource/get board-name])

# --- Контейнер ---
:local found false
:local running false
:do {
  :foreach r in=[/container/print as-value where name=$cname] do={
    :set found true
    :set running true
    :local tag ""
    :local priv "no"
    :foreach k in={"stopped"; "downloading/extracting"; "download/extract failed"} do={
      :if ([:typeof ($r->$k)] != "nil") do={ :if ([:tostr ($r->$k)] = "true") do={ :set running false } }
    }
    :if ([:typeof ($r->"tag")] != "nil") do={ :set tag [:tostr ($r->"tag")] }
    # в print этого свойства нет, есть только в get
    :do { :if ([:tostr [/container/get [find name=$cname] privileged]] = "true") do={ :set priv "yes" } } on-error={ :set priv "unknown" }
    :if ($running) do={
      :put ("[ OK ]  container " . $cname . " is running, privileged: " . $priv)
    } else={
      :put ("[FAIL]  container " . $cname . " is not running -> /container/start " . $cname . ", then /log/print where topics~\"container\"")
      :set fail ($fail + 1)
    }
    :if ($tag = $image) do={ :put ("[ OK ]  image " . $tag) } else={ :put ("[ -- ]  image " . $tag . " (this script is for " . $ver . ")") }
  }
  :if (!$found) do={
    :put ("[FAIL]  container " . $cname . " not found -> run install.rsc")
    :set fail ($fail + 1)
  }
} on-error={ :put "[ ?? ]  container state"; :set skip ($skip + 1) }

# --- Автоотмена после установки ---
:do {
  :if ([:len [/system/script/find name="awg31-rules-on"]] > 0) do={
    :if ([:len [/system/scheduler/find name="awg31-undo"]] > 0) do={
      :put ("[WARN]  the installation menu waits for your answer: without it the rules \"" . $pfx . "...\" will be turned off")
      :set warn ($warn + 1)
    } else={
      :put ("[FAIL]  the rules \"" . $pfx . "...\" were turned off after the installation, nobody answered -> /system/script/run awg31-rules-on")
      :set fail ($fail + 1)
    }
  }
} on-error={ :put "[ ?? ]  undo after the installation"; :set skip ($skip + 1) }

# --- Адрес контейнера ---
:local ip ""
:do {
  :foreach vn in={$vname; "veth-app-awg31"} do={
    :if ([:len $ip] = 0) do={
      :local vid [/interface/veth/find where name=$vn]
      :if ([:len $vid] > 0) do={
        :set vname $vn
        :foreach e in=[:toarray [/interface/veth/get [:pick $vid 0] address]] do={
          :local sl [:find $e "/"]
          :if (([:len $ip] = 0) && ([:typeof $sl] = "num") && ([:typeof [:find $e ":"]] = "nil")) do={ :set ip [:pick $e 0 $sl] }
        }
      }
    }
  }
} on-error={}
:if ([:len $ip] = 0) do={
  :put ("[FAIL]  interface " . $vname . " not found -> run install.rsc")
  :set fail ($fail + 1)
  :set ip "192.168.253.2"
} else={ :put ("[ OK ]  " . $vname . ", container address " . $ip) }
:if ($running) do={
  :do {
    # первые секунд десять после запуска контейнер ещё не отвечает
    :local pong 0
    :local tries 0
    :while (($pong = 0) && ($tries < 10)) do={
      :if ($tries > 0) do={ :delay 1s }
      :set pong [/ping address=$ip count=1]
      :set tries ($tries + 1)
    }
    :if ($pong > 0) do={ :put "[ OK ]  the container answers ping" } else={
      :put "[FAIL]  the container does not answer ping -> /container/print, /log/print"
      :set fail ($fail + 1)
    }
  } on-error={ :put "[ ?? ]  ping"; :set skip ($skip + 1) }
  # проба здоровья отвечает 200, только когда есть рабочий туннель
  :do {
    /tool/fetch url=("http://" . $ip . ":8081/healthz") output=none
    :put "[ OK ]  VPN works: the health probe on port 8081 answers"
  } on-error={
    :put "[WARN]  the health probe on port 8081 does not answer: no working tunnel yet? -> console, Tunnels"
    :set warn ($warn + 1)
  }
}

# --- Списки интерфейсов ---
:do {
  :if ([:len [/interface/list/member/find list="WAN"]] = 0) do={
    :put "[FAIL]  interface list WAN is empty: the container has no internet -> /interface/list/member/add list=WAN interface=<your WAN port>"
    :set fail ($fail + 1)
  } else={ :put "[ OK ]  interface list WAN is not empty" }
  :if ([:len [/interface/list/member/find list="LAN"]] = 0) do={
    :put "[WARN]  interface list LAN is empty: \"All traffic\" will not work -> /interface/list/member/add list=LAN interface=<your bridge>"
    :set warn ($warn + 1)
  } else={ :put "[ OK ]  interface list LAN is not empty" }
  :foreach l in={"WAN"; "LAN"} do={
    :if ([:len [/interface/list/member/find list=$l interface=$vname]] > 0) do={
      :put ("[FAIL]  " . $vname . " must not be in the list " . $l . " -> /interface/list/member/remove [find list=" . $l . " interface=" . $vname . "]")
      :set fail ($fail + 1)
    }
  }
} on-error={ :put "[ ?? ]  interface lists"; :set skip ($skip + 1) }

# --- Таблица и маршруты ---
:do {
  :local rid [/ip/route/find comment=($pfx . "default")]
  :if ([:len $rid] = 0) do={
    :put ("[FAIL]  no route in table " . $tbl . " -> run router-setup.rsc")
    :set fail ($fail + 1)
  } else={
    :local gw [:tostr [/ip/route/get [:pick $rid 0] gateway]]
    :local act [:len [/ip/route/find where comment=($pfx . "default") active]]
    :if (($gw = $ip) && ($act > 0)) do={ :put ("[ OK ]  table " . $tbl . ": default -> " . $gw) } else={
      :put ("[FAIL]  table " . $tbl . ": default -> " . $gw . ", active: " . $act . ", the container is " . $ip . " -> run router-setup.rsc; if active is 0, check netwatch " . $pfx . "health")
      :set fail ($fail + 1)
    }
  }
  :if ([:len [/ip/route/find comment=($pfx . "bh")]] = 0) do={
    :put ("[WARN]  no blackhole route in table " . $tbl . ": traffic may leave past the VPN when the container is off -> run router-setup.rsc")
    :set warn ($warn + 1)
  } else={ :put "[ OK ]  blackhole route is in place" }
} on-error={ :put "[ ?? ]  routes"; :set skip ($skip + 1) }

# --- mangle: есть, включены, в нужном порядке ---
:do {
  :local want {"accept_veth"; "accept_container"; "mark_conn"; "mark_dev"; "mark_all"; "back"; "hold"; "direct"; "route"}
  :local missing ""
  :local off ""
  :local order true
  # без служебных правил самого роутера (счётчик fasttrack стоит первым)
  :local all [/ip/firewall/mangle/find where dynamic=no]
  :local prev -1
  :local first -1
  :foreach c in=$want do={
    :local id [/ip/firewall/mangle/find comment=($pfx . $c)]
    :if ([:len $id] = 0) do={ :set missing ($missing . " " . $c) } else={
      :local n 0
      :local at -1
      :foreach a in=$all do={
        :if ($a = [:pick $id 0]) do={ :set at $n }
        :set n ($n + 1)
      }
      :if ($first < 0) do={ :set first $at }
      :if ($at <= $prev) do={ :set order false }
      :set prev $at
      # direct включает Netwatch, пока VPN не работает
      :if (($c != "direct") && ([:tostr [/ip/firewall/mangle/get [:pick $id 0] disabled]] = "true")) do={ :set off ($off . " " . $c) }
    }
  }
  :if ([:len $missing] > 0) do={ :put ("[FAIL]  mangle rules missing:" . $missing . " -> run router-setup.rsc"); :set fail ($fail + 1) }
  :if ([:len $off] > 0) do={ :put ("[FAIL]  mangle rules disabled:" . $off . " -> enable them in /ip/firewall/mangle"); :set fail ($fail + 1) }
  :if (!$order) do={ :put "[FAIL]  mangle rules are in the wrong order -> run router-setup.rsc"; :set fail ($fail + 1) }
  :if (([:len $missing] = 0) && ([:len $off] = 0) && $order) do={ :put "[ OK ]  mangle rules: all 9 in the right order" }
  :if ($first > 0) do={ :put ("[WARN]  other mangle rules above ours: " . $first . ". They may take the traffic first -> run router-setup.rsc"); :set warn ($warn + 1) }
} on-error={ :put "[ ?? ]  mangle rules"; :set skip ($skip + 1) }
:do {
  :foreach c in={"mark_conn"; "mark_dev"; "mark_all"; "route"} do={
    :local id [/ip/firewall/mangle/find comment=($pfx . $c)]
    :if ([:len $id] > 0) do={ :put ("[ -- ]  packets, " . $c . ": " . [:tostr [/ip/firewall/mangle/get [:pick $id 0] packets]]) }
  }
} on-error={ :put "[ ?? ]  packet counters"; :set skip ($skip + 1) }

# --- Кого пускать напрямую, пока VPN не работает ---
:do {
  :local d [:len [/ip/firewall/address-list/find list=($alist . "-direct")]]
  :if ([:len [/tool/netwatch/find comment=($pfx . "direct")]] = 0) do={
    :put ("[FAIL]  no netwatch probe " . $pfx . "direct -> run router-setup.rsc")
    :set fail ($fail + 1)
  } else={
    :if ($d = 0) do={ :put "[ OK ]  without the VPN: the traffic of the rules is blocked" } else={ :put "[ OK ]  without the VPN: some or all devices go directly (chosen in the console)" }
    :if ([:len [/ip/firewall/mangle/find where comment=($pfx . "direct") and !disabled]] > 0) do={ :put "[ -- ]  the probe says there is no working tunnel now" }
  }
} on-error={ :put "[ ?? ]  probe for the time without the VPN"; :set skip ($skip + 1) }

# --- fasttrack, NAT и правила firewall ---
:do {
  :local bad 0
  :foreach f in=[/ip/firewall/filter/find where action=fasttrack-connection] do={
    :if ([:tostr [/ip/firewall/filter/get $f disabled]] != "true") do={
      :if ([:tostr [/ip/firewall/filter/get $f connection-mark]] != "no-mark") do={ :set bad ($bad + 1) }
    }
  }
  :if ($bad > 0) do={
    :put "[FAIL]  fasttrack takes VPN connections past the container -> run router-setup.rsc"
    :set fail ($fail + 1)
  } else={ :put "[ OK ]  fasttrack does not touch VPN connections" }
} on-error={ :put "[ ?? ]  fasttrack"; :set skip ($skip + 1) }
:do {
  :local missing ""
  :if ([:len [/ip/firewall/nat/find where comment=($pfx . "nat") and !disabled]] = 0) do={ :set missing ($missing . " nat") }
  :foreach c in={"icmp"; "out"; "api"; "bgp_stop"; "no_wan"} do={
    :if ([:len [/ip/firewall/filter/find where comment=($pfx . $c) and !disabled]] = 0) do={ :set missing ($missing . " " . $c) }
  }
  :if ([:len $missing] > 0) do={
    :put ("[FAIL]  firewall rules missing or disabled:" . $missing . " -> run router-setup.rsc")
    :set fail ($fail + 1)
  } else={ :put "[ OK ]  NAT and firewall rules of the container" }
} on-error={ :put "[ ?? ]  firewall rules"; :set skip ($skip + 1) }

# --- Списки адресов ---
:do {
  :if ([:len [/ip/firewall/address-list/find list="awg31-local"]] < 7) do={
    :put "[FAIL]  list awg31-local is incomplete: home addresses may go to the container -> run router-setup.rsc"
    :set fail ($fail + 1)
  } else={ :put "[ OK ]  list awg31-local" }
  :local n [:len [/ip/firewall/address-list/find list=$alist]]
  :put ("[ -- ]  addresses: " . $alist . " " . $n . ", " . $alist . "-dev " . [:len [/ip/firewall/address-list/find list=($alist . "-dev")]] . ", " . $alist . "-all " . [:len [/ip/firewall/address-list/find list=($alist . "-all")]] . ", " . $alist . "-bgp " . [:len [/ip/firewall/address-list/find list=($alist . "-bgp")]])
} on-error={ :put "[ ?? ]  address lists"; :set skip ($skip + 1) }

# --- Связь консоли с роутером (REST API) ---
:do {
  # пока консоль подключена, RouterOS показывает и вторую, временную строку с тем же именем
  :local off false
  :foreach id in=[/ip/service/find where name="www-ssl"] do={ :if ([:tostr [/ip/service/get $id disabled]] = "true") do={ :set off true } }
  :if ($off) do={
    :put "[WARN]  service www-ssl is off: the console cannot fill the address lists -> console, RouterOS"
    :set warn ($warn + 1)
  } else={ :put "[ OK ]  service www-ssl is on" }
} on-error={ :put "[ ?? ]  service www-ssl"; :set skip ($skip + 1) }

# --- DNS дома (только если выбран) ---
:if ($home = "router") do={
  :do {
    :local n [:len [/ip/firewall/nat/find where comment~("^" . $pfx . "dns_") and !disabled]]
    :if ([:len [/tool/netwatch/find comment=($pfx . "homedns")]] = 0) do={
      :put "[FAIL]  home DNS: no netwatch probe -> run router-setup.rsc"
      :set fail ($fail + 1)
    } else={
      :if ($n = 2) do={ :put "[ OK ]  home DNS: requests go to the container" } else={
        :put "[WARN]  home DNS: rules are off, the router answers itself (the VPN is not working or has just started)"
        :set warn ($warn + 1)
      }
    }
  } on-error={ :put "[ ?? ]  home DNS"; :set skip ($skip + 1) }
}

# --- IPv6 ---
:do {
  :if ([:tostr [/ipv6/settings/get disable-ipv6]] = "true") do={ :put "[ -- ]  IPv6 is off on the router" } else={
    :put ("[ -- ]  IPv6 is on, mangle rules of the container: " . [:len [/ipv6/firewall/mangle/find comment~("^" . $pfx)]])
  }
} on-error={ :put "[ -- ]  IPv6: not available" }

:put ("Result: " . $fail . " fail, " . $warn . " warning, " . $skip . " not checked")
# переменные из сохранённых ответов за собой убираем, заданные вручную остаются
:if ($clean) do={ :do { /system/script/environment/remove [find where name~"^AWG31"] } on-error={} }
}
