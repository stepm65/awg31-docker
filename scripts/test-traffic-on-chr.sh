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
        s.send_response(200); s.end_headers(); s.wfile.write(s.client_address[0].encode()); print(s.client_address[0], flush=True); import time; print('P', time.time(), *s.client_address, flush=True)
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
leak() { # название: 25 с запросов; сайт не должен увидеть прямой адрес
    local n0 n1; n0=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true)
    for _ in $(seq 25); do M=1 get >/dev/null; done
    n1=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true)
    if [ "$n0" = "$n1" ]; then echo "OK   $1: прямых запросов 0"; else echo "FAIL $1: прямых запросов $((n1 - n0))"; fail=1; fi
}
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
con mode address_list; see "обратно в Address-List" $VPN 120
chk() { ros ':put ("dev " . [:len [/ip/firewall/address-list/find list=awg31-dev]] . " list " . [:len [/ip/firewall/address-list/find list=awg31]])' | tr -d '\r'; }
for k in 1 2 3; do for how in сразу sync; do
    con device ""; con rules "PROXY 11.22.33.0/24"; con sync; see "через правило" $VPN
    con rules ""; con device vpn; see "через режим" $VPN; [ $how = сразу ] || con sync
    echo "круг $k $how, на роутере: $(chk)"; stopct; nap 5; f=$fail; leak "$k $how"; fail=$f; startct
done; done

exit $fail
