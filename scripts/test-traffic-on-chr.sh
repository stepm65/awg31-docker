#!/usr/bin/env bash
# Трафик клиента через настоящий RouterOS: клиент — CHR (контейнер awg31 из этой версии) — «интернет» с сервером
# AmneziaWG и сайтом, который отвечает адресом посетителя. Напрямую сайт видит 11.22.33.1, через VPN — 11.22.33.20.
# usage: scripts/test-traffic-on-chr.sh <awg31-….tar> [рабочая папка]   (root, docker, /dev/kvm)
set -euo pipefail
cd "$(dirname "$0")/.."
TAR=$(readlink -f "$1"); W=${2:-$(mktemp -d)}; ROS=${ROS:-7.25.3}; PORT=2222; mkdir -p "$W"
DIRECT=11.22.33.1 VPN=11.22.33.20
base=https://download.mikrotik.com/routeros/$ROS
for f in "chr-$ROS.img.zip" "all_packages-x86-$ROS.zip"; do [ -s "$W/$f" ] || curl -fsSL --retry 4 -o "$W/$f" "$base/$f"; done
unzip -qo "$W/chr-$ROS.img.zip" -d "$W"; unzip -qo "$W/all_packages-x86-$ROS.zip" "container-$ROS*.npk" -d "$W"
qemu-img resize -q -f raw "$W/chr-$ROS.img" 2G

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
read -r SK SP <<<"$(gen)"; read -r CK CP <<<"$(gen)"
J=$'Jc = 4\nJmin = 40\nJmax = 70\nS1 = 20\nS2 = 30\nH1 = 11\nH2 = 12\nH3 = 13\nH4 = 14'
printf '[Interface]\nPrivateKey = %s\nAddress = 10.66.0.1/24\nListenPort = 51820\nTable = off\n%s\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 10.66.0.2/32\n' "$SK" "$J" "$CP" >"$W/srv.conf"
printf '[Interface]\nPrivateKey = %s\nAddress = 10.66.0.2/32\n%s\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0\nEndpoint = 10.0.2.2:51820\nPersistentKeepalive = 5\n' "$CK" "$J" "$SP" >"$W/cli.conf"
docker run -d --name vps --privileged --network inet --ip $VPN -p 51820:51820/udp -v "$W/srv.conf:/etc/srv.conf:ro" --entrypoint sh "$IMG" -c \
    'mkdir -p /run/q; umask 077; cp /etc/srv.conf /run/q/srv.conf; awg-quick up /run/q/srv.conf && iptables -t nat -A POSTROUTING -s 10.66.0.0/24 -o eth0 -j MASQUERADE; echo 1 >/proc/sys/net/ipv4/ip_forward; while :; do sleep 3600; done' >/dev/null

# --- клиент 192.168.88.10 за ether2 роутера ---
ip netns add client; ip tuntap add tap0 mode tap; ip link add br0 type bridge; ip link add c0 type veth peer name c1
ip link set c1 netns client; ip link set tap0 master br0; ip link set c0 master br0; for i in br0 tap0 c0; do ip link set $i up; done
sysctl -qw net.bridge.bridge-nf-call-iptables=0 2>/dev/null || true
ip -n client link set lo up; ip -n client link set c1 up; ip -n client addr add 192.168.88.10/24 dev c1; ip -n client route add default via 192.168.88.1

qemu=""; trap '[ -z "$qemu" ] || kill "$qemu" 2>/dev/null || true' EXIT
boot() { qemu-system-x86_64 -m 1024 -smp 2 -accel kvm -display none -serial "file:$W/serial.log" -monitor none -drive "file=$W/chr-$ROS.img,format=raw,if=virtio" \
    -netdev "user,id=n,hostfwd=tcp:127.0.0.1:$PORT-:22" -device virtio-net-pci,netdev=n -netdev tap,id=l,ifname=tap0,script=no,downscript=no -device virtio-net-pci,netdev=l & qemu=$!; }
O=(-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o PubkeyAuthentication=no)
PW='' # пароль admin; у нового CHR пустой
ros() { timeout "${T:-120}" sshpass -p "$PW" ssh "${O[@]}" -p "$PORT" admin@127.0.0.1 "$@" </dev/null; }
put() { timeout 120 sshpass -p "$PW" scp "${O[@]}" -P "$PORT" "$1" "admin@127.0.0.1:$2"; }
wait_up() { for _ in $(seq 60); do ros ':put up' 2>/dev/null | grep -q up && return 0; sleep 3; done; echo "RouterOS не ответил" >&2; exit 1; }
boot; wait_up; put "$(ls "$W"/container-*.npk | head -1)" container.npk; ros '/system/reboot' || true; sleep 15; wait_up
T=8 ros '/system/device-mode/update container=yes' >/dev/null || true; kill -9 "$qemu"; sleep 1; boot; wait_up
ros '/ipv6/settings/set disable-ipv6=yes; /ip/address/add address=192.168.88.1/24 interface=ether2; /interface/list/add name=LAN; /interface/list/add name=WAN; /interface/list/member/add list=LAN interface=ether2; /interface/list/member/add list=WAN interface=ether1; /ip/firewall/nat/add chain=srcnat action=masquerade out-interface-list=WAN'

fail=0
get() { ip netns exec client curl -s -m "${M:-4}" http://11.22.33.10/ || echo нет; }
see() { # название ожидаемый-адрес: ждём до 40 с, пока сайт увидит нужный адрес
    local got=""; for _ in $(seq 20); do got=$(get); [ "$got" = "$2" ] && break; sleep 2; done
    if [ "$got" = "$2" ]; then echo "OK   $1: $got"; else echo "FAIL $1: $got вместо $2"; fail=1; fi
}
con() { ip netns exec client python3 scripts/traffic-api.py "$@"; }
# Настройки роутера и всё, чего нет в export: пользователи, сертификаты, файлы, диски, списки, переменные
snap() {
    ros '/export show-sensitive terse' | tr -d '\r' | grep -v '^#' >"$1"
    ros ':foreach i in=[/user/find] do={ :put ("user " . [/user/get $i name]) }; :foreach i in=[/user/group/find] do={ :put ("group " . [/user/group/get $i name]) }; :foreach i in=[/certificate/find] do={ :put ("cert " . [/certificate/get $i name]) }; :foreach i in=[/file/find] do={ :put ("file " . [/file/get $i name]) }; :foreach i in=[/system/script/environment/find] do={ :put ("env " . [/system/script/environment/get $i name]) }; :foreach i in=[/disk/find] do={ :put ("disk " . [/disk/get $i slot]) }; :foreach i in=[/ip/firewall/address-list/find] do={ :put ("list " . [/ip/firewall/address-list/get $i list]) }' | tr -d '\r' | sort >>"$1"
}
traces() { # название файл-до [menu]: удалить всё (командой или через меню) и сравнить
    if [ "${3:-}" = menu ]; then
        put routeros/install.rsc install.rsc; put routeros/uninstall.rsc awg31-uninstall.rsc
        python3 scripts/chr-menu.py "$PORT" "$PW" 3 y 2 DELETE >"$W/un.txt" 2>&1 || true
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
V=$(tr -d ' \n' < VERSION); put "$TAR" "awg31-$V-linux-amd64.tar"; for f in install-container check; do put routeros/$f.rsc $f.rsc; done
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
T=600 ros ":global AWG31TAR \"awg31-$V-linux-amd64.tar\"; :global AWG31KEEPTAR true; /import bad.rsc" >"$W/bad.txt" 2>&1 || true
if grep -q 'was NOT applied' "$W/bad.txt" && ! grep -q '^applying' "$W/bad.txt"; then echo "OK   чужой router-setup.rsc не выполнен"; else echo "FAIL чужой router-setup.rsc"; tail -20 "$W/bad.txt"; fail=1; fi
T=600 ros ":global AWG31TAR \"awg31-$V-linux-amd64.tar\"; /import install-container.rsc" | tee "$W/inst.txt" | tail -12 || true
if grep -q 'checksum is correct' "$W/inst.txt"; then echo "OK   контрольная сумма router-setup.rsc сошлась"; else echo "FAIL контрольная сумма"; fail=1; fi
TOKEN=$(grep -oE '[0-9a-f]{32}' "$W/inst.txt" | tail -1); sleep 12
con setup "$TOKEN"; con profile "$W/cli.conf"
ros '/user/group/add name=awg31 policy=read,write,api,rest-api; /user/add name=awg31 group=awg31 address=192.168.253.2/32 password="chr-test-rest"; /certificate/add name=awg31-www common-name=router days-valid=3650; /certificate/sign awg31-www; :if ([:len [/ip/service/find name=www-ssl disabled=yes]] > 0) do={ /ip/service/set www-ssl certificate=awg31-www address=192.168.253.2/32 disabled=no }' || true
sleep 3; con router chr-test-rest; con device; sleep 5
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
con rules ""; see "правило убрано: адрес ушёл из списка" $DIRECT
con scenario all; see "снова весь трафик" $VPN

echo "--- туннель пропал: наружу напрямую не должно уйти ничего"
leak() { # название: 25 с запросов; сайт не должен увидеть прямой адрес
    local n0 n1; n0=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true)
    for _ in $(seq 25); do M=1 get >/dev/null; done
    n1=$(docker logs site 2>&1 | grep -c "^$DIRECT$" || true)
    if [ "$n0" = "$n1" ]; then echo "OK   $1: прямых запросов 0"; else echo "FAIL $1: прямых запросов $((n1 - n0))"; fail=1; fi
}
docker pause vps >/dev/null; leak "сервер VPN не отвечает"; docker unpause vps >/dev/null; see "сервер вернулся" $VPN
con down; leak "туннель выключен"; con up; see "туннель включён" $VPN
# расход считается раз в минуту: ждём, пока появится
for _ in $(seq 40); do get >/dev/null; con traffic >"$W/u0.txt"; grep -q '^0 ' "$W/u0.txt" || break; sleep 3; done
T=300 ros '/container/stop [find name="awg31"]'; sleep 12
# только последняя остановка: раньше в журнале есть и остановка 0.14.1, где PID 1 сигнал не ловил
ros '/log/print where topics~"container"' | tac | sed '/\*\*\* stop/q' >"$W/stop.txt" || true
if grep -q 'shutdown signal received' "$W/stop.txt" && grep -qE 'awg31: .* stopped' "$W/stop.txt" && ! grep -q 'not caught' "$W/stop.txt"; then echo "OK   контейнер остановился сам"; else echo "FAIL остановка контейнера"; tail -12 "$W/stop.txt" | cut -c1-180; fail=1; fi
 leak "контейнер остановлен"
ros '/container/start [find name="awg31"]'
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
# с пустым паролем RouterOS в терминале первым делом просит его сменить, а меню нужен терминал
ros '/user/set admin password=chr-test-only' || true; PW=chr-test-only
snap "$W/clean2"; put "$TAR" "awg31-$V-linux-amd64.tar"; put routeros/install-container.rsc install-container.rsc
T=600 ros ":global AWG31TAR \"awg31-$V-linux-amd64.tar\"; /import install-container.rsc" >"$W/i2.txt" 2>&1 || true
if ros ':put [:len [/interface/list/find name=WAN]]' | grep -q 1; then traces "удаление через меню, со списками WAN и LAN" "$W/clean2" menu; else echo "FAIL вторая установка"; tail -15 "$W/i2.txt"; fail=1; fi
[ "$fail" = 0 ] || { tail -40 "$W/log.txt" | cut -c1-200; exit 1; }
echo "все проверки трафика пройдены"
