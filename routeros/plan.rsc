# ============================================================================
#  plan.rsc — что изменит установка: сравнивает роутер с тем, что сделают install-container.rsc и
#  router-setup.rsc. Сам ничего не меняет.
#
#  Его запускает меню install.rsc: ответы передаёт в глобальном наборе AWG31PLANIN, а строки для
#  экрана забирает из AWG31PLANOUT ("add", "change", "remove", "same" — сводка, "all" — все строки).
#
#  Правишь router-setup.rsc или install-container.rsc — поправь и здесь: scripts/test-rsc-sim.py
#  сравнивает обещанное с тем, что на самом деле появилось, изменилось и пропало.
#
#  Команды пакета container встречаются только внутри :parse: без пакета RouterOS их не разбирает.
# ============================================================================
{
:global AWG31PLANIN
:local s $AWG31PLANIN
:local ver ($s->"ver")
:local cname ($s->"name")
:local vname ("veth-" . $cname)
:local pfx ($s->"prefix")
:local tbl ($s->"table")
:local alist ($s->"alist")
:local all ($s->"all")
:local v6 (($s->"v6") = "on")
:local home ($s->"home")
:local place ($s->"place")
# имена поменяли: старое убирается целиком, новое ставится заново
:local fresh ($s->"renamed")

# Строка плана: $1 меню, $2 имя, $3 условие поиска, $4 свойства, $5 — считать, что объекта нет.
# "+" объекта нет, "~" есть, но свойства другие, "=" всё как надо.
:local chk do={
  :local ids ""
  :local head $1
  :while ([:len $head] < 28) do={ :set head ($head . " ") }
  :set head ($head . $2)
  :if (!$5) do={
    :do {
      :local f [:parse (":return [" . $1 . "/find where " . $3 . "]")]
      :set ids [$f]
    } on-error={ :set ids "" }
  }
  :local res ("+ " . $head)
  :if ([:len $ids] > 0) do={
    :local id [:pick $ids 0]
    :local diff ""
    :foreach k,v in=$4 do={
      :local was ""
      :do {
        :local g [:parse (":return [:tostr [" . $1 . "/get \$1 " . $k . "]]")]
        :set was [$g $id]
      } on-error={ :set was "" }
      # адрес одного узла RouterOS может показать с маской
      :if ([:len $was] > 3) do={ :if ([:pick $was ([:len $was] - 3) [:len $was]] = "/32") do={ :set was [:pick $was 0 ([:len $was] - 3)] } }
      :if ([:len $was] > 4) do={ :if ([:pick $was ([:len $was] - 4) [:len $was]] = "/128") do={ :set was [:pick $was 0 ([:len $was] - 4)] } }
      :local now [:tostr $v]
      :if ($was != $now) do={
        :if ([:len $was] = 0) do={ :set was "any" }
        :if ([:len $now] = 0) do={ :set now "any" }
        :set diff ($diff . "  " . $k . ": " . $was . " -> " . $now)
      }
    }
    :if ([:len $diff] > 0) do={ :set res ("~ " . $head . $diff) } else={ :set res ("= " . $head) }
  }
  :return $res
}
# Сколько в меню $1 строк, подходящих под условие $2
:local cnt do={
  :local n 0
  :do {
    :local f [:parse (":return [:len [" . $1 . "/find where " . $2 . "]]")]
    :set n [$f]
  } on-error={ :set n 0 }
  :return $n
}
:local out [:toarray ""]
:local none [:toarray ""]
:local q "\""

# --- Адреса, как в install-container.rsc ---
:local net ($s->"net")
:local sl [:find $net "/"]
:local nlen [:tonum [:pick $net ($sl + 1) [:len $net]]]
:local nb ([:toip [:pick $net 0 $sl]] & (255.255.255.255 << (32 - $nlen)))
:local rip [:tostr ($nb + 1)]
:local ip [:tostr ($nb + 2)]
:local ula do={
  :local a [:find $1 "."]
  :local b [:find $1 "." ($a + 1)]
  :local c [:find $1 "." ($b + 1)]
  :return ("fd00:" . [:pick $1 0 $a] . ":" . [:pick $1 ($a + 1) $b] . ":" . [:pick $1 ($b + 1) $c] . "::" . [:pick $1 ($c + 1) [:len $1]])
}
:local ip6 [$ula $ip]
:local rip6 [$ula $rip]
:local iifl ""
:if ($all) do={ :set iifl "LAN" }
:if ([:len ($s->"iif")] > 0) do={ :set iifl ($s->"iif") }

# --- Старые имена ---
:if ($fresh) do={
  :local wp ($s->"wprefix")
  :local cond ("comment~" . $q . "^" . $wp . $q)
  :foreach m in={"/ip/firewall/mangle"; "/ip/firewall/nat"; "/ip/firewall/filter"; "/ip/route"; "/ipv6/firewall/mangle"; "/ipv6/firewall/nat"; "/ipv6/firewall/filter"; "/ipv6/route"; "/tool/netwatch"} do={
    :local n [$cnt $m $cond]
    :if ($n > 0) do={ :set out ($out , ("- " . $m . "  " . $wp . "...  " . $n . " with the old names")) }
  }
  :set out ($out , ("- /routing/table  " . ($s->"wtable")))
  :set out ($out , ("- /interface/veth  veth-" . ($s->"wname") . " and its addresses"))
}

# --- Контейнер ---
:if ($s->"inst") do={
  :local was "installed now"
  :do {
    :local f [:parse (":return [:tostr [/container/get [find name=" . $q . ($s->"wname") . $q . "] tag]]")]
    :local tag [$f]
    :local cut [:find $tag "awg31-docker:"]
    :if ([:typeof $cut] = "num") do={ :set was [:pick $tag ($cut + 13) [:len $tag]] }
  } on-error={}
  :set out ($out , ("- /container                  " . ($s->"wname") . ", image " . $was))
}
:set out ($out , ("+ /container                  " . $cname . ", image " . $ver))
:local want ($ip . "/" . $nlen)
:if ($v6) do={ :set want ($want . "," . $ip6 . "/64") }
:local vl ("+ /interface/veth             " . $vname . ", " . $want)
:if (!$fresh) do={
  :do {
    :local f [:parse (":return [/interface/veth/get [find name=" . $q . $vname . $q . "] address]")]
    :local cur ""
    :foreach e in=[:toarray [$f]] do={
      :if ([:len $cur] > 0) do={ :set cur ($cur . ",") }
      :set cur ($cur . [:tostr $e])
    }
    :if ([:len $cur] > 0) do={
      :if ($cur = $want) do={ :set vl ("= /interface/veth             " . $vname) } else={ :set vl ("~ /interface/veth             " . $vname . "  address: " . $cur . " -> " . $want) }
    }
  } on-error={}
}
:set out ($out , $vl)
:local cond ("interface=" . $q . $vname . $q)
:local p {"address"=($rip . "/" . $nlen)}
:set out ($out , [$chk "/ip/address" $vname $cond $p $fresh])
:if ($v6) do={
  :set cond ("interface=" . $q . $vname . $q . " and dynamic=no")
  :set p {"address"=($rip6 . "/64")}
  :set out ($out , [$chk "/ipv6/address" $vname $cond $p $fresh])
}
# настройки контейнера: список пересоздаётся всегда, показываем только то, что станет другим
:local tz "UTC"
:if (($s->"tz") = "router") do={ :do { :set tz [:tostr [/system/clock/get time-zone-name]] } on-error={} }
:local v6env "off"
:if ($v6) do={ :set v6env "on" }
:local envs {"TZ"=$tz; "UI_LISTEN"=(":" . ($s->"port")); "AWG_ENABLE_IPV6"=$v6env; "GOMEMLIMIT"=(($s->"mem") . "MiB"); "ROUTER_CONTAINER"=$cname; "ROUTER_LIST"=$alist; "ROUTER_PREFIX"=$pfx; "ROUTER_TABLE"=$tbl}
:local el "= "
:local ed ""
:set cond ("list=" . $q . $cname . $q)
:if ($fresh || ([$cnt "/container/envs" $cond] = 0)) do={ :set el "+ " } else={
  :foreach k,v in=$envs do={
    :local ec ("list=" . $q . $cname . $q . " and key=" . $q . $k . $q)
    :local ep {"value"=$v}
    :local r [$chk "/container/envs" $k $ec $ep false]
    :if ([:pick $r 0 1] = "+") do={ :set ed ($ed . "  " . $k . ": none -> " . $v) }
    :if ([:pick $r 0 1] = "~") do={
      :local at [:find $r "value: "]
      :set ed ($ed . "  " . $k . ": " . [:pick $r ($at + 7) [:len $r]])
    }
  }
  :if ([:len $ed] > 0) do={ :set el "~ " }
}
:set out ($out , ($el . "/container/envs             " . $cname . $ed))
:set cond ("list=" . $q . $cname . "-data" . $q)
:set out ($out , [$chk "/container/mounts" ($cname . "-data") $cond $none $fresh])
:if (($place = "") || ($place = "ram")) do={
  :set cond ("slot=" . $q . "awg31ram" . $q)
  :set out ($out , [$chk "/disk" "awg31ram" $cond $none false])
}
:set cond ("name=" . $q . "awg31-boot" . $q)
:if (($place = "ram") && (($s->"boot") = "yes")) do={ :set out ($out , [$chk "/system/scheduler" "awg31-boot" $cond $none false]) } else={
  :if ([$cnt "/system/scheduler" $cond] > 0) do={ :set out ($out , "- /system/scheduler           awg31-boot") }
}
:set cond ("name=" . $q . "awg31-settings" . $q)
:set out ($out , [$chk "/system/script" "awg31-settings" $cond $none false])

# --- Списки ---
:local miss 0
:foreach n in={"10.0.0.0/8"; "172.16.0.0/12"; "192.168.0.0/16"; "100.64.0.0/10"; "169.254.0.0/16"; "224.0.0.0/4"; "127.0.0.0/8"} do={
  :if ($fresh || ([:len [/ip/firewall/address-list/find list="awg31-local" address=$n]] = 0)) do={ :set miss ($miss + 1) }
}
:if ($miss > 0) do={ :set out ($out , ("+ /ip/firewall/address-list   awg31-local, " . $miss . " private networks")) } else={ :set out ($out , "= /ip/firewall/address-list   awg31-local") }
:foreach l in={"WAN"; "LAN"} do={
  :if ([:len [/interface/list/find name=$l]] = 0) do={ :set out ($out , ("+ /interface/list             " . $l)) }
}
:local wanOK ([:len [/interface/list/member/find list="WAN"]] > 0)
:if (!$wanOK) do={
  :local wif ""
  :do {
    :foreach r in=[/ip/route/find where dst-address="0.0.0.0/0" active routing-table="main"] do={
      :if ([:len $wif] = 0) do={
        :local g [:tostr [/ip/route/get $r immediate-gw]]
        :local at [:find $g "%"]
        :if ([:typeof $at] = "num") do={ :set g [:pick $g ($at + 1) [:len $g]] }
        :if ([:len [/interface/find name=$g]] > 0) do={ :set wif $g }
      }
    }
  } on-error={}
  :if (([:len $wif] > 0) && ([:len [/interface/list/member/find list="LAN" interface=$wif]] = 0)) do={
    :set wanOK true
    :set out ($out , ("+ /interface/list/member      WAN: " . $wif))
  }
}
:if (([:len $iifl] > 0) && ($iifl != "LAN") && ($iifl != "WAN")) do={
  :if (([:pick $iifl 0 1] != "!") && ([:len [/interface/list/find name=$iifl]] = 0)) do={ :set out ($out , ("+ /interface/list             " . $iifl)) }
}

# --- Таблица, маршруты, fasttrack ---
:set cond ("name=" . $q . $tbl . $q)
:set out ($out , [$chk "/routing/table" $tbl $cond $none $fresh])
:set cond ("comment=" . $q . $pfx . "default" . $q)
:set p {"gateway"=$ip}
:set out ($out , [$chk "/ip/route" ($pfx . "default") $cond $p $fresh])
:set cond ("comment=" . $q . $pfx . "bh" . $q)
:set out ($out , [$chk "/ip/route" ($pfx . "bh") $cond $none $fresh])
:foreach id in=[/ip/firewall/filter/find where action=fasttrack-connection] do={
  :local cm ""
  :do { :set cm [:tostr [/ip/firewall/filter/get $id connection-mark]] } on-error={}
  :if ($cm = "no-mark") do={ :set out ($out , "= /ip/firewall/filter         fasttrack") } else={ :set out ($out , "~ /ip/firewall/filter         fasttrack  connection-mark: any -> no-mark") }
}

# --- mangle: порядок как в router-setup.rsc ---
:local m "/ip/firewall/mangle"
:local dal $alist
:if ($all) do={ :set dal "!awg31-local" }
:local iall $iifl
:if ([:len $iall] = 0) do={ :set iall "LAN" }
:local rows {"accept_veth"={"in-interface"=$vname}; "accept_container"={"src-address"=$ip}; "mark_conn"={"dst-address-list"=$dal; "in-interface-list"=$iifl}; "mark_dev"={"src-address-list"=($alist . "-dev"); "in-interface-list"=$iifl}; "mark_all"={"src-address-list"=($alist . "-all"); "in-interface-list"=$iall}; "back"={"in-interface-list"="WAN"}; "hold"={"src-address-list"=($alist . "-hold"); "in-interface-list"=$iifl}; "direct"={"src-address-list"=($alist . "-direct"); "in-interface-list"=$iifl}; "route"={"in-interface-list"=$iifl}}
:foreach c in={"accept_veth"; "accept_container"; "mark_conn"; "mark_dev"; "mark_all"; "back"; "hold"; "direct"; "route"} do={
  :set p ($rows->$c)
  :set cond ("comment=" . $q . $pfx . $c . $q)
  :set out ($out , [$chk $m ($pfx . $c) $cond $p $fresh])
}

:if (!$fresh && ([:len [/system/script/find name="awg31-rules-on"]] > 0)) do={
  :local n [:len [/ip/firewall/mangle/find where comment~("^" . $pfx) and disabled and comment!=($pfx . "direct")]]
  :if ($n > 0) do={ :set out ($out , ("~ /ip/firewall/mangle         " . $n . " rules are turned off now  disabled: yes -> no")) }
}

# --- nat и filter ---
:set m "/ip/firewall/nat"
:set cond ("comment=" . $q . $pfx . "nat" . $q)
:set p {"src-address"=$ip}
:set out ($out , [$chk $m ($pfx . "nat") $cond $p $fresh])
:set cond ("comment=" . $q . $pfx . "server_dstnat" . $q)
:set p {"to-addresses"=$ip}
:set out ($out , [$chk $m ($pfx . "server_dstnat") $cond $p $fresh])
:set m "/ip/firewall/filter"
:set rows {"icmp"={"in-interface"=$vname}; "out"={"in-interface"=$vname}; "api"={"src-address"=$ip; "in-interface"=$vname}; "no_wan"={"dst-address"=$ip}; "bgp_stop"={"src-address"=("!" . $ip); "dst-address-list"=($alist . "-bgp"); "src-address-list"=("!" . $alist . "-direct")}; "server_accept"={"dst-address"=$ip}}
:foreach c in={"icmp"; "out"; "api"; "bgp_stop"; "no_wan"; "server_accept"} do={
  :set p ($rows->$c)
  :set cond ("comment=" . $q . $pfx . $c . $q)
  :set out ($out , [$chk $m ($pfx . $c) $cond $p $fresh])
}

# --- IPv6 ---
:if ($v6) do={
  :do { :if ([:tostr [/ipv6/settings/get forward]] = "false") do={ :set out ($out , "~ /ipv6/settings              forward: no -> yes") } } on-error={}
  :set m "/ipv6/route"
  :set cond ("comment=" . $q . $pfx . "default" . $q)
  :set p {"gateway"=$ip6}
  :set out ($out , [$chk $m ($pfx . "default") $cond $p $fresh])
  :set cond ("comment=" . $q . $pfx . "bh" . $q)
  :set out ($out , [$chk $m ($pfx . "bh") $cond $none $fresh])
  :set m "/ipv6/firewall/mangle"
  :set rows {"accept_veth"={"in-interface"=$vname}; "accept_container"=$none; "mark_conn"={"in-interface-list"=$iifl}; "route"={"in-interface-list"=$iifl}}
  :if (!$all) do={ :set ($rows->"mark_conn") {"dst-address-list"=$alist; "in-interface-list"=$iifl} }
  :foreach c in={"accept_veth"; "accept_container"; "mark_conn"; "route"} do={
    :set p ($rows->$c)
    :set cond ("comment=" . $q . $pfx . $c . $q)
    :set out ($out , [$chk $m ($pfx . $c) $cond $p $fresh])
  }
  :set cond ("comment=" . $q . $pfx . "nat" . $q)
  :set out ($out , [$chk "/ipv6/firewall/nat" ($pfx . "nat") $cond $none $fresh])
  :set cond ("comment=" . $q . $pfx . "no_wan" . $q)
  :set out ($out , [$chk "/ipv6/firewall/filter" ($pfx . "no_wan") $cond $none $fresh])
} else={
  :if (!$fresh) do={
    :set cond ("comment~" . $q . "^" . $pfx . $q)
    :foreach x in={"/ipv6/route"; "/ipv6/firewall/mangle"; "/ipv6/firewall/nat"; "/ipv6/firewall/filter"} do={
      :local n [$cnt $x $cond]
      :if ($n > 0) do={ :set out ($out , ("- " . $x . "  " . $pfx . "...  " . $n . ", IPv6 is off")) }
    }
    :set cond ("interface=" . $q . $vname . $q . " and dynamic=no")
    :if ([$cnt "/ipv6/address" $cond] > 0) do={ :set out ($out , ("- /ipv6/address               " . $vname . ", IPv6 is off")) }
  }
}

# --- Netwatch и DNS дома ---
:set m "/tool/netwatch"
:set cond ("comment=" . $q . $pfx . "health" . $q)
:set p {"host"=$ip}
:set out ($out , [$chk $m ($pfx . "health") $cond $p $fresh])
:set cond ("comment=" . $q . $pfx . "direct" . $q)
:set out ($out , [$chk $m ($pfx . "direct") $cond $p $fresh])
:if ($home = "router") do={
  :local src $iifl
  :if ([:len $src] = 0) do={ :set src "!WAN" }
  :if (($src != "!WAN") || $wanOK) do={
    :foreach pr in={"udp"; "tcp"} do={
      :set cond ("comment=" . $q . $pfx . "dns_" . $pr . $q)
      :set p {"in-interface-list"=$src; "to-addresses"=$ip; "src-address"=("!" . $ip)}
      :set out ($out , [$chk "/ip/firewall/nat" ($pfx . "dns_" . $pr) $cond $p $fresh])
      :set cond ("comment=" . $q . $pfx . "dns_in_" . $pr . $q)
      :set p {"src-address"=$ip}
      :set out ($out , [$chk "/ip/firewall/filter" ($pfx . "dns_in_" . $pr) $cond $p $fresh])
    }
    :set cond ("comment=" . $q . $pfx . "homedns" . $q)
    :set p {"host"=$ip}
    :set out ($out , [$chk $m ($pfx . "homedns") $cond $p $fresh])
  }
} else={
  :if (!$fresh) do={
    :set cond ("comment~" . $q . "^" . $pfx . "dns_" . $q)
    :foreach x in={"/ip/firewall/nat"; "/ip/firewall/filter"} do={
      :local n [$cnt $x $cond]
      :if ($n > 0) do={ :set out ($out , ("- " . $x . "  " . $pfx . "dns_...  " . $n . ", home DNS is off")) }
    }
    :set cond ("comment=" . $q . $pfx . "homedns" . $q)
    :if ([$cnt $m $cond] > 0) do={ :set out ($out , ("- /tool/netwatch              " . $pfx . "homedns")) }
  }
}

# --- Сводка: до трёх строк — имена, больше — сколько в каких меню ---
:global AWG31PLANOUT {"all"=$out; "nadd"=0; "nchange"=0; "nremove"=0; "nsame"=0; "add"=""; "change"=""; "remove"=""; "same"=""}
:foreach k,sign in={"add"="+"; "change"="~"; "remove"="-"; "same"="="} do={
  :local n 0
  :local names ""
  :local menus ""
  :local width 0
  :local cur ""
  :local run 0
  :foreach l in=$out do={
    :if ([:pick $l 0 1] = $sign) do={
      :set n ($n + 1)
      :local e [:find $l " " 2]
      :local menu [:pick $l 2 $e]
      :while ([:pick $l $e ($e + 1)] = " ") do={ :set e ($e + 1) }
      :if ([:len $names] > 0) do={ :set names ($names . "; ") }
      :set names ($names . [:pick $l $e [:len $l]])
      :if ($menu != $cur) do={
        :if ($run > 0) do={
          :local part ($cur . " " . $run . ", ")
          # длинную сводку переносим под начало текста, иначе терминал рвёт её посреди слова
          :if (($width + [:len $part]) > 58) do={ :set menus ($menus . "\r\n                  "); :set width 0 }
          :set menus ($menus . $part)
          :set width ($width + [:len $part])
        }
        :set cur $menu
        :set run 0
      }
      :set run ($run + 1)
    }
  }
  :if (($run > 0) && (($width + [:len $cur]) > 55)) do={ :set menus ($menus . "\r\n                  ") }
  :if ($run > 0) do={ :set menus ($menus . $cur . " " . $run) }
  :if ($n > 3) do={ :set names $menus }
  :if (($k = "same") && ($n > 0)) do={ :set names "everything else that awg31 has on the router" }
  :set ($AWG31PLANOUT->("n" . $k)) $n
  :set ($AWG31PLANOUT->$k) $names
}
}
