#!/usr/bin/env bash
# Трафик клиента через настоящий RouterOS: клиент — CHR (контейнер awg31 из этой версии) — «интернет» с сервером
# AmneziaWG и сайтом, который отвечает адресом посетителя. Напрямую сайт видит 11.22.33.1, через VPN — 11.22.33.20.
# Для группы «самый быстрый» — второй сервер (11.22.33.21) и задержка в сети (netem).
# usage: scripts/test-traffic-on-chr.sh <awg31-….tar> [рабочая папка]   (root, docker; amd64 — /dev/kvm)
# Архитектура берётся из имени архива. arm64 идёт на раннере ARM без ускорения: сроки там больше в SLOW раз.
set -euo pipefail
cd "$(dirname "$0")/.."
TAR=$(readlink -f "$1"); W=${2:-$(mktemp -d)}; ROS=${ROS:-7.25.3}; PORT=2222; mkdir -p "$W"
DIRECT=11.22.33.1 VPN=11.22.33.20 VPN2=11.22.33.21
case "$TAR" in *-linux-arm64.tar) arch=arm64 CHR=chr-$ROS-arm64.img PK=arm64 SLOW=${SLOW:-4} ;; *) arch=amd64 CHR=chr-$ROS.img PK=x86 SLOW=${SLOW:-1} ;; esac
nap() { sleep $(($1 * SLOW)); }
export AWG31_WAIT=$((60 * SLOW))
base=https://download.mikrotik.com/routeros/$ROS
for f in "$CHR.zip" "all_packages-$PK-$ROS.zip"; do [ -s "$W/$f" ] || curl -fsSL --retry 4 -o "$W/$f" "$base/$f"; done
(cd "$W" && sha256sum "$CHR.zip" "all_packages-$PK-$ROS.zip")
unzip -qo "$W/$CHR.zip" -d "$W"; unzip -qo "$W/all_packages-$PK-$ROS.zip" "container-$ROS*.npk" -d "$W"
qemu-img resize -q -f raw "$W/$CHR" 2G

# --- «интернет»: сайт и сервер VPN ---
docker load -q -i "$TAR"; IMG="awg31:$(tr -d ' \n' < VERSION)"
docker network create --subnet 11.22.33.0/24 --gateway $DIRECT inet >/dev/null
cat >"$W/site.py" <<'P'
import http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(s):
        s.send_response(200); s.end_headers(); s.wfile.write(s.client_address[0].encode()); print(s.client_address[0], flush=True)
    def log_message(s, *a): pass
http.server.ThreadingHTTPServer(("", 80), H).serve_forever()
P
docker run -d --name site --network inet --ip 11.22.33.10 -v "$W/site.py:/s.py" python:3-alpine python /s.py >/dev/null
gen() { docker run --rm --entrypoint sh "$IMG" -c 'k=$(awg genkey); echo "$k $(echo "$k" | awg pubkey)"'; }
J=$'Jc = 4\nJmin = 40\nJmax = 70\nS1 = 20\nS2 = 30\nH1 = 11\nH2 = 12\nH3 = 13\nH4 = 14'
server() { # имя адрес порт сеть: сервер VPN и профиль клиента для него
    local SK SP CK CP; read -r SK SP <<<"$(gen)"; read -r CK CP <<<"$(gen)"
    printf '[Interface]\nPrivateKey = %s\nAddress = %s.1/24\nListenPort = 51820\nTable = off\n%s\n\n[Peer]\nPublicKey = %s\nAllowedIPs = %s.2/32\n' "$SK" "$4" "$J" "$CP" "$4" >"$W/$1-srv.conf"
    printf '[Interface]\nPrivateKey = %s\nAddress = %s.2/32\n%s\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0\nEndpoint = 10.0.2.2:%s\nPersistentKeepalive = 5\n' "$CK" "$4" "$J" "$SP" "$3" >"$W/$1.conf"
    docker run -d --name "$1" --privileged --network inet --ip "$2" -p "$3:51820/udp" -v "$W/$1-srv.conf:/etc/srv.conf:ro" --entrypoint sh "$IMG" -c \
        "mkdir -p /run/q; umask 077; cp /etc/srv.conf /run/q/srv.conf; awg-quick up /run/q/srv.conf && iptables -t nat -A POSTROUTING -s $4.0/24 -o eth0 -j MASQUERADE; echo 1 >/proc/sys/net/ipv4/ip_forward; while :; do sleep 3600; done" >/dev/null
}
server vps $VPN 51820 10.66.0; server vps2 $VPN2 51821 10.67.0
delay() { # сервер мс: задержка всего, что он отправляет
    nsenter -t "$(docker inspect -f '{{.State.Pid}}' "$1")" -n tc qdisc replace dev eth0 root netem delay "$2ms"
}

# --- клиент 192.168.88.10 за ether2 роутера ---
ip netns add client; ip tuntap add tap0 mode tap; ip link add br0 type bridge; ip link add c0 type veth peer name c1
ip link set c1 netns client; ip link set tap0 master br0; ip link set c0 master br0; for i in br0 tap0 c0; do ip link set $i up; done
sysctl -qw net.bridge.bridge-nf-call-iptables=0 2>/dev/null || true
ip -n client link set lo up; ip -n client link set c1 up; ip -n client addr add 192.168.88.10/24 dev c1; ip -n client route add default via 192.168.88.1

qemu=""; trap '[ -z "$qemu" ] || kill "$qemu" 2>/dev/null || true' EXIT
boot() {
    local m=(qemu-system-x86_64 -accel kvm)
    [ $arch = amd64 ] || m=(qemu-system-aarch64 -M virt -cpu cortex-a72 -accel tcg,thread=multi -bios /usr/share/qemu-efi-aarch64/QEMU_EFI.fd)
    "${m[@]}" -m 1024 -smp 2 -display none -serial "file:$W/serial.log" -monitor none -drive "file=$W/$CHR,format=raw,if=none,id=d" -device virtio-blk-pci,drive=d \
        -netdev "user,id=n,hostfwd=tcp:127.0.0.1:$PORT-:22" -device virtio-net-pci,netdev=n -netdev tap,id=l,ifname=tap0,script=no,downscript=no -device virtio-net-pci,netdev=l & qemu=$!
}
O=(-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o PubkeyAuthentication=no)
PW='' # пароль admin; у нового CHR пустой
ros() { timeout "$((${T:-120} * SLOW))" sshpass -p "$PW" ssh "${O[@]}" -p "$PORT" admin@127.0.0.1 "$@" </dev/null; }
put() { timeout $((120 * SLOW)) sshpass -p "$PW" scp "${O[@]}" -P "$PORT" "$1" "admin@127.0.0.1:$2"; }
# Меню нужен терминал, а в нём RouterOS с пустым паролем первым делом просит его задать. Постоянно держать
# пароль нельзя: после десятка входов подряд RouterOS какое-то время отвергает и верный.
terminal() { # ответы меню
    local rc=0
    ros '/user/set admin password=chr-test-only'; PW=chr-test-only
    python3 scripts/chr-menu.py "$PORT" "$PW" "$@" || rc=$?
    ros '/user/set admin password=""'; PW=''
    return $rc
}
wait_up() { for _ in $(seq $((60 * SLOW))); do ros ':put up' 2>/dev/null | grep -q up && return 0; sleep 3; done; echo "RouterOS не ответил" >&2; tail -c 2000 "$W/serial.log" >&2 || true; exit 1; }
boot; wait_up; put "$(ls "$W"/container-*.npk | head -1)" container.npk; ros '/system/reboot' || true; nap 15; wait_up
T=$((SLOW > 1 ? 5 : 8)) ros '/system/device-mode/update container=yes' >/dev/null || true; kill -9 "$qemu"; sleep 1; boot; wait_up
ros '/system/clock/set time-zone-autodetect=no time-zone-name=Asia/Novosibirsk'
ros '/ipv6/settings/set disable-ipv6=yes; /ip/address/add address=192.168.88.1/24 interface=ether2; /interface/list/add name=LAN; /interface/list/add name=WAN; /interface/list/member/add list=LAN interface=ether2; /interface/list/member/add list=WAN interface=ether1; /ip/firewall/nat/add chain=srcnat action=masquerade out-interface-list=WAN'

fail=0
get() { ip netns exec client curl -s -m "${M:-4}" http://11.22.33.10/ || echo нет; }
see() { # название ожидаемый-адрес [секунд, по умолчанию 40]: ждём, пока сайт увидит нужный адрес
    local got="" t0=$SECONDS; while :; do got=$(get); [ "$got" = "$2" ] && break; [ $((SECONDS - t0)) -lt $((${3:-40} * SLOW)) ] || break; sleep 2; done
    if [ "$got" = "$2" ]; then echo "OK   $1: $got ($((SECONDS - t0)) с)"; else echo "FAIL $1: $got вместо $2"; fail=1; fi
}
con() {
    ip netns exec client python3 scripts/traffic-api.py "$@"
    # RouterOS применяет изменённый список адресов не мгновенно: первые 50 мс пакеты идут ещё по-старому
    [ "$1" != rdown ] || nap 1
}
# Настройки роутера и всё, чего нет в export: пользователи, сертификаты, файлы, диски, списки, переменные
snap() {
    ros '/export show-sensitive terse' | tr -d '\r' | grep -v '^#' >"$1"
    ros ':foreach i in=[/user/find] do={ :put ("user " . [/user/get $i name]) }; :foreach i in=[/user/group/find] do={ :put ("group " . [/user/group/get $i name]) }; :foreach i in=[/certificate/find] do={ :put ("cert " . [/certificate/get $i name]) }; :foreach i in=[/file/find] do={ :put ("file " . [/file/get $i name]) }; :foreach i in=[/system/script/environment/find] do={ :put ("env " . [/system/script/environment/get $i name]) }; :foreach i in=[/disk/find] do={ :put ("disk " . [/disk/get $i slot]) }; :foreach i in=[/ip/firewall/address-list/find] do={ :put ("list " . [/ip/firewall/address-list/get $i list]) }' | tr -d '\r' | sort >>"$1"
}
link() { ros '/user/group/add name=awg31 policy=read,write,api,rest-api; /user/add name=awg31 group=awg31 address=192.168.253.2/32 password="chr-test-rest"; /certificate/add name=awg31-www common-name=router days-valid=3650; /certificate/sign awg31-www; :local t0 [:timestamp]; :for i from=1 to=30 do={ :if ([:len [/certificate/find where name=awg31-www private-key=yes]] = 0) do={ :delay 1s } }; :put ("certificate ready: " . [:len [/certificate/find where name=awg31-www private-key=yes]] . ", waited " . ([:timestamp] - $t0)); :if ([:len [/ip/service/find name=www-ssl disabled=yes]] > 0) do={ /ip/service/set www-ssl certificate=awg31-www address=192.168.253.2/32 disabled=no }' || true; } # команды со страницы «RouterOS»
traces() { # название файл-до [menu]: удалить всё (командой или через меню) и сравнить
    if [ "${3:-}" = menu ]; then
        put routeros/install.rsc install.rsc; put routeros/uninstall.rsc awg31-uninstall.rsc
        terminal 3 y 2 DELETE >"$W/un.txt" 2>&1 || true
    else
        put routeros/uninstall.rsc uninstall.rsc; T=300 ros ':global AWG31PURGE true; /import uninstall.rsc' >"$W/un.txt" 2>&1 || true
    fi
    snap "$W/after"
    if diff "$2" "$W/after" >"$W/diff.txt" && grep -q 'removed completely' "$W/un.txt"; then echo "OK   $1: следов нет"; else echo "FAIL $1"; cat "$W/diff.txt"; tail -25 "$W/un.txt"; fail=1; fi
}
see "до установки" $DIRECT
# стандартное правило, которому установка добавляет условие
ros '/ip/firewall/filter/add chain=forward action=fasttrack-connection connection-state=established,related comment="defconf: fasttrack"'
snap "$W/clean"
V=$(tr -d ' \n' < VERSION); put "$TAR" "awg31-$V-linux-$arch.tar"; for f in install-container check; do put routeros/$f.rsc $f.rsc; done
# образа с таким тегом в реестре нет: установка останавливается, ничего не изменив
sed "s/$V/9.9.9/g" routeros/install-container.rsc >"$W/ic.rsc"; put "$W/ic.rsc" ic.rsc
ros '/import ic.rsc' >"$W/no.txt" 2>&1 || true
if grep -q 'Nothing was changed' "$W/no.txt" && [ "$(ros ':put [:len [/interface/veth/find]]' | tr -d '\r')" = 0 ]; then echo "OK   нет образа в реестре: ничего не изменено"; else echo "FAIL образ в реестре"; tail -5 "$W/no.txt"; fail=1; fi
sed "s/$V/0.14.1/g" routeros/install-container.rsc >"$W/ic.rsc"; put "$W/ic.rsc" ic.rsc
echo "--- 0.14.1 из реестра"
T=600 ros '/import ic.rsc' | tail -4 || true
echo "--- обновление на $V из архива"
# испорченная контрольная сумма: скрипт от контейнера не выполняется
sed 's/:local rsum "./:local rsum "x/' routeros/install-container.rsc >"$W/bad.rsc"; put "$W/bad.rsc" bad.rsc
T=600 ros ":global AWG31TAR \"awg31-$V-linux-$arch.tar\"; :global AWG31KEEPTAR true; /import bad.rsc" >"$W/bad.txt" 2>&1 || true
if grep -q 'was NOT applied' "$W/bad.txt" && ! grep -q '^applying' "$W/bad.txt"; then echo "OK   чужой router-setup.rsc не выполнен"; else echo "FAIL чужой router-setup.rsc"; tail -20 "$W/bad.txt"; fail=1; fi
T=600 ros ":global AWG31TAR \"awg31-$V-linux-$arch.tar\"; /import install-container.rsc" | tee "$W/inst.txt" | tail -12 || true
if grep -q 'checksum is correct' "$W/inst.txt"; then echo "OK   контрольная сумма router-setup.rsc сошлась"; else echo "FAIL контрольная сумма"; fail=1; fi
TOKEN=$(grep -oE '[0-9a-f]{32}' "$W/inst.txt" | tail -1); con wait
con setup "$TOKEN"; con profile vps "$W/vps.conf"
link
nap 3; con router chr-test-rest; con device; nap 5
con status
see "контейнер стоит, ничего не выбрано" $DIRECT
con device vpn; see "устройство: всё через VPN" $VPN
con pause on; see "пауза" $DIRECT
con pause off; see "пауза снята" $VPN
con device ""; see "режим устройства снят" $DIRECT
con scenario all; see "весь трафик" $VPN
con device direct; see "весь трафик, устройство мимо VPN" $DIRECT
con device ""; see "устройство снова как у всех" $VPN
con rules "DIRECT 11.22.33.0/24"; see "весь трафик, правило DIRECT" $DIRECT
con rules ""; see "правило убрано" $VPN
con scenario pick; see "только выбранное, сайт не выбран" $DIRECT
con rules "PROXY 11.22.33.0/24"; see "правило PROXY: адрес попал в список роутера" $VPN
for _ in $(seq $((40 * SLOW))); do get >/dev/null; con ruse >"$W/ru.txt"; grep -q '^0 ' "$W/ru.txt" || break; sleep 3; done
if grep -q '^[1-9].* считается' "$W/ru.txt"; then echo "OK   расход по правилу: $(cat "$W/ru.txt")"; else echo "FAIL расход по правилу: $(cat "$W/ru.txt")"; fail=1; fi
con rules ""; see "правило убрано: адрес ушёл из списка" $DIRECT
con scenario all; see "снова весь трафик" $VPN

echo "--- расписание по часам роутера (Новосибирск, UTC+7)"
con schedule pick 2 | tee "$W/sch.txt"; grep -q 'пояс 25200' "$W/sch.txt" || { echo "FAIL часовой пояс контейнера"; fail=1; }
see "до начала строки — весь трафик" $VPN 5
see "строка началась: только выбранное" $DIRECT 110
see "строка закончилась: снова весь трафик" $VPN 150
con schedule off >/dev/null

echo "--- группа «самый быстрый»"
con profile vps2 "$W/vps2.conf"; delay vps 1; delay vps2 200; con group vps vps2
nap 45; con pings; see "быстрее первый сервер" $VPN
delay vps 200; delay vps2 1; see "первый стал медленным: переход на второй" $VPN2 300; con pings
docker pause vps2 >/dev/null; see "второй пропал: возврат на первый" $VPN 150; docker unpause vps2 >/dev/null; delay vps 1
con nogroup; see "группы нет, основной — первый" $VPN

echo "--- меню: список изменений и автоотмена"
menu() { # файл ответ ...: обновление через меню из того же архива
    local out=$1; shift
    put routeros/install.rsc install.rsc; put routeros/install-container.rsc awg31-install.rsc; put routeros/plan.rsc awg31-plan.rsc
    MENU_PRE=":global AWG31TAR \"awg31-$V-linux-$arch.tar\"; :global AWG31KEEPTAR true" terminal "$@" >"$out" 2>&1 || { echo "FAIL меню"; tail -30 "$out"; fail=1; }
}
left() { ros ':put ("left " . ([:len [/system/script/find where name="awg31-undo" or name="awg31-rules-on"]] + [:len [/system/scheduler/find name="awg31-undo"]] + [:len [/file/find name="awg31-plan.rsc"]]))' | tr -d '\r'; }
[ "$(ros ":put [:len [/file/find name=\"awg31-$V-linux-$arch.tar\"]]" | tr -d '\r')" = 1 ] || put "$TAR" "awg31-$V-linux-$arch.tar"
menu "$W/m1.txt" 1 d "" n
sed -n '/WHAT WILL CHANGE/,/router architecture/p' "$W/m1.txt"
see "ответ n: правила выключены, трафик мимо VPN" $DIRECT
ros '/system/script/run awg31-rules-on'; see "awg31-rules-on: снова через VPN" $VPN
menu "$W/m2.txt" 1 d "" HANGUP
# после первого обновления через меню менять больше нечего: только сам контейнер
if grep -qE '\+ add +1 ' "$W/m2.txt" && grep -qE '~ change +0' "$W/m2.txt" && grep -qE -- '- remove +1 ' "$W/m2.txt"; then echo "OK   план: меняется только контейнер"; else echo "FAIL план изменений"; sed -n '/WHAT WILL CHANGE/,/router architecture/p' "$W/m2.txt"; fail=1; fi
see "связь пропала, правила ещё действуют" $VPN
t0=$SECONDS; while [ "$(get)" != $DIRECT ] && [ $((SECONDS - t0)) -lt 420 ]; do sleep 5; done
see "ответа нет: роутер сам выключил правила через $((SECONDS - t0)) с" $DIRECT 5
[ $((SECONDS - t0)) -gt 200 ] || { echo "FAIL автоотмена сработала слишком рано"; fail=1; }
if ros ':put [:len [/log/find where message~"no answer after the installation"]]' | grep -q '^[1-9]'; then echo "OK   автоотмена видна в журнале роутера"; else echo "FAIL журнал роутера"; fail=1; fi
menu "$W/m3.txt" 1 "" y
if grep -q 'rules are turned off now' "$W/m3.txt" || grep -q 'they are on again' "$W/m3.txt"; then echo "OK   обновление включило правила"; else echo "FAIL правила после автоотмены"; tail -20 "$W/m3.txt"; fail=1; fi
con wait; con login; see "ответ y: через VPN" $VPN
if left | grep -q 'left 0'; then echo "OK   от автоотмены и плана ничего не осталось"; else echo "FAIL остатки: $(left)"; fail=1; fi

echo "--- туннель пропал: наружу напрямую не должно уйти ничего"
leak() { # название: 25 с запросов; сайт не должен увидеть прямой адрес
    local n0 n1; n0=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true)
    for _ in $(seq 25); do M=1 get >/dev/null; done
    n1=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true)
    if [ "$n0" = "$n1" ]; then echo "OK   $1: прямых запросов 0"; else echo "FAIL $1: прямых запросов $((n1 - n0))"; fail=1; fi
}
docker pause vps >/dev/null; leak "сервер VPN не отвечает"; docker unpause vps >/dev/null; see "сервер вернулся" $VPN
con down; leak "туннель выключен"; con up; see "туннель включён" $VPN

echo "--- пока VPN не работает: напрямую и исключения"
sd=$(ros ':put ("delay " . [/tool/netwatch/get [find comment="awg31_direct"] startup-delay])' | tr -d '\r')
if echo "$sd" | grep -qE '^delay (00:01:00|1m)$'; then echo "OK   после загрузки роутера проба ждёт минуту"; else echo "FAIL задержка пробы: $sd"; fail=1; fi
con rdown direct; con down; see "туннель выключен, выбрано напрямую" $DIRECT 90; con up; see "туннель вернулся: снова через VPN" $VPN 90
con rdown direct pc; con down; nap 25; leak "напрямую всем, кроме этого устройства"; con up; see "туннель вернулся" $VPN 90
con rdown block pc; con down; see "блокировать всем, кроме этого устройства" $DIRECT 90; con up; see "туннель вернулся, исключение снято" $VPN 90
con rdown direct; docker pause vps >/dev/null; see "сервер VPN молчит, выбрано напрямую" $DIRECT 180; docker unpause vps >/dev/null; see "сервер ожил: снова через VPN" $VPN 300
T=300 ros '/container/stop [find name="awg31"]'; see "контейнер остановлен, выбрано напрямую" $DIRECT 90
ros '/container/start [find name="awg31"]'; con wait; con login; see "контейнер вернулся: снова через VPN" $VPN 120; con rdown block

echo "--- проверка и починка правил"
checks() { # название ожидаемое: строка «ошибок N»
    con "${CK:-check}" >"$W/ck.txt"; if grep -q "^ошибок $2 " "$W/ck.txt"; then echo "OK   $1: $(cat "$W/ck.txt")"; else echo "FAIL $1: $(cat "$W/ck.txt")"; fail=1; fi
}
repair() { # начало названий: ломаем и чиним
    checks "исправный роутер ($1)" 0
    if grep -qE 'ruleCustom|watch' "$W/ck.txt"; then echo "FAIL отличия там, где их нет"; ros '/ip/firewall/mangle/print detail; /ip/firewall/filter/print detail; /ip/route/print detail' || true; fail=1; fi
    ros "/ip/firewall/filter/set [find comment=\"$1no_wan\"] action=accept; /ip/firewall/nat/set [find comment=\"$1nat\"] out-interface-list=LAN; /ip/route/set [find comment=\"$1bh\"] routing-table=main; /tool/netwatch/disable [find comment=\"$1direct\"]; /ip/firewall/mangle/add chain=forward action=accept disabled=yes comment=\"$1route\""
    checks "правила на месте, но с другими полями ($1)" 3
    if grep -q 'no_wan ruleWrong.*bh ruleWrong\|bh ruleWrong.*no_wan ruleWrong' "$W/ck.txt" && grep -q 'route ruleDup' "$W/ck.txt" && grep -q ruleCustom "$W/ck.txt" && grep -q watchWrong "$W/ck.txt"; then echo "OK   названы все отличия"; else echo "FAIL отличия: $(cat "$W/ck.txt")"; fail=1; fi
    ros "/ip/firewall/mangle/remove [find where comment=\"$1route\" and chain=forward]; /ip/firewall/nat/set [find comment=\"$1nat\"] out-interface-list=WAN; /tool/netwatch/enable [find comment=\"$1direct\"]"
    CK=fix checks "поля вернулись ($1)" 0
    checks "и отличий больше нет ($1)" 0; if grep -qE 'ruleCustom|watch' "$W/ck.txt"; then echo "FAIL остались отличия"; fail=1; fi
    ros "/ip/firewall/mangle/add chain=prerouting action=accept src-address=192.0.2.9 disabled=yes comment=\"$1printer\"; /ip/firewall/mangle/remove [find comment=\"$1mark_all\" or comment=\"$1hold\"]; /ip/firewall/mangle/disable [find comment=\"$1mark_dev\" or comment=\"$1mark_conn\"]; /ip/firewall/mangle/move [find comment=\"$1route\"] destination=[find comment=\"$1mark_conn\"]; /ip/route/remove [find comment=\"$1bh\"]; /ip/route/set [find comment=\"$1default\"] gateway=192.168.253.3; /ip/firewall/nat/remove [find comment=\"$1nat\"]; /ip/firewall/filter/remove [find comment=\"$1out\"]; /ip/firewall/address-list/remove [find list=awg31-local address=10.0.0.0/8]" || true
    checks "сломанный роутер ($1)" 10
    CK=fix checks "после «Исправить» ($1)" 0
    ros "/ip/firewall/mangle/print where comment~\"^$1\"; /ip/route/print detail where comment~\"^$1\"" || true
    if [ "$(ros ":put [:len [/ip/firewall/mangle/find where comment=\"$1printer\" and disabled]]" | tr -d '\r')" = 1 ]; then echo "OK   похожее правило пользователя не тронуто"; else echo "FAIL чужое правило"; fail=1; fi
    ros "/ip/firewall/mangle/remove [find comment=\"$1printer\"]"
}
repair awg31_; see "после починки: через VPN" $VPN

echo "--- проверка конфига до сохранения"
chk() { # название начало-ответа файл [force]
    local got what=$1 want=$2; shift 2; got=$(con try "$@" || true)
    case "$got" in "$want"*) echo "OK   $what: $got" ;; *) echo "FAIL $what: $got"; fail=1 ;; esac
}
con profiles >"$W/p0.txt"
( while [ ! -e "$W/stop" ]; do echo "$(date +%s.%N) $(M=$((3 * SLOW)) get)"; sleep .3; done >"$W/live.txt" ) & live=$!
chk "новый сервер отвечает, интернет есть" "ok ok ip" "$W/vps2.conf"
sed 's/^Endpoint = .*/Endpoint = 10.0.2.2:51999/' "$W/vps2.conf" >"$W/mute.conf"; chk "сервер молчит" silent "$W/mute.conf"
sed 's/^Endpoint = .*/Endpoint = no-such-name.invalid:51820/' "$W/vps2.conf" >"$W/name.conf"; chk "нет такого имени" dns "$W/name.conf"
chk "ключ занят рабочим туннелем" "same - - vps" "$W/vps.conf"
touch "$W/stop"; wait $live
if [ "$(cut -d' ' -f2 "$W/live.txt" | sort -u)" = $VPN ]; then echo "OK   рабочий туннель не заметил проверок: $(wc -l <"$W/live.txt") запросов"; else echo "FAIL рабочий туннель во время проверок:"; cut -d' ' -f2 "$W/live.txt" | sort | uniq -c; fail=1; fi
con profiles >"$W/p1.txt"; if cmp -s "$W/p0.txt" "$W/p1.txt"; then echo "OK   ничего не сохранено: $(cat "$W/p1.txt")"; else echo "FAIL сохранилось лишнее"; diff "$W/p0.txt" "$W/p1.txt"; fail=1; fi
chk "занятый ключ, проверить всё равно" "ok" "$W/vps.conf" force
see "рабочий туннель вернулся после проверки с тем же ключом" $VPN 90

echo "--- режим BGP: маршруты остановленного контейнера пропадают"
con device ""; con scenario pick; con rules "PROXY 11.22.33.0/24"
bgpset() { ros '/routing/table/add name=awg31-bgp fib; /routing/rule/add action=lookup table=main interface=[/interface/veth/get [find where address~"^192.168.253.2/"] name] comment=awg31_bgp; /routing/rule/add action=lookup table=awg31-bgp comment=awg31_bgp; /routing/filter/rule/add chain=awg31-in rule="if (dst-len > 0 && dst-len <= 32) { accept } else { reject }"; /routing/bgp/instance/add name=awg31 as=65030 router-id=192.168.253.1 routing-table=awg31-bgp; /routing/bgp/connection/add name=awg31 instance=awg31 remote.address=192.168.253.2 remote.as=65031 local.role=ebgp input.filter=awg31-in'; }
bgpset; con mode bgp; see "BGP: адрес из правил через VPN" $VPN 120
for _ in $(seq $((20 * SLOW))); do con guard >"$W/g.txt"; grep -q '^established True [1-9]' "$W/g.txt" && break; con sync; sleep 3; done
if grep -q '^established True [1-9]' "$W/g.txt"; then echo "OK   BGP: сессия, правило и копия списка: $(cat "$W/g.txt")"; else echo "FAIL BGP: $(cat "$W/g.txt")"; fail=1; fi
lists() { ros ':put ("n " . [:len [/ip/firewall/address-list/find list=awg31]] . " " . [:len [/ip/firewall/address-list/find list=awg31-bgp]])' | tr -d '\r'; }
[ "$(lists)" = "n 0 1" ] || { echo "FAIL списки BGP: $(lists)"; fail=1; }
sniffon() { ros '/tool/sniffer/set filter-interface=ether1 filter-ip-address=11.22.33.10/32 file-name="" memory-limit=1000; /tool/sniffer/start'; }
sniffed() { # сколько пакетов ушло к сайту через WAN
    ros '/tool/sniffer/stop; /tool/sniffer/packet/print terse' | tr -d '\r' >"$W/sn.txt" || true
    ros '/tool/sniffer/set filter-interface="" filter-ip-address="" memory-limit=100KiB' || true
    python3 scripts/sniffed.py 11.22.33.10 <"$W/sn.txt" || echo ошибка
}
sniff() { # название секунд команда...: что ушло к сайту через WAN мимо контейнера; открытое соединение продолжает слать данные
    sniffon
    ip netns exec client python3 -c 'import socket,sys,time
s=socket.create_connection(("11.22.33.10",80),5); s.sendall(b"GET / HTTP/1.1\r\n"); t=time.time()
try:
    while time.time()-t<float(sys.argv[1]): s.sendall(b"X-A: b\r\n"); time.sleep(.2)
except OSError: pass' "$2" & local pid=$! what=$1; nap 3; shift 2; "$@"
    leak "$what"; wait $pid || true
    local n; n=$(sniffed)
    if [ "$n" = 0 ]; then echo "OK   $what: пакетов в WAN 0"; else echo "FAIL $what: в WAN $n"; head -60 "$W/sn.txt"; fail=1; fi
}
see "BGP: через VPN перед остановкой" $VPN 60
stopct() { T=300 ros '/container/stop [find name="awg31"]'; }
startct() { ros '/container/start [find name="awg31"]'; con wait; con login; see "BGP: контейнер вернулся" $VPN 180; }
con device direct; see "BGP: устройство мимо VPN" $DIRECT
sniffon; get >/dev/null; n=$(sniffed); if [ "$n" -gt 0 ] 2>/dev/null; then echo "OK   перехват видит прямые пакеты: $n"; else echo "FAIL перехват: $n"; head -5 "$W/sn.txt"; fail=1; fi
con device ""; see "BGP: снова через VPN" $VPN
sniff "BGP, блокировать: контейнер остановлен" 40 stopct; ros '/ip/route/print where routing-table=awg31-bgp; /ip/firewall/filter/print stats where comment="awg31_bgp_stop"' || true; startct
con rdown block pc; stopct; see "BGP: блокировать всем, кроме этого устройства" $DIRECT 90; startct
con rdown direct pc; stopct; leak "BGP: напрямую всем, кроме этого устройства"; startct
con rdown direct; con down; see "BGP: туннель выключен, выбрано напрямую" $DIRECT 90; con up; see "BGP: туннель вернулся" $VPN 90
con rdown direct pc; con down; nap 20; leak "BGP: туннель выключен, устройству нельзя"; con up; see "BGP: туннель вернулся снова" $VPN 90
con rdown block; con down; leak "BGP: туннель выключен, блокировать"; con up; see "BGP: и опять через VPN" $VPN 90
con mode address_list; see "обратно в Address-List" $VPN 120
if [ "$(lists)" = "n 1 0" ]; then echo "OK   копия списка убрана"; else echo "FAIL после BGP: $(lists)"; fail=1; fi
ros '/routing/bgp/connection/remove [find name=awg31]; /routing/bgp/instance/remove [find name=awg31]; /routing/filter/rule/remove [find chain=awg31-in]; /routing/rule/remove [find comment=awg31_bgp]; /routing/table/remove [find name=awg31-bgp]' || true
con rules ""; con device vpn; see "снова через VPN" $VPN

echo "--- консоль только с выбранных адресов"
ip -n client addr add 192.168.88.11/24 dev c1
from() { ip netns exec client curl -sk -m 10 -o /dev/null -w '%{http_code}' --interface "$1" https://192.168.253.2:8443/ || true; }
con access on; a=$(from 192.168.88.10) b=$(from 192.168.88.11); con access off; c=$(from 192.168.88.11)
if [ "$a$b$c" = 200403200 ]; then echo "OK   свой адрес $a, чужой $b, выключено $c"; else echo "FAIL доступ: свой $a, чужой $b, выключено $c"; fail=1; fi
ip -n client addr del 192.168.88.11/24 dev c1
# расход считается раз в минуту: ждём, пока появится
for _ in $(seq $((40 * SLOW))); do get >/dev/null; con traffic >"$W/u0.txt"; grep -q '^0 ' "$W/u0.txt" || break; sleep 3; done
# консоль передаёт изменения на роутер с паузой до 10 с: без этого остановка могла прийти раньше настройки
con sync; d=$(ros ':put [:len [/ip/firewall/address-list/find where list=awg31-dev address=192.168.88.10]]' | tr -d '\r'); [ "$d" = 1 ] || { echo "FAIL роутер не знает режим устройства: $d"; fail=1; }
T=300 ros '/container/stop [find name="awg31"]'; nap 12
# только последняя остановка: раньше в журнале есть и остановка 0.14.1, где PID 1 сигнал не ловил
ros '/log/print where topics~"container"' | tac | sed '/\*\*\* stop/q' >"$W/stop.txt" || true
if grep -q 'shutdown signal received' "$W/stop.txt" && grep -qE 'awg31: .* stopped' "$W/stop.txt" && ! grep -q 'not caught' "$W/stop.txt"; then echo "OK   контейнер остановился сам"; else echo "FAIL остановка контейнера"; tail -12 "$W/stop.txt" | cut -c1-180; fail=1; fi
 leak "контейнер остановлен"
ros '/container/start [find name="awg31"]'; [ "$SLOW" = 1 ] || con wait
n0=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true); see "контейнер запущен снова" $VPN; con login; con traffic >"$W/u1.txt"
echo "     расход до остановки: $(cat "$W/u0.txt"), после запуска: $(cat "$W/u1.txt")"
if [ "$(cut -d' ' -f1 "$W/u1.txt")" -ge "$(cut -d' ' -f1 "$W/u0.txt")" ] && [ "$(cut -d' ' -f1 "$W/u0.txt")" -gt 0 ]; then echo "OK   расход пережил остановку"; else echo "FAIL расход потерян"; fail=1; fi
echo "     прямых запросов за время запуска: $(( $(docker logs site 2>&1 | grep -c "^$DIRECT$" || true) - n0 ))"
echo "--- правило kill switch удалено изнутри"
ros '/container/shell awg31 cmd="ip rule show"' || true
ros '/container/shell awg31 cmd="ip rule del priority 300"' || true
n0=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true); for _ in $(seq 30); do M=1 get | tr '\n' ' '; sleep 0.5; done; echo
n1=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true); if [ "$n0" = "$n1" ]; then echo "OK   без правила прямых запросов 0"; else echo "FAIL без правила прямых запросов $((n1 - n0))"; fail=1; fi
see "правило вернулось" $VPN; con status
ros '/container/shell awg31 cmd="ip rule show"' || true
ros '/import check.rsc' | grep -v 'SEQ\|sent=\|status:\|code:\|downl\|durat\|^ *0 192' || true
ros '/log/print where topics~"container"' >"$W/log.txt" || true
if grep -q 'RouterOS 400' "$W/log.txt"; then echo "FAIL роутер отверг запрос консоли"; fail=1; fi
ros '/file/remove [find where name="ic.rsc" or name="bad.rsc"]' || true # файлы самого теста
traces "полное удаление" "$W/clean"
# роутер без списков WAN и LAN: их создаёт установка
ros '/interface/list/member/remove [find]; /interface/list/remove [find name=WAN]; /interface/list/remove [find name=LAN]; /ip/firewall/nat/remove [find]; /ip/firewall/nat/add chain=srcnat action=masquerade out-interface=ether1' || true
snap "$W/clean2"
echo "--- установка через меню со своими именами"
put "$TAR" "awg31-$V-linux-$arch.tar"
menu "$W/m4.txt" 9 vpn 10 vpn-sites 11 tunnel 12 my_ "" "" y
sed -n '/WHAT WILL CHANGE/,/router architecture/p' "$W/m4.txt" | head -20
names() { ros ':put ("names " . [:len [/container/find name="vpn"]] . [:len [/routing/table/find name="tunnel"]] . [:len [/ip/firewall/mangle/find comment~"^my_"]] . [:len [/ip/firewall/mangle/find comment~"^awg31_"]] . [:len [/interface/list/find name=WAN]])' | tr -d '\r'; }
if names | grep -q 'names 11901'; then echo "OK   свои имена на роутере"; else echo "FAIL свои имена: $(names)"; tail -25 "$W/m4.txt"; fail=1; fi
con wait; con setup "$(grep -oE '[0-9a-f]{32}' "$W/m4.txt" | tail -1)"; con profile vps "$W/vps.conf"; link; nap 3; con router chr-test-rest; con device
if [ "$(con list)" = vpn-sites ]; then echo "OK   контейнер знает свой список"; else echo "FAIL список: $(con list)"; fail=1; fi
see "свои имена, ничего не выбрано" $DIRECT
con scenario pick; con rules "PROXY 11.22.33.0/24"; see "свои имена: адрес попал в список vpn-sites" $VPN
con rules ""; see "свои имена: адрес ушёл" $DIRECT
con device vpn; see "свои имена: устройство через VPN" $VPN
repair my_; see "свои имена: после починки через VPN" $VPN
con undo off; menu "$W/m5.txt" 1 ""
if grep -q 'Automatic undo is off' "$W/m5.txt" && ! grep -q 'Keep the changes' "$W/m5.txt" && left | grep -q 'left 0'; then echo "OK   автоотмена выключена в консоли: вопроса нет"; else echo "FAIL переключатель"; tail -25 "$W/m5.txt"; fail=1; fi
con wait; con login; see "свои имена: после обновления через VPN" $VPN
con undo on; menu "$W/m6.txt" 1 "" n; see "свои имена: ответ n, трафик мимо VPN" $DIRECT
traces "удаление через меню: свои имена, списки WAN и LAN" "$W/clean2" menu
[ "$fail" = 0 ] || { tail -40 "$W/log.txt" | cut -c1-200; exit 1; }
echo "все проверки трафика пройдены"
