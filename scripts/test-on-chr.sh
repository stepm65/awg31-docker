#!/usr/bin/env bash
# Скрипты routeros/*.rsc на настоящем RouterOS: CHR запускается в QEMU, каждый файл проходит
# «/import … verbose=yes dry-run» (разбор без изменений). Имитатор и статическая проверка не знают всех
# правил разбора: «!gateway6» прошёл обе и сломал установку в версиях 0.10.0–0.14.0.
# usage: scripts/test-on-chr.sh [рабочая папка]     нужны qemu-system-x86, sshpass, unzip, curl, /dev/kvm
set -euo pipefail
cd "$(dirname "$0")/.."
ROS=${ROS:-7.25.3}
W=${1:-$(mktemp -d)}
PORT=${PORT:-2222}
mkdir -p "$W"

base=https://download.mikrotik.com/routeros/$ROS
for f in "chr-$ROS.img.zip" "all_packages-x86-$ROS.zip"; do
    [ -s "$W/$f" ] || curl -fsSL --retry 4 --retry-delay 5 -o "$W/$f" "$base/$f"
done
# те же файлы, на которых проверка написана; для другой версии RouterOS суммы нужно обновить
if [ "$ROS" = 7.25.3 ]; then
    (cd "$W" && sha256sum -c --quiet - <<'SUM'
ef2a64816834a4b178a7e21e2976377b3dd5c79dff4cba9d2e3deb3b0518b1d5  chr-7.25.3.img.zip
22dbb100defb05a4abcb34e1f6a9d6192becb17280362cfc5efe1cf362254884  all_packages-x86-7.25.3.zip
SUM
    )
fi
unzip -qo "$W/chr-$ROS.img.zip" -d "$W"
unzip -qo "$W/all_packages-x86-$ROS.zip" "container-$ROS*.npk" -d "$W"

qemu=""
trap '[ -z "$qemu" ] || kill "$qemu" 2>/dev/null || true' EXIT
accel=tcg; [ -w /dev/kvm ] && accel=kvm
echo "RouterOS $ROS, ускорение $accel"
qemu-system-x86_64 -m 1024 -smp 2 -accel $accel -display none -serial "file:$W/serial.log" -monitor none \
    -drive "file=$W/chr-$ROS.img,format=raw,if=virtio" \
    -netdev "user,id=n,hostfwd=tcp:127.0.0.1:$PORT-:22" -device virtio-net-pci,netdev=n &
qemu=$!

# у нового CHR пользователь admin без пароля; наружу порт не открыт
O=(-o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o PubkeyAuthentication=no)
ros() { timeout 120 sshpass -p '' ssh "${O[@]}" -p "$PORT" admin@127.0.0.1 "$@" </dev/null; }
put() { timeout 120 sshpass -p '' scp "${O[@]}" -P "$PORT" "$1" "admin@127.0.0.1:$2"; }
wait_up() {
    for _ in $(seq 60); do
        if ros ':put up' 2>/dev/null | grep -q up; then return 0; fi
        sleep 3
    done
    echo "RouterOS не ответил по SSH" >&2; tail -c 2000 "$W/serial.log" >&2 || true; exit 1
}
wait_up
put "$(ls "$W"/container-*.npk | head -1)" container.npk
ros '/system/reboot' || true
sleep 15
wait_up
ros ':put ([/system/resource/get version] . ", container packages: " . [:len [/system/package/find where name="container"]])'

fail=0
check() { # файл -> 0, если RouterOS разобрал его весь
    put "$1" t.rsc
    ros '/import t.rsc verbose=yes dry-run' >"$W/out.txt" 2>&1 || true
    grep -q '#line' "$W/out.txt" || { echo "нет ответа проверки:"; tail -5 "$W/out.txt"; return 2; }
    ! grep -E '\(line [0-9]+ column [0-9]+\)|Script Error|error\(s\)' "$W/out.txt"
}
# сначала сама проверка: верный файл проходит, испорченный нет
printf ':put "x"\n' >"$W/good.rsc"
printf ':if (false) do={ /interface/veth/set [find name="x"] !gateway6 }\n' >"$W/bad.rsc"
check "$W/good.rsc" || { echo "FAIL верный файл не прошёл"; exit 1; }
rc=0; check "$W/bad.rsc" >/dev/null || rc=$?
[ "$rc" = 1 ] || { echo "FAIL испорченный файл прошёл (код $rc)"; exit 1; }
echo "OK   проверка различает верный и испорченный файл"
for f in routeros/*.rsc; do
    if check "$f"; then echo "OK   $f"; else echo "FAIL $f"; fail=1; fi
done

# Перенастройка veth: тот же кусок, что в install-container.rsc. IPv6 выключили — шлюз надо снять до
# смены адреса, иначе «gateway6 not reachable» (обновление с версий, где IPv6 на veth был всегда).
{
    echo '{ :local vname "t"; :local v6 false; :local rip "10.9.8.1"; :local rip6 ""; :local vaddr "10.9.8.2/30"'
    echo '/interface/veth/add name="t" address=10.9.9.2/30,fd00::2/64 gateway=10.9.9.1 gateway6=fd00::1'
    echo ':put ("before: [" . [:tostr [/interface/veth/get [find name="t"] gateway6]] . "]")'
    sed -n '/# Шлюз обязан быть достижим/,/ is now "/p' routeros/install-container.rsc
    echo ':put ("after: [" . [:tostr [/interface/veth/get [find name="t"] gateway6]] . "] " . [:tostr [/interface/veth/get [find name="t"] address]]) }'
} >"$W/veth.rsc"
put "$W/veth.rsc" t.rsc
ros '/import t.rsc' | tee "$W/veth.txt"
if grep -q '^before: \[fd00::1\]' "$W/veth.txt" && grep -q '^after: \[\] 10.9.8.2/30' "$W/veth.txt"; then
    echo "OK   адрес veth меняется, шлюз IPv6 снимается"
else
    echo "FAIL перенастройка veth"; fail=1
fi
[ "$fail" = 0 ] || exit 1
echo "все скрипты разобраны RouterOS $ROS"
