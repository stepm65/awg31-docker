# ============================================================================
#  install.rsc — установка awg31 с меню: все настройки видны сразу, любую можно поменять.
#  arm64, arm (ARMv7) и x86_64 (CHR), RouterOS 7.20+.
#
#    /tool/fetch url="https://raw.githubusercontent.com/stepm65/awg31-docker/v0.19.1/routeros/install.rsc" dst-path=install.rsc check-certificate=yes-without-crl; /import install.rsc
#
#  Enter — установить с тем, что показано; номер — поменять строку. Повторный запуск предлагает
#  обновить, изменить настройки или удалить.
#
#  Что делает сам файл: проверяет роутер, спрашивает, сохраняет ответы в /system/script
#  "awg31-settings" и запускает install-container.rsc (он ставит контейнер и правила) или uninstall.rsc.
#  Перед Enter показывает, что изменится на роутере (plan.rsc). После установки спрашивает, работает ли
#  связь: нет ответа 5 минут — роутер сам выключает правила awg31 (:global AWG31NOUNDO true — не надо).
#  Без вопросов (из планировщика, Ansible и т. п.) — install-container.rsc с переменными AWG31*.
#
#  Для проверки другой ветки: :global AWG31SRC "https://raw.githubusercontent.com/<...>/routeros/"
#
#  Команды /container и /interface/veth есть только при установленном пакете container, а без них
#  RouterOS не разбирает весь блок. Поэтому здесь они встречаются только внутри :parse.
# ============================================================================
{
:local ver "0.19.1"
:local src ("https://raw.githubusercontent.com/stepm65/awg31-docker/v" . $ver . "/routeros/")
:global AWG31SRC
:if ([:typeof $AWG31SRC] = "str") do={ :if ([:len $AWG31SRC] > 0) do={ :set src $AWG31SRC } }

# --- Функции (внутри функции внешние локальные переменные не видны) ---
# Вопрос: строка ответа, пустая при Enter. Без терминала /terminal/ask даёт ошибку, и скрипт останавливается.
:local ask do={
  :local a [/terminal/ask prompt=$1]
  :return [:tostr $a]
}
# Дополнить пробелами до ширины $2
:local pad do={
  :local t [:tostr $1]
  :while ([:len $t] < $2) do={ :set t ($t . " ") }
  :return $t
}
# Скачать файл $2 из $1 в $3; не вышло — годится уже лежащий в Files
:local grab do={
  :local ok false
  :do { /tool/fetch url=($1 . $2) dst-path=$3 check-certificate=yes-without-crl; :set ok true } on-error={}
  :delay 1s
  :if (!$ok && ([:len [/file/find name=$3]] > 0)) do={ :put ("could not download " . $2 . ", using " . $3 . " from Files"); :set ok true }
  :return $ok
}
# Подсеть $1 (вида 10.99.0.0/30) занята? Возвращает чужой адрес или пустую строку. $2 — свой интерфейс.
:local busy do={
  :local hit ""
  :local sl [:find $1 "/"]
  :local nl [:tonum [:pick $1 ($sl + 1) [:len $1]]]
  :local na [:toip [:pick $1 0 $sl]]
  :foreach a in=[/ip/address/find where !disabled] do={
    :do {
      :local aif [:tostr [/ip/address/get $a interface]]
      :local adr [:tostr [/ip/address/get $a address]]
      :local asl [:find $adr "/"]
      :local al [:tonum [:pick $adr ($asl + 1) [:len $adr]]]
      :if (($aif != $2) && ($al > 0)) do={
        :if ($al > $nl) do={ :set al $nl }
        :local m (255.255.255.255 << (32 - $al))
        :if (([:toip [:pick $adr 0 $asl]] & $m) = ($na & $m)) do={ :set hit ($adr . " on " . $aif) }
      }
    } on-error={}
  }
  :return $hit
}

# --- Роутер ---
:put ""
:put (" AWG Console " . $ver . " - setup")
:local rosv [:tostr [/system/resource/get version]]
:local arch [:tostr [/system/resource/get architecture-name]]
:local ramMB ([/system/resource/get free-memory] / 1048576)
:local hddMB ([/system/resource/get free-hdd-space] / 1048576)
:put (" " . [:tostr [/system/resource/get board-name]] . ", " . $arch . ", RouterOS " . $rosv . ", free RAM " . $ramMB . " MiB")
:if (!(($arch = "arm64") || ($arch = "arm") || ($arch = "x86_64") || ($arch = "x86"))) do={ :error ("this router (" . $arch . ") cannot run containers: arm64, arm or x86 is required. Nothing was changed") }
:local d1 [:find $rosv "."]
:local maj [:tonum [:pick $rosv 0 $d1]]
:local rest [:pick $rosv ($d1 + 1) [:len $rosv]]
:local cutm 0
:while (($cutm < [:len $rest]) && ([:typeof [:find "0123456789" [:pick $rest $cutm ($cutm + 1)]]] = "num")) do={ :set cutm ($cutm + 1) }
:local min [:tonum [:pick $rest 0 $cutm]]
:if (($maj < 7) || (($maj = 7) && ($min < 20))) do={ :error ("RouterOS " . $rosv . " is too old: 7.20 or newer is required (/system/package/update/install). Nothing was changed") }
:local privOK (($maj > 7) || ($min >= 24))
# Доступные, но не установленные пакеты RouterOS тоже показывает в списке (флаг available)
:local pkg false
:do {
  :local total [:len [/system/package/find where name="container"]]
  :local avail 0
  :do { :set avail [:len [/system/package/find where name="container" available=yes]] } on-error={}
  :set pkg ($total > $avail)
} on-error={}
:local mode false
:do { :set mode ([:tostr [/system/device-mode/get container]] = "true") } on-error={}
:if ($pkg) do={ :put " container package: ok" } else={ :put " container package: missing, will be installed" }
:if ($mode) do={ :put " container mode: ok" } else={ :put " container mode: off, will be turned on (you will press a button)" }
:local v6off true
:do { :set v6off ([:tostr [/ipv6/settings/get disable-ipv6]] = "true") } on-error={}

# --- Текущие настройки: сохранённые меню, иначе то, что видно на роутере, иначе обычные ---
:local known ([:len [/system/script/find name="awg31-settings"]] > 0)
:if ($known) do={
  :do {
    :local saved [:parse [/system/script/get [find name="awg31-settings"] source]]
    $saved
  } on-error={ :set known false }
}
:global AWG31NAME
:global AWG31TABLE
:global AWG31PREFIX
:global AWG31LIST
:global AWG31NET
:global AWG31V6
:global AWG31DNS
:global AWG31PORT
:global AWG31ALL
:global AWG31IIFLIST
:global AWG31HOMEDNS
:global AWG31MEM
:global AWG31PRIVILEGED
:global AWG31TZ
:global AWG31BOOT
:global AWG31DISK
:global AWG31DATADIR
:local s {"name"="awg31"; "table"="awg31"; "prefix"="awg31_"; "alist"="awg31"; "net"="192.168.253.0/30"; "v6"="on"; "dns"="127.0.0.1"; "port"="8443"; "all"=false; "iif"=""; "home"="off"; "mem"="64"; "priv"=true; "tz"="router"; "boot"="yes"; "place"="auto"; "data"=""; "ver"=""; "inst"=false; "wname"=""; "wtable"=""; "wprefix"=""; "renamed"=false}
:if ([:len $AWG31NAME] > 0) do={ :set ($s->"name") $AWG31NAME }
:if ([:len $AWG31TABLE] > 0) do={ :set ($s->"table") $AWG31TABLE }
:if ([:len $AWG31PREFIX] > 0) do={ :set ($s->"prefix") $AWG31PREFIX }
:if ([:len $AWG31NET] > 0) do={ :set ($s->"net") $AWG31NET }
:if ([:len $AWG31V6] > 0) do={ :set ($s->"v6") $AWG31V6 }
:if ([:len $AWG31DNS] > 0) do={ :set ($s->"dns") $AWG31DNS }
:if ([:len $AWG31PORT] > 0) do={ :set ($s->"port") $AWG31PORT }
:if ([:len $AWG31MEM] > 0) do={ :set ($s->"mem") $AWG31MEM }
:if ([:len $AWG31TZ] > 0) do={ :set ($s->"tz") $AWG31TZ }
:if ([:len $AWG31BOOT] > 0) do={ :set ($s->"boot") $AWG31BOOT }
:if ($AWG31HOMEDNS = "router") do={ :set ($s->"home") "router" }
# DNS, который ваши устройства получают по DHCP: сам роутер или отдельный сервер (AdGuard, Pi-hole)
:local dhSelf false
:local dhOther ""
:do {
  :foreach n in=[/ip/dhcp-server/network/find] do={
    :foreach a in=[/ip/dhcp-server/network/get $n dns-server] do={
      :local as [:tostr $a]
      :if ([:len $as] > 0) do={
        :if ([:len [/ip/address/find where address~("^" . $as . "/")]] > 0) do={ :set dhSelf true } else={ :set dhOther $as }
      }
    }
  }
} on-error={}
:if ([:typeof $AWG31PRIVILEGED] = "bool") do={ :set ($s->"priv") $AWG31PRIVILEGED }
:if ([:typeof $AWG31DISK] = "str") do={ :set ($s->"place") $AWG31DISK }
:if ([:len $AWG31DATADIR] > 0) do={ :set ($s->"data") $AWG31DATADIR }
:local inst false
:if ($pkg) do={
  :do {
    :local f [:parse (":return [:len [/container/find name=\"" . ($s->"name") . "\"]]")]
    :set inst ([$f] > 0)
  } on-error={}
}
:if ($inst) do={
  # где лежат образ и данные: от них меню не должно уйти без спроса
  :do {
    :local f [:parse (":return [:tostr [/container/get [find name=\"" . ($s->"name") . "\"] root-dir]]")]
    :local root [$f]
    :if ([:pick $root 0 1] = "/") do={ :set root [:pick $root 1 [:len $root]] }
    :local cut [:find $root "awg31/root"]
    :if (($s->"place") = "auto") do={
      :if ([:typeof $cut] = "num") do={
        :if ($cut = 0) do={ :set ($s->"place") "" } else={ :set ($s->"place") [:pick $root 0 ($cut - 1)] }
      }
      :if (($s->"place") = "flash") do={ :set ($s->"place") "" }
      :if (($s->"place") = "awg31ram") do={ :set ($s->"place") "ram" }
    }
    :local g [:parse (":local r \"\"; :foreach m in=[/container/mounts/find list=\"" . ($s->"name") . "-data\"] do={ :if ([:tostr [/container/mounts/get \$m dst]] = \"/data\") do={ :set r [:tostr [/container/mounts/get \$m src]] } }; :return \$r")]
    :local dsrc [$g]
    :if ([:len $dsrc] > 0) do={ :set ($s->"data") $dsrc }
  } on-error={}
}
:if ([:len $AWG31LIST] > 0) do={ :set ($s->"alist") $AWG31LIST }
:if ([:len $AWG31IIFLIST] > 0) do={ :set ($s->"iif") $AWG31IIFLIST }
:if ([:typeof $AWG31ALL] = "bool") do={ :set ($s->"all") $AWG31ALL }
:if ($inst && !$known) do={
  # установлено прежней версией без меню: список адресов, режим и подсеть читаем из правил роутера
  :if ([:len $AWG31DNS] = 0) do={
    :set ($s->"dns") "1.1.1.1"
    :do {
      :local f [:parse (":return [/container/get [find name=\"" . ($s->"name") . "\"] dns]")]
      :local od ""
      :foreach d in=[$f] do={ :if ([:len $od] = 0) do={ :set od [:tostr $d] } }
      :if ([:len $od] > 0) do={ :set ($s->"dns") $od }
    } on-error={}
  }
  :do {
    :local mk [/ip/firewall/mangle/find comment=(($s->"prefix") . "mark_conn")]
    :if ([:len $mk] > 0) do={
      :local dl [:tostr [/ip/firewall/mangle/get [:pick $mk 0] dst-address-list]]
      :if ([:pick $dl 0 1] = "!") do={ :set ($s->"all") true } else={ :if ([:len $dl] > 0) do={ :set ($s->"alist") $dl } }
      :local il [:tostr [/ip/firewall/mangle/get [:pick $mk 0] in-interface-list]]
      :if (!(($s->"all") && ($il = "LAN"))) do={ :set ($s->"iif") $il }
    }
  } on-error={}
  :do {
    :local ai [/ip/address/find where interface=("veth-" . ($s->"name"))]
    :if ([:len $ai] > 0) do={
      :local ad [:tostr [/ip/address/get [:pick $ai 0] address]]
      :local asl [:find $ad "/"]
      :local al [:tonum [:pick $ad ($asl + 1) [:len $ad]]]
      :if ($al <= 30) do={ :set ($s->"net") ([:tostr ([:toip [:pick $ad 0 $asl]] & (255.255.255.255 << (32 - $al)))] . "/" . $al) }
    }
  } on-error={}
}
:if ($v6off) do={ :set ($s->"v6") "off" }
# Место: диск, на котором есть 100 МиБ, иначе встроенная память, иначе оперативная
:if (($s->"place") = "auto") do={
  :foreach d in=[/disk/find] do={
    :do {
      :if ((($s->"place") = "auto") && ([:tostr [/disk/get $d type]] != "tmpfs") && ([:tonum [/disk/get $d free]] >= 104857600)) do={ :set ($s->"place") [:tostr [/disk/get $d slot]] }
    } on-error={}
  }
  :if (($s->"place") = "auto") do={ :if (($hddMB >= 35) || ($ramMB < 200)) do={ :set ($s->"place") "" } else={ :set ($s->"place") "ram" } }
}
# Подсеть по умолчанию занята — предлагаем свободную
:if (!$inst) do={
  :foreach c in={($s->"net"); "172.31.253.0/30"; "10.253.253.0/30"; "192.168.249.0/30"} do={
    :if ([:len [$busy ($s->"net") ("veth-" . ($s->"name"))]] > 0) do={ :set ($s->"net") $c }
  }
}
# Не выключать правила самому, если на вопрос после установки никто не ответил
:global AWG31NOUNDO
:local undo true
# свой архив вместо образа из реестра: чистка переменных перед установкой не должна его потерять
:global AWG31TAR
:global AWG31KEEPTAR
:local tarfile $AWG31TAR
:local keeptar $AWG31KEEPTAR
:if ([:typeof $AWG31NOUNDO] = "bool") do={ :if ($AWG31NOUNDO) do={ :set undo false } }
# Переключатель в консоли («RouterOS» — «Установка на роутере»): спрашиваем контейнер, пока он на месте.
# Адрес и порт — нынешние, а не из ответов меню: их могут как раз менять. Не ответил — автоотмена есть.
:local asked false
:local askundo do={
  :local ans "on"
  :do {
    :local q "\""
    :local ip ""
    :local f [:parse (":return [/interface/veth/get [find name=" . $q . "veth-" . $1 . $q . "] address]")]
    :foreach e in=[:toarray [$f]] do={
      :local es [:tostr $e]
      :local sl [:find $es "/"]
      :if (([:len $ip] = 0) && ([:typeof $sl] = "num") && ([:typeof [:find $es ":"]] = "nil")) do={ :set ip [:pick $es 0 $sl] }
    }
    :local port ":8443"
    :local g [:parse (":return [:tostr [/container/envs/get [find list=" . $q . $1 . $q . " and key=" . $q . "UI_LISTEN" . $q . "] value]]")]
    :do { :set port [$g] } on-error={}
    :local r [/tool/fetch url=("https://" . $ip . $port . "/router-undo") check-certificate=no output=user as-value]
    :if ([:tostr ($r->"data")] = "off") do={ :set ans "off" }
  } on-error={}
  :return $ans
}
# План изменений считает plan.rsc: один раз скачиваем, дальше запускаем тот же файл
:local planned false
# То, от чего зависят имена объектов: если это поменяли, старые объекты надо убрать
:local was {"name"=($s->"name"); "table"=($s->"table"); "prefix"=($s->"prefix"); "alist"=($s->"alist")}

# --- Что делать ---
:local act "install"
:if ($inst) do={
  :put ""
  :put (" Container " . ($s->"name") . " is already installed. Your settings and profiles are kept.")
  :put "   1  update"
  :put "   2  change settings"
  :put "   3  remove"
  :put "   q  quit"
  :set act ""
  :while ([:len $act] = 0) do={
    :local a [$ask " Choice [1]: "]
    :if (($a = "") || ($a = "1")) do={ :set act "update" }
    :if ($a = "2") do={ :set act "change" }
    :if ($a = "3") do={ :set act "remove" }
    :if ($a = "q") do={ :set act "quit" }
  }
}

# --- Меню настроек ---
:local show true
:while (($act = "install") || ($act = "change") || ($act = "update")) do={
  :if ($show && ($act != "update")) do={
    :local pl ("disk " . ($s->"place"))
    :if (($s->"place") = "") do={ :set pl ("internal, " . $hddMB . " MiB free") }
    :if (($s->"place") = "ram") do={ :set pl "image in RAM, settings on internal storage" }
    :local v6t ($s->"v6")
    :if ($v6off) do={ :set v6t "off (disabled on this router)" }
    :local th "only the address list"
    :if ($s->"all") do={ :set th "all internet traffic" }
    :local fr ($s->"iif")
    :if ([:len $fr] = 0) do={ :if ($s->"all") do={ :set fr "list LAN" } else={ :set fr "any, except the container" } }
    :local hd "not touched"
    :if (($s->"home") = "off") do={
      :if ([:len $dhOther] > 0) do={ :set hd ("not touched; your devices ask " . $dhOther) }
      :if ($dhSelf) do={ :set hd "not touched; your devices ask the router: see 8" }
    } else={ :set hd "requests to the router go to the container" }
    :local cd ($s->"dns")
    :if ($cd = "127.0.0.1") do={ :set cd "own, encrypted (servers: in the console)" }
    :local pr "no"
    :if ($s->"priv") do={ :set pr "yes" }
    :if (!$privOK) do={ :set pr "not available (RouterOS 7.24+)" }
    :local tzt "UTC"
    :if (($s->"tz") = "router") do={ :set tzt [:tostr [/system/clock/get time-zone-name]] }
    :put ""
    :put " PLACE"
    :put ("   1  " . [$pad "Storage" 18] . $pl)
    :put " NETWORK"
    :put ("   2  " . [$pad "Subnet" 18] . ($s->"net"))
    :put ("   3  " . [$pad "IPv6" 18] . $v6t)
    :put ("   4  " . [$pad "DNS of container" 18] . $cd)
    :put ("   5  " . [$pad "Console port" 18] . ($s->"port"))
    :put " TRAFFIC"
    :put ("   6  " . [$pad "Through the VPN" 18] . $th)
    :put ("   7  " . [$pad "From interfaces" 18] . $fr)
    :put ("   8  " . [$pad "Home DNS" 18] . $hd)
    :put " NAMES ON THE ROUTER"
    :put ("   9  " . [$pad "Container, veth" 18] . ($s->"name") . ", veth-" . ($s->"name"))
    :put ("  10  " . [$pad "Address list" 18] . ($s->"alist"))
    :put ("  11  " . [$pad "Routing table" 18] . ($s->"table"))
    :put ("  12  " . [$pad "Comment prefix" 18] . ($s->"prefix"))
    :put " CONTAINER"
    :put ("  13  " . [$pad "Memory limit" 18] . ($s->"mem") . " MiB")
    :put ("  14  " . [$pad "Privileged mode" 18] . $pr)
    :put ("  15  " . [$pad "Time zone" 18] . $tzt)
    :put ("  16  " . [$pad "Start on boot" 18] . ($s->"boot"))
    :put ""
    :put " Number = change, p = show again, Enter = continue, q = quit"
    :set show false
  }
  :local a ""
  :if ($act != "update") do={ :set a [$ask " > "] }
  :local seen false
  :if ($a = "q") do={ :set act "quit"; :set seen true }
  :if ($a = "p") do={ :set show true; :set seen true }

  # 1. Место
  :if ($a = "1") do={
    :set seen true
    :local ids {""}
    :local n 1
    :local note ""
    :if ($hddMB < 35) do={ :set note "  (35 MiB needed)" }
    :put ("   1  internal storage, " . $hddMB . " MiB free" . $note)
    :put "      no USB needed, survives a reboot"
    :set note ""
    :if ($ramMB < 200) do={ :set note "  (200 MiB needed)" }
    :put ("   2  image in RAM, " . $ramMB . " MiB free" . $note)
    :put "      only settings on internal storage; after a reboot the image is downloaded again"
    :set ids ($ids , "ram")
    :set n 2
    :foreach d in=[/disk/find] do={
      :do {
        :if (([:tostr [/disk/get $d type]] != "tmpfs") && ([:len [:tostr [/disk/get $d slot]]] > 0)) do={
          :local fr ([:tonum [/disk/get $d free]] / 1048576)
          :set n ($n + 1)
          :set ids ($ids , [:tostr [/disk/get $d slot]])
          :put ("   " . $n . "  disk " . [:tostr [/disk/get $d slot]] . ", " . $fr . " MiB free")
        }
      } on-error={}
    }
    :local cs [$ask " Where [keep]: "]
    :local c [:tonum $cs]
    :if (([:len $cs] > 0) && ([:typeof $c] != "num")) do={ :put " No such line" }
    :if (([:len $cs] > 0) && ([:typeof $c] = "num")) do={
      :if (($c >= 1) && ($c <= $n)) do={
        :local pick [:pick $ids ($c - 1)]
        :if ((($c = 1) && ($hddMB < 35) && !$inst) || (($c = 2) && ($ramMB < 200) && !$inst)) do={
          :put " Not enough space there"
        } else={
          :set ($s->"place") $pick
          :put " ok"
          :if ($inst && ([:len ($s->"data")] > 0)) do={ :put ("     settings and profiles stay in " . ($s->"data")) }
        }
      } else={ :put " No such line" }
    }
  }

  # 2. Подсеть
  :if ($a = "2") do={
    :set seen true
    :local c [$ask (" Private subnet for the container, /30 or larger [" . ($s->"net") . "]: ")]
    :if ([:len $c] > 0) do={
      :local bad true
      :local sl [:find $c "/"]
      :if ([:typeof $sl] = "num") do={
        :local nl [:tonum [:pick $c ($sl + 1) [:len $c]]]
        :local ni [:toip [:pick $c 0 $sl]]
        :if (([:typeof $ni] = "ip") && ([:typeof $nl] = "num")) do={
          :if (($nl >= 16) && ($nl <= 30)) do={
            :local nb ($ni & (255.255.255.255 << (32 - $nl)))
            :if ((($nb & 255.0.0.0) = 10.0.0.0) || (($nb & 255.240.0.0) = 172.16.0.0) || (($nb & 255.255.0.0) = 192.168.0.0)) do={
              :set bad false
              :local nn ([:tostr $nb] . "/" . $nl)
              :local h [$busy $nn ("veth-" . ($s->"name"))]
              :if ([:len $h] > 0) do={
                :local free ""
                :foreach fc in={"192.168.253.0/30"; "172.31.253.0/30"; "10.253.253.0/30"; "192.168.249.0/30"} do={
                  :if (([:len $free] = 0) && ([:len [$busy $fc ("veth-" . ($s->"name"))]] = 0)) do={ :set free $fc }
                }
                :put (" Busy: " . $h . ". Free: " . $free)
              } else={
                :set ($s->"net") $nn
                :put (" ok  router " . [:tostr ($nb + 1)] . ", container " . [:tostr ($nb + 2)])
              }
            }
          }
        }
      }
      :if ($bad) do={ :put " Expected a private subnet from /16 to /30, like 10.99.0.0/30" }
    }
  }

  # 3. IPv6
  :if ($a = "3") do={
    :set seen true
    :if ($v6off) do={
      :put " IPv6 is disabled on this router (/ipv6/settings), so the container does not use it either"
    } else={
      :if (($s->"v6") = "on") do={ :set ($s->"v6") "off" } else={ :set ($s->"v6") "on" }
      :put (" ok  IPv6 " . ($s->"v6"))
    }
  }

  # 4. DNS контейнера
  :if ($a = "4") do={
    :set seen true
    :put "   own = the container finds names itself: static records, then the encrypted server from the console"
    :put "   or an IPv4 address of a plain DNS server"
    :local c [$ask " DNS for the container itself [keep]: "]
    :if ([:len $c] > 0) do={
      :if ($c = "own") do={ :set ($s->"dns") "127.0.0.1"; :put " ok" } else={
        :if ([:typeof [:toip $c]] = "ip") do={ :set ($s->"dns") $c; :put " ok" } else={ :put " Expected own or an IPv4 address" }
      }
    }
  }

  # 5. Порт консоли
  :if ($a = "5") do={
    :set seen true
    :local c [$ask (" Port of the web console [" . ($s->"port") . "]: ")]
    :if ([:len $c] > 0) do={
      :local pn [:tonum $c]
      :local good false
      :if ([:typeof $pn] = "num") do={ :if (($pn >= 1) && ($pn <= 65535) && ($pn != 53) && ($pn != 8081) && ($pn != 51820)) do={ :set good true } }
      :if ($good) do={ :set ($s->"port") [:tostr $pn]; :put " ok" } else={ :put " Expected 1-65535, except 53, 8081 and 51820 (used by the container)" }
    }
  }

  # 6. Что через VPN
  :if ($a = "6") do={
    :set seen true
    :put "   1  only addresses from the list; the container fills it from your rules"
    :put "   2  all internet traffic of the home network; rules decide what goes directly"
    :local c [$ask " Choice [keep]: "]
    :if ($c = "1") do={ :set ($s->"all") false; :put " ok" }
    :if ($c = "2") do={ :set ($s->"all") true; :put " ok" }
  }

  # 7. С каких интерфейсов
  :if ($a = "7") do={
    :set seen true
    :local ls ""
    :foreach l in=[/interface/list/find] do={ :set ls ($ls . " " . [:tostr [/interface/list/get $l name]]) }
    :put ("   any = every interface except the container; !WAN = all except WAN; or a list:" . $ls)
    :local c [$ask " Take traffic from [keep]: "]
    :if ([:len $c] > 0) do={
      :if ($c = "any") do={ :set ($s->"iif") ""; :put " ok" } else={
        :if ($c ~ "^!\?[A-Za-z0-9_.-]+\$") do={ :set ($s->"iif") $c; :put " ok" } else={ :put " Letters, digits and _ . - only" }
      }
    }
  }

  # 8. DNS дома
  :if ($a = "8") do={
    :set seen true
    :put " Rules by site name work when the container sees DNS requests of your devices"
    :if ($dhSelf) do={ :put "   DHCP gives your devices the address of this router: 2 fits" }
    :if ([:len $dhOther] > 0) do={ :put ("   DHCP gives your devices " . $dhOther . ": a separate server, 1 fits") }
    :put "   1  do not touch DNS; for a separate server (AdGuard, Pi-hole) you set its upstream yourself"
    :put "   2  devices ask the router: their requests go to the container while the VPN works"
    :put "   DNS servers and DoH of the router (IP - DNS) stay as they are in both cases"
    :local c [$ask " Choice [keep]: "]
    :if ($c = "1") do={ :set ($s->"home") "off"; :put " ok" }
    :if ($c = "2") do={ :set ($s->"home") "router"; :put " ok" }
  }

  # 9. Имя контейнера: veth-<имя> — это и имя интерфейса внутри контейнера, предел ядра 15 знаков
  :if ($a = "9") do={
    :set seen true
    :local c [$ask (" Container name, up to 10 characters [" . ($s->"name") . "]: ")]
    :if ([:len $c] > 0) do={
      :if (($c ~ "^[A-Za-z][A-Za-z0-9-]*\$") && ([:len $c] <= 10)) do={ :set ($s->"name") $c; :put (" ok  " . $c . ", veth-" . $c) } else={ :put " Letters, digits and -, up to 10 characters" }
    }
  }

  # 10. Список адресов
  :if ($a = "10") do={
    :set seen true
    :local c [$ask (" Address list name [" . ($s->"alist") . "]: ")]
    :if ([:len $c] > 0) do={
      :if ($c ~ "^[A-Za-z0-9_.-]+\$") do={
        :set ($s->"alist") $c
        :local k [:len [/ip/firewall/address-list/find where list=$c]]
        :if ($k > 0) do={ :put (" ok  the list exists, " . $k . " entries: they will be used") } else={ :put " ok  a new list" }
      } else={ :put " Letters, digits and _ . - only" }
    }
  }

  # 11. Таблица маршрутов
  :if ($a = "11") do={
    :set seen true
    :local c [$ask (" Routing table name [" . ($s->"table") . "]: ")]
    :if ([:len $c] > 0) do={
      :if (($c ~ "^[A-Za-z0-9_.-]+\$") && ($c != "main")) do={
        :if (([:len [/routing/table/find where name=$c]] > 0) && ($c != ($was->"table"))) do={
          :put " This table already exists on the router: choose another name"
        } else={ :set ($s->"table") $c; :put " ok" }
      } else={ :put " Letters, digits and _ . - only" }
    }
  }

  # 12. Начало комментариев
  :if ($a = "12") do={
    :set seen true
    :local c [$ask (" Comment prefix, at least 3 characters [" . ($s->"prefix") . "]: ")]
    :if ([:len $c] > 0) do={
      :if (($c ~ "^[A-Za-z][A-Za-z0-9_: -]*\$") && ([:len $c] >= 3)) do={
        :local k [:len [/ip/firewall/filter/find where comment~("^" . $c)]]
        :if (($k > 0) && ($c != ($was->"prefix"))) do={
          :put (" " . $k . " firewall rules of yours already start with it: choose another one")
        } else={ :set ($s->"prefix") $c; :put (" ok  example: \"" . $c . "nat\"") }
      } else={ :put " Letters, digits, space and _ : - only, the first is a letter" }
    }
  }

  # 13. Память
  :if ($a = "13") do={
    :set seen true
    :local c [$ask (" Memory limit in MiB, 48-1024 [" . ($s->"mem") . "]: ")]
    :if ([:len $c] > 0) do={
      :local mn [:tonum $c]
      :local good false
      :if ([:typeof $mn] = "num") do={ :if (($mn >= 48) && ($mn <= 1024)) do={ :set good true } }
      :if ($good) do={ :set ($s->"mem") [:tostr $mn]; :put " ok" } else={ :put " Expected a number from 48 to 1024" }
    }
  }

  # 14-16. Переключатели
  :if ($a = "14") do={
    :set seen true
    :if ($privOK) do={
      :set ($s->"priv") (!($s->"priv"))
      :if ($s->"priv") do={ :put " ok  privileged" } else={ :put " ok  not privileged; if tunnels do not start, turn it back on" }
    } else={ :put " RouterOS 7.24 or newer is needed" }
  }
  :if ($a = "15") do={
    :set seen true
    :if (($s->"tz") = "router") do={ :set ($s->"tz") "UTC" } else={ :set ($s->"tz") "router" }
    :put (" ok  " . ($s->"tz"))
  }
  :if ($a = "16") do={
    :set seen true
    :if (($s->"boot") = "yes") do={ :set ($s->"boot") "no" } else={ :set ($s->"boot") "yes" }
    :put (" ok  " . ($s->"boot"))
  }

  # Enter: что изменится на роутере, и подтверждение
  :if ($a = "") do={
    :set seen true
    :if (!$planned) do={ :set planned [$grab $src "plan.rsc" "awg31-plan.rsc"] }
    :global AWG31PLANIN $s
    :set ($AWG31PLANIN->"ver") $ver
    :set ($AWG31PLANIN->"inst") $inst
    :set ($AWG31PLANIN->"wname") ($was->"name")
    :set ($AWG31PLANIN->"wtable") ($was->"table")
    :set ($AWG31PLANIN->"wprefix") ($was->"prefix")
    :set ($AWG31PLANIN->"renamed") ($inst && ((($s->"name") != ($was->"name")) || (($s->"table") != ($was->"table")) || (($s->"prefix") != ($was->"prefix")) || (($s->"alist") != ($was->"alist"))))
    :global AWG31PLANOUT ""
    :if ($planned) do={ :do { /import file-name="awg31-plan.rsc" } on-error={} }
    :put ""
    :local more false
    :if ([:typeof $AWG31PLANOUT] = "array") do={
      :set more true
      :put (" WHAT WILL CHANGE ON THE ROUTER   awg31 " . $ver)
      :put ""
      :foreach k,t in={"add"="+ add   "; "change"="~ change"; "remove"="- remove"; "same"="= same  "} do={
        :local n [:tostr ($AWG31PLANOUT->("n" . $k))]
        :while ([:len $n] < 4) do={ :set n (" " . $n) }
        :put ("   " . $t . $n . "  " . ($AWG31PLANOUT->$k))
      }
    } else={ :put " Could not compare the settings with the router: the list of changes is not shown" }
    :put ""
    :if (($s->"place") = "") do={ :put "   Image on internal storage, about 20 MiB; temporary files in RAM" }
    :if (($s->"place") = "ram") do={ :put "   Image in RAM, about 30 MiB; settings on internal storage" }
    :if ((($s->"place") != "") && (($s->"place") != "ram")) do={ :put ("   Image on disk " . ($s->"place") . ", about 20 MiB") }
    :if (($s->"home") = "router") do={ :put "   DNS requests of your devices to the router go to the container while the VPN works" }
    :if ($inst) do={ :put "   The VPN stops for a few minutes. Profiles and settings are kept" }
    :if ($inst && !$asked && ([:typeof $AWG31NOUNDO] != "bool")) do={
      :set asked true
      :if ([$askundo ($was->"name")] = "off") do={ :set undo false }
    }
    :if (!$undo) do={ :put "   Automatic undo is off: if the connection is lost, the rules stay on" }
    :put "   Not touched: IP - DNS and DoH of the router, your own rules"
    :put ""
    :local hint " Enter = apply, q = quit"
    :if ($act != "update") do={ :set hint " Enter = apply, q = back to the settings" }
    :if ($more) do={ :set hint (" d = all lines," . $hint) }
    :put $hint
    :local c "d"
    :while ($c = "d") do={
      :set c [$ask " > "]
      :if (($c = "d") && $more) do={ :foreach l in=($AWG31PLANOUT->"all") do={ :put ("   " . $l) } }
    }
    :if (($c = "") || ($c = "y") || ($c = "Y") || ($c = "yes")) do={
      :if ($act = "install") do={ :set act "go" } else={ :set act "rego" }
    } else={ :if ($act = "update") do={ :set act "quit" } else={ :set show true } }
  }
  :if (!$seen) do={ :put " Type a number from 1 to 16, p, q or just Enter" }
}

# --- Удаление ---
:if ($act = "remove") do={
  :local c [$ask " Remove the container and its rules from the router? [y/N]: "]
  :if (($c = "y") || ($c = "Y") || ($c = "yes")) do={
    :put ""
    :put " Tunnels, keys and settings:"
    :put "   1  keep: a new installation will find them"
    :put "   2  delete everything and leave no traces on the router"
    :local p [$ask " Choice [1]: "]
    :if (($p != "") && ($p != "1") && ($p != "2")) do={ :error "Unknown answer. Nothing was changed" }
    :if ($p = "2") do={
      :put " Tunnels, keys and the console password cannot be restored after that."
      :if ([$ask " Type DELETE to confirm: "] != "DELETE") do={ :error "Not confirmed. Nothing was changed" }
    }
    :if (![$grab $src "uninstall.rsc" "awg31-uninstall.rsc"]) do={ :error "could not download uninstall.rsc: check the internet connection or upload it to Files as awg31-uninstall.rsc" }
    :global AWG31PURGE ($p = "2")
    :global AWG31NAME ($s->"name")
    :global AWG31TABLE ($s->"table")
    :global AWG31PREFIX ($s->"prefix")
    :global AWG31LIST ($s->"alist")
    /import file-name="awg31-uninstall.rsc"
  }
  :set act "quit"
}

# --- Установка, изменение, обновление ---
:if (($act = "go") || ($act = "rego")) do={
  :local flash ""
  :if ([:len [/file/find where name="flash"]] > 0) do={ :set flash "flash/" }
  :local self ($flash . "awg31-install.rsc")
  :local renamed ((($s->"name") != ($was->"name")) || (($s->"table") != ($was->"table")) || (($s->"prefix") != ($was->"prefix")) || (($s->"alist") != ($was->"alist")))
  # всё нужное скачиваем до первого изменения
  :if (![$grab $src "install-container.rsc" $self]) do={ :error ("could not download install-container.rsc: check the internet connection of the router or upload it to Files as " . $self . ". Nothing was changed") }
  :if ($inst && $renamed) do={
    :if (![$grab $src "uninstall.rsc" "awg31-uninstall.rsc"]) do={ :error "could not download uninstall.rsc. Nothing was changed" }
    :put ""
    :put " Names have changed: removing the old rules first (profiles and settings are kept)"
    :set AWG31NAME ($was->"name")
    :set AWG31TABLE ($was->"table")
    :set AWG31PREFIX ($was->"prefix")
    :set AWG31LIST ($was->"alist")
    :global AWG31PURGE false
    :global AWG31KEEPSET true
    /import file-name="awg31-uninstall.rsc"
    :do { /file/remove [find name="awg31-uninstall.rsc"] } on-error={}
  }
  # сохраняем ответы: по ним обновление и удаление найдут свои объекты
  :local txt "# awg31: answers of the installation menu (install.rsc); variables set by hand win\r\n"
  :foreach k,v in={"AWG31NAME"=($s->"name"); "AWG31TABLE"=($s->"table"); "AWG31PREFIX"=($s->"prefix"); "AWG31NET"=($s->"net"); "AWG31V6"=($s->"v6"); "AWG31DNS"=($s->"dns"); "AWG31PORT"=($s->"port"); "AWG31HOMEDNS"=($s->"home"); "AWG31MEM"=($s->"mem"); "AWG31TZ"=($s->"tz"); "AWG31BOOT"=($s->"boot"); "AWG31DISK"=($s->"place"); "AWG31LIST"=($s->"alist"); "AWG31IIFLIST"=($s->"iif"); "AWG31DATADIR"=($s->"data")} do={
    :local cond ("[:typeof \$" . $k . "] != \"str\"")
    :if (($k = "AWG31LIST") || ($k = "AWG31IIFLIST")) do={ :set cond ("[:len \$" . $k . "] = 0") }
    :set txt ($txt . ":global " . $k . "\r\n:if (" . $cond . ") do={ :set " . $k . " \"" . $v . "\" }\r\n")
  }
  :foreach k,v in={"AWG31ALL"=($s->"all"); "AWG31PRIVILEGED"=($s->"priv")} do={
    :set txt ($txt . ":global " . $k . "\r\n:if ([:typeof \$" . $k . "] != \"bool\") do={ :set " . $k . " " . [:tostr $v] . " }\r\n")
  }
  :do { /system/script/remove [find name="awg31-settings"] } on-error={}
  /system/script/add name="awg31-settings" source=$txt comment="awg31: answers of the installation menu"
  # прежние значения этого сеанса не должны перебить сохранённые
  :do { /system/script/environment/remove [find where name~"^AWG31" and name!="AWG31SRC" and name!="AWG31ARMV5" and name!="AWG31NOSUM"] } on-error={}

  :if ($pkg && $mode) do={
    # Автоотмена. Два скрипта: выключить правила и включить обратно. Планировщик ставит
    # install-container.rsc прямо перед правилами роутера, а срок после установки задаём ниже.
    :local px ($s->"prefix")
    :local wascut false
    :if ([:len [/system/script/find name="awg31-rules-on"]] > 0) do={ :set wascut ([:len [/ip/firewall/mangle/find where comment=($px . "mark_conn") and disabled]] > 0) }
    :do { /system/scheduler/remove [find name="awg31-undo"] } on-error={}
    :do { /system/script/remove [find where name="awg31-undo" or name="awg31-rules-on"] } on-error={}
    :local setwan ([:len [/interface/list/member/find list="WAN"]] = 0)
    :local sw do={
      # $1 enable или disable, $2 начало комментариев, $3 наша запись в списке WAN появилась сейчас
      :local w $1
      :local t ("/ip/firewall/mangle/" . $w . " [find comment~\"^" . $2 . "\"]\r\n")
      :set t ($t . ":do { /ipv6/firewall/mangle/" . $w . " [find comment~\"^" . $2 . "\"] } on-error={}\r\n")
      :set t ($t . ":do { /routing/rule/" . $w . " [find comment=\"awg31_bgp\"] } on-error={}\r\n")
      :set t ($t . ":do { /ip/firewall/filter/" . $w . " [find comment=\"" . $2 . "bgp_stop\"] } on-error={}\r\n")
      :set t ($t . ":do { /ip/dns/static/" . $w . " [find comment~\"^awg31\"] } on-error={}\r\n")
      :if ($3) do={ :set t ($t . ":do { /interface/list/member/" . $w . " [find list=\"WAN\" comment=\"awg31: default route interface\"] } on-error={}\r\n") }
      :return $t
    }
    :local toff ("# awg31: turns the rules off, the traffic goes past the VPN\r\n:do { /tool/netwatch/disable [find where comment=\"" . $px . "homedns\" or comment=\"" . $px . "direct\"] } on-error={}\r\n/ip/firewall/nat/disable [find comment~\"^" . $px . "dns_\"]\r\n")
    :set toff ($toff . [$sw "disable" $px $setwan])
    :set toff ($toff . ":log warning \"awg31: the rules \\\"" . $px . "...\\\" are turned off. Traffic goes past the VPN. To turn them on: /system/script/run awg31-rules-on\"\r\n/system/scheduler/remove [find name=\"awg31-undo\"]\r\n")
    :local ton ("# awg31: turns the rules on again after awg31-undo\r\n" . [$sw "enable" $px $setwan])
    :set ton ($ton . "/ip/firewall/mangle/disable [find comment=\"" . $px . "direct\"]\r\n")
    :set ton ($ton . ":do { /tool/netwatch/enable [find where comment=\"" . $px . "homedns\" or comment=\"" . $px . "direct\"] } on-error={}\r\n:log info \"awg31: the rules are turned on\"\r\n:do { /system/script/remove [find name=\"awg31-undo\"] } on-error={}\r\n:do { /system/script/remove [find name=\"awg31-rules-on\"] } on-error={}\r\n")
    :if ($undo) do={
      /system/script/add name="awg31-undo" source=$toff comment="awg31: turns the rules off if nobody answers after the installation"
      /system/script/add name="awg31-rules-on" source=$ton comment="awg31: turns the rules on again"
    }
    :global AWG31UPGRADE $inst
    :if ([:typeof $tarfile] = "str") do={ :global AWG31TAR $tarfile }
    :if ([:typeof $keeptar] = "bool") do={ :global AWG31KEEPTAR $keeptar }
    /import file-name=$self
    :do { /system/script/environment/remove [find where name~"^AWG31" and name!="AWG31SRC"] } on-error={}
    :if ($wascut) do={
      # прошлая установка кончилась автоотменой: правила остались выключенными
      :local again [:parse $ton]
      :if (!$undo) do={ $again } else={
        :local first [:pick $ton 0 [:find $ton ":do { /system/script/remove"]]
        :set again [:parse $first]
        $again
      }
      :put "The rules were turned off after the previous installation: they are on again"
    }
    :if ([:len [/system/scheduler/find name="awg31-undo"]] > 0) do={
      /system/scheduler/remove [find name="awg31-undo"]
      /system/scheduler/add name="awg31-undo" interval=5m on-event=":log warning \"awg31: no answer after the installation\"\r\n/system/script/run awg31-undo" comment="awg31: turns the rules off if nobody answers"
      :put ""
      :put " Done. Can you still reach the router, is the internet still working for you?"
      :if (($s->"all") && !$inst) do={ :put " All traffic goes through the VPN, so there is no internet until you add a tunnel in the console: that is expected" }
      :put ""
      :put (" Type y within 5 minutes. No answer: the rules \"" . $px . "...\" are turned off")
      :put " and the router works as it did without the VPN."
      :local k ""
      :while (($k != "y") && ($k != "n")) do={ :set k [$ask " Keep the changes? [y = keep, n = undo now]: "] }
      :local late ([:len [/system/scheduler/find name="awg31-undo"]] = 0)
      :if ($k = "y") do={
        :if ($late) do={
          /system/script/run awg31-rules-on
          :put " The rules were already turned off, now they are on again"
        } else={
          /system/scheduler/remove [find name="awg31-undo"]
          /system/script/remove [find where name="awg31-undo" or name="awg31-rules-on"]
          :put " Kept"
        }
      } else={
        :if (!$late) do={ /system/script/run awg31-undo }
        :put " The rules are turned off, the traffic goes past the VPN. The container and your settings are kept"
        :put " To turn the rules on: /system/script/run awg31-rules-on"
      }
    } else={ :do { /system/script/remove [find where name="awg31-undo" or name="awg31-rules-on"] } on-error={} }
  } else={
    # Не хватает пакета или режима: остальное доделает планировщик после перезагрузки. Сначала режим
    # (нужен человек у роутера), потом пакет (роутер ставит его сам и перезагружается).
    :local job "# awg31: finishes the installation after a reboot, then removes itself\r\n"
    :set job ($job . ":delay 30s\r\n:local total [:len [/system/package/find where name=\"container\"]]\r\n:local avail 0\r\n")
    :set job ($job . ":do { :set avail [:len [/system/package/find where name=\"container\" available=yes]] } on-error={}\r\n")
    :set job ($job . ":local mode false\r\n:do { :set mode ([:tostr [/system/device-mode/get container]] = \"true\") } on-error={}\r\n")
    :set job ($job . ":local task [/system/scheduler/find name=\"awg31-continue\"]\r\n")
    :set job ($job . ":if (!\$mode) do={ :log warning \"awg31: container mode is off. Run /system/device-mode/update container=yes and press the button; the installation will go on after the reboot\" } else={\r\n")
    :set job ($job . "  :if (\$total > \$avail) do={\r\n    /system/scheduler/remove \$task\r\n    :log info \"awg31: installing\"\r\n    /import file-name=" . $self . "\r\n    :log warning \"awg31: installed. The address and the token: /log/print where message~\\\"SETUP TOKEN\\\"\"\r\n  } else={\r\n")
    :set job ($job . "    :if ([/system/scheduler/get \$task comment] = \"awg31: package requested\") do={\r\n      /system/scheduler/remove \$task\r\n      :log error \"awg31: the container package did not install. Install it by hand (System - Packages) and run install.rsc again\"\r\n    } else={\r\n")
    :set job ($job . "      /system/scheduler/set \$task comment=\"awg31: package requested\"\r\n      :log info \"awg31: installing the container package, the router will reboot\"\r\n      :do { /system/package/update/check-for-updates once } on-error={}\r\n      :delay 15s\r\n      /system/package/enable container\r\n      /system/package/apply-changes\r\n    }\r\n  }\r\n}\r\n")
    :do { /system/scheduler/remove [find name="awg31-continue"] } on-error={}
    :do { /system/script/remove [find name="awg31-continue"] } on-error={}
    /system/script/add name="awg31-continue" source=$job comment="awg31: finishes the installation after a reboot"
    /system/scheduler/add name="awg31-continue" start-time=startup on-event="/system/script/run awg31-continue" comment="awg31: finishes the installation after a reboot"
    :put ""
    :if (!$mode) do={
      :put " The router asks to confirm container mode. Within 5 minutes press its reset or mode button"
      :put " briefly, or unplug it for a few seconds (CHR: power the VM off and on). It will reboot and the"
      :put " installation will go on by itself; a few minutes later see: /log/print where message~\"awg31\""
      :do { /system/device-mode/update container=yes } on-error={ :put " Not confirmed. Run /system/device-mode/update container=yes later: the rest will follow after the reboot" }
    } else={
      :local c [$ask " The router will install the container package and reboot now. Go? [Y/n]: "]
      :if (($c = "") || ($c = "y") || ($c = "Y") || ($c = "yes")) do={
        :put " A few minutes later see: /log/print where message~\"awg31\""
        :execute script="/system/script/run awg31-continue"
      } else={ :put " It will be done at the next reboot. To cancel: /system/scheduler/remove awg31-continue" }
    }
  }
}
:do { /file/remove [find name="awg31-plan.rsc"] } on-error={}
:do { /system/script/environment/remove [find where name="AWG31PLANIN" or name="AWG31PLANOUT"] } on-error={}
:if ($act = "quit") do={ :put " Bye" }
}
