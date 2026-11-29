#!/bin/sh
# Ужимает файловую систему образа, собранную через «apk add --root» (стадия rootfs в
# Dockerfile). Цель — поместиться во флеш-память роутеров: убираем всё, что не нужно
# во время работы, и библиотеки, на которые больше никто не ссылается.
#
#   sh scripts/slim-rootfs.sh /rootfs
#
# Нужен readelf (пакет binutils) в сборочном окружении, не в самом образе: он читает
# ELF любой архитектуры, поэтому работает и при кросс-сборке.
set -eu
R="${1:?usage: slim-rootfs.sh <rootfs>}"
cd "$R"

say() { printf '[slim] %s\n' "$*"; }
before=$(du -sk . | cut -f1)

# 1. Модули iptables: из ~110 нужны те, что использует awgd, awg-quick и типичные
#    PostUp/PostDown профилей (NAT, MSS, марки, FORWARD/INPUT по портам).
keep_xt='standard tcp udp icmp icmp6 MASQUERADE SNAT DNAT REDIRECT TCPMSS mark MARK
connmark CONNMARK conntrack state comment addrtype multiport limit REJECT LOG NAT'
if [ -d usr/lib/xtables ]; then
    for f in usr/lib/xtables/*.so; do
        n=${f##*/}; n=${n%.so}; n=${n#libxt_}; n=${n#libipt_}; n=${n#libip6t_}
        keep=0
        for k in $keep_xt; do [ "$n" = "$k" ] && keep=1 && break; done
        if [ $keep = 1 ]; then
            # MASQUERADE, SNAT, DNAT, REDIRECT — ссылки на libxt_NAT.so и т. п.: цель тоже нужна
            [ -L "$f" ] && echo "usr/lib/xtables/$(readlink "$f")" >> /tmp/slim-xt-keep
        else
            echo "$f" >> /tmp/slim-xt-drop
        fi
    done
    touch /tmp/slim-xt-keep /tmp/slim-xt-drop
    while read -r f; do grep -qxF "$f" /tmp/slim-xt-keep || rm -f "$f"; done < /tmp/slim-xt-drop
    rm -f /tmp/slim-xt-keep /tmp/slim-xt-drop
    for f in usr/lib/xtables/*.so; do [ -e "$f" ] || { say "dangling iptables module $f"; exit 1; }; done
    say "iptables modules kept: $(ls usr/lib/xtables | wc -l)"
fi

# 2. iptables работает в режиме legacy (ядро RouterOS без nf_tables): nft-вариант не нужен.
rm -f usr/sbin/xtables-nft-multi usr/sbin/*-nft usr/sbin/*-nft-save usr/sbin/*-nft-restore \
      usr/sbin/ebtables* usr/sbin/arptables* usr/sbin/iptables-translate usr/sbin/ip6tables-translate \
      usr/sbin/iptables-restore-translate usr/sbin/ip6tables-restore-translate usr/sbin/xtables-monitor \
      usr/sbin/iptables-apply usr/sbin/ip6tables-apply
# Имена в Alpine: iptables-legacy, iptables-legacy-save, iptables-legacy-restore.
# (До 0.9.5 ссылки вели на несуществующие iptables-restore-legacy: iptables-restore
# не работал, а с ним и полнотуннельный режим awg-quick без Table = off.)
if [ -d usr/sbin ]; then
    for t in iptables iptables-save iptables-restore ip6tables ip6tables-save ip6tables-restore; do
        l=$(echo "$t" | sed 's/^\(ip6*tables\)/\1-legacy/')
        [ -e "usr/sbin/$l" ] || { say "usr/sbin/$l not found"; exit 1; }
        ln -sf "$l" "usr/sbin/$t"
    done
fi

# 3. Загружаемые встроенные команды bash и прочее для интерактивной работы.
rm -rf usr/lib/bash usr/share/bash-completion etc/bash

# 4. conntrack-tools: нужен только conntrack (мониторинг), не демон и не nfct.
rm -rf usr/sbin/conntrackd usr/sbin/nfct usr/lib/conntrack-tools etc/conntrackd

# 5. Менеджер пакетов и всё, что нужно только ему (OpenSSL уходит ниже вместе с ним).
rm -rf sbin/apk usr/sbin/apk etc/apk lib/apk usr/lib/apk var/cache/apk usr/share/apk
rm -rf usr/bin/ssl_client usr/bin/c_rehash usr/bin/openssl etc/ssl/misc etc/ssl/openssl.cnf* etc/ssl/ct_log_list.cnf*

# 6. Документация, справка, заголовки.
rm -rf usr/share/man usr/share/doc usr/share/info usr/include usr/share/pkgconfig usr/lib/pkgconfig usr/share/misc

# 7. Библиотеки, на которые никто не ссылается. Корни — все ELF вне каталогов
#    библиотек плюс модули iptables (их подгружает dlopen).
is_elf() { [ -f "$1" ] && [ ! -L "$1" ] && [ "$(head -c 4 "$1" 2>/dev/null | od -An -c | tr -d ' ')" = '177ELF' ]; }
needed_of() { readelf -d "$1" 2>/dev/null | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p'; }
all_elf() { find . -type f | sed 's#^\./##' | while read -r f; do is_elf "$f" && echo "$f"; done; }
resolve() { for d in lib usr/lib; do if [ -e "$d/$1" ]; then echo "$d/$1"; return 0; fi; done; return 1; }
work=$(mktemp -d)
: > "$work/keep"
all_elf | grep -vE '^(usr/)?lib/[^/]*\.so' > "$work/roots" || true
ls usr/lib/xtables/*.so >> "$work/roots" 2>/dev/null || true
say "ELF roots: $(wc -l < "$work/roots")"
queue=$(cat "$work/roots")
while [ -n "$queue" ]; do
    next=""
    for f in $queue; do
        for n in $(needed_of "$f"); do
            p=$(resolve "$n") || continue
            grep -qxF "$p" "$work/keep" && continue
            echo "$p" >> "$work/keep"
            real=$(readlink -f "$p"); real=${real#"$R"/}
            [ "$real" = "$p" ] || echo "$real" >> "$work/keep"
            next="$next $p"
        done
    done
    queue=$next
done
for f in lib/*.so* usr/lib/*.so*; do
    [ -e "$f" ] || [ -L "$f" ] || continue
    case "$f" in lib/ld-musl-*|lib/libc.musl-*) continue ;; esac
    grep -qxF "$f" "$work/keep" && continue
    if [ -L "$f" ]; then
        # libfoo.so.1 -> libfoo.so.1.2.3: оставляем, если нужна цель
        t=$(readlink -f "$f"); t=${t#"$R"/}
        grep -qxF "$t" "$work/keep" && continue
    fi
    rm -f "$f"
    say "removed unused $f"
done
rm -rf "$work"

# 8. Проверка: у каждого ELF должны находиться все его библиотеки.
fail=0
all_elf | while read -r f; do
    for n in $(needed_of "$f"); do
        [ -n "$(resolve "$n")" ] || { echo "[slim] MISSING $n for $f" >&2; echo x; }
    done
done | grep -q x && fail=1
[ $fail = 0 ] || { say "missing libraries, see above"; exit 1; }

after=$(du -sk . | cut -f1)
say "rootfs: ${before} KiB -> ${after} KiB"
