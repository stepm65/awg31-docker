#!/usr/bin/env python3
"""Контрольная сумма router-setup.rsc в install-container.rsc: роутер сверяет с ней скрипт, который отдал
контейнер, и только потом выполняет. Сумма считается от того, что попадает в образ, то есть без
строк-комментариев (scripts/slim-static.sh).   usage: router_setup_sum.py [--write]"""
import functools
import hashlib
import re
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
LINE = re.compile(r':local rsum "([0-9a-f]*)"')


@functools.lru_cache
def slim():
    """Скрипт таким, каким его соберёт Dockerfile."""
    with tempfile.TemporaryDirectory() as t:
        f = Path(t) / "router-setup.rsc"
        f.write_bytes((ROOT / "routeros/router-setup.rsc").read_bytes())
        (Path(t) / "x.js").write_text("")
        (Path(t) / "x.css").write_text("")
        subprocess.run(["sh", str(ROOT / "scripts/slim-static.sh"), t, str(f)], check=True)
        return f.read_bytes()


def main():
    p = ROOT / "routeros/install-container.rsc"
    text, want = p.read_text(encoding="utf-8"), hashlib.sha512(slim()).hexdigest()
    have = LINE.findall(text)
    if len(have) != 1:
        sys.exit("FAIL в install-container.rsc нет строки :local rsum")
    if have[0] == want:
        print("OK   контрольная сумма router-setup.rsc")
    elif "--write" in sys.argv:
        p.write_text(LINE.sub(f':local rsum "{want}"', text), encoding="utf-8")
        print("записано", want[:16] + "…")
    else:
        sys.exit("FAIL контрольная сумма router-setup.rsc устарела: scripts/router_setup_sum.py --write")


if __name__ == "__main__":
    main()
