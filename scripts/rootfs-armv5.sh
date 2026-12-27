#!/bin/sh
# Собирает файловую систему образа ARMv5 из установленных пакетов Debian armel: только нужные
# программы и библиотеки, на которые они ссылаются. Запускается внутри Dockerfile.armv5.
#   sh rootfs-armv5.sh /rootfs
set -eu
R="${1:?usage: rootfs-armv5.sh <rootfs>}"
say() { printf '[armv5] %s\n' "$*"; }
mkdir -p "$R/usr/bin" "$R/usr/sbin" "$R/usr/lib" "$R/etc" "$R/proc" "$R/sys" "$R/dev" "$R/root" "$R/run/awg31" "$R/data" "$R/var"
for l in bin sbin lib; do ln -s "usr/$l" "$R/$l"; done
ln -s /run "$R/var/run"
mkdir -m 1777 "$R/tmp"
chmod 700 "$R/data" "$R/run/awg31" "$R/root"

put() { # put <программа> <куда>
    src=$(readlink -f "$(command -v "$1" || echo "$1")")
    [ -f "$src" ] || { say "not found: $1"; exit 1; }
    cp "$src" "$R/$2"; chmod 0755 "$R/$2"
}
put bash usr/bin/bash
put ip usr/sbin/ip
put conntrack usr/sbin/conntrack
put tini-static usr/sbin/tini
put resolvconf usr/sbin/resolvconf
put busybox usr/bin/busybox
put xtables-legacy-multi usr/sbin/xtables-legacy-multi
mkdir -p "$R/usr/lib/resolvconf"
cp -r /usr/lib/resolvconf/. "$R/usr/lib/resolvconf/" 2>/dev/null || true
cp /etc/resolvconf.conf "$R/etc/" 2>/dev/null || true
for t in iptables iptables-save iptables-restore ip6tables ip6tables-save ip6tables-restore; do
    ln -s xtables-legacy-multi "$R/usr/sbin/$t"
    ln -s xtables-legacy-multi "$R/usr/sbin/$(echo "$t" | sed 's/^\(ip6*tables\)/\1-legacy/')"
done
# всё, чего нет отдельной программой, — команды busybox
for a in $("$R/usr/bin/busybox" --list); do
    [ -e "$R/usr/bin/$a" ] || [ -e "$R/usr/sbin/$a" ] || ln -s busybox "$R/usr/bin/$a"
done
ln -sf bash "$R/usr/bin/sh" # ash в busybox-static Debian собран без части возможностей entrypoint.sh
# чего нет в busybox Debian, берём обычной программой
for a in sysctl awk mknod find grep sed sort stat readlink mktemp od head tail cut tr uname date sleep mount umount install; do
    [ -e "$R/usr/bin/$a" ] || [ -e "$R/usr/sbin/$a" ] || { say "busybox has no $a, taking the full one"; put "$a" "usr/bin/$a"; }
done

# модули iptables: те же, что в основном образе (scripts/slim-rootfs.sh)
keep='standard tcp udp icmp icmp6 MASQUERADE SNAT DNAT REDIRECT TCPMSS mark MARK connmark CONNMARK conntrack state comment addrtype multiport limit REJECT LOG NAT'
X=$(dirname "$(find /usr/lib -name 'libxt_standard.so' | head -1)")
mkdir -p "$R$X"
for k in $keep; do
    for f in "$X/libxt_$k.so" "$X/libipt_$k.so" "$X/libip6t_$k.so"; do [ -e "$f" ] && cp -L "$f" "$R$X/" || true; done
done

# библиотеки: всё, что называет ldd у программ и модулей, вместе с загрузчиком
for f in $(find "$R" -type f \( -perm -u+x -o -name '*.so' \)) /usr/bin/awg; do
    ldd "$f" 2>/dev/null | sed -n 's/.*=> \(\/[^ ]*\).*/\1/p; s/^[[:space:]]*\(\/[^ ]*ld-linux[^ ]*\).*/\1/p'
done | sort -u | while read -r lib; do
    d="$R/usr/${lib#/}"; case "$lib" in /usr/*) d="$R$lib" ;; esac
    [ -e "$d" ] && continue
    mkdir -p "$(dirname "$d")"; cp -L "$lib" "$d"
done

mkdir -p "$R/etc/ssl/certs" "$R/etc/iproute2"
cp -L /etc/ssl/certs/ca-certificates.crt "$R/etc/ssl/certs/"
cp /usr/share/iproute2/rt_* "$R/etc/iproute2/" 2>/dev/null || cp /etc/iproute2/rt_* "$R/etc/iproute2/" 2>/dev/null || true
cp /etc/protocols /etc/services "$R/etc/" 2>/dev/null || true
echo 'root:x:0:0:root:/root:/bin/sh' > "$R/etc/passwd"
echo 'root:x:0:' > "$R/etc/group"
printf 'hosts: files dns\n' > "$R/etc/nsswitch.conf"
find "$R" -type f \( -perm -u+x -o -name '*.so*' \) -exec strip --strip-unneeded {} + 2>/dev/null || true
say "rootfs: $(du -sk "$R" | cut -f1) KiB"
find "$R" -type f -size +200k -exec ls -l {} + | awk '{print "[armv5] " $5, $9}' | sort -k2 -rn
