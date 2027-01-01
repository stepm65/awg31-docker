#!/usr/bin/env python3
"""Сколько пакетов ушло к сайту: читает «/tool/sniffer/packet/print terse» (scripts/test-traffic-on-chr.sh).
Не считаются соединения, где первым идёт пакет от сайта: он досылает ответы на то, что закрылось до перехвата.
Вывод, в котором ничего не разобрать, — это ошибка, а не ноль."""
import re
import sys

site, first, sent = sys.argv[1], {}, 0
for line in sys.stdin:
    src, dst = (re.search(k + r"-address=([\d.]+)(?::(\d+))?", line) for k in ("src", "dst"))
    if not src or not dst:
        if line.strip():
            sys.exit(f"не разобрать: {line.strip()[:200]}")
        continue
    out = dst[1] == site
    who = (src if out else dst).groups()
    sent += out and first.setdefault(who, out)
    first.setdefault(who, out)
print(sent)
