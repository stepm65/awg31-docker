#!/usr/bin/env python3
"""Сколько пакетов ушло к сайту: читает «/tool/sniffer/packet/print terse» (scripts/test-traffic-on-chr.sh).
RouterOS печатает в нём сам кадр в шестнадцатеричном виде, адреса берутся оттуда.
Не считаются соединения, где первым идёт пакет от сайта: он досылает ответы на то, что закрылось до перехвата.
Вывод, в котором ничего не разобрать, — это ошибка, а не ноль."""
import re
import sys

site, first, sent = sys.argv[1], {}, 0
for line in sys.stdin:
    if not line.strip():
        continue
    row = dict(re.findall(r"(00[0-3]0): ((?:[0-9a-f]{2} {1,2}){1,16})", line))
    f = bytes.fromhex("".join(row.get(k, "") for k in ("0000", "0010", "0020")))
    if len(f) < 38 or f[12:14] != b"\x08\x00":
        sys.exit(f"не разобрать: {line.strip()[:200]}")
    at = 14 + 4 * (f[14] & 15)
    src, dst = (".".join(map(str, f[i:i + 4])) for i in (26, 30))
    if site not in (src, dst):
        continue
    out = dst == site
    who = (src, f[at:at + 2]) if out else (dst, f[at + 2:at + 4])
    sent += first.setdefault(who, out) and out
print(sent)
