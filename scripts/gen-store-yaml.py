#!/usr/bin/env python3
"""routeros/store.yaml — тот же routeros/app.yaml, но массивом: так выглядит магазин приложений
RouterOS (/app/settings app-store-urls). Файл собирается из app.yaml, чтобы они не расходились.

  scripts/gen-store-yaml.py          записать routeros/store.yaml
  scripts/gen-store-yaml.py --check  проверить, что routeros/store.yaml актуален и разбирается в тот же
                                     словарь, что app.yaml (для CI)
"""
import os
import sys

import yaml

root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
app_path = os.path.join(root, "routeros", "app.yaml")
store_path = os.path.join(root, "routeros", "store.yaml")


def build(text):
    lines = text.rstrip("\n").split("\n")
    i = 0
    while i < len(lines) and (lines[i].startswith("#") or not lines[i].strip()):
        i += 1
    head, body = lines[:i], lines[i:]
    out = list(head)
    out.append("- " + body[0])
    out += [("  " + l) if l.strip() else l for l in body[1:]]
    return "\n".join(out) + "\n"


def main():
    app = open(app_path, encoding="utf-8").read()
    want = build(app)
    if "--check" in sys.argv[1:]:
        if not os.path.exists(store_path):
            print("FAIL routeros/store.yaml нет: scripts/gen-store-yaml.py")
            return 1
        have = open(store_path, encoding="utf-8").read()
        if have != want:
            print("FAIL routeros/store.yaml устарел: scripts/gen-store-yaml.py")
            return 1
        doc = yaml.safe_load(have)
        if not isinstance(doc, list) or len(doc) != 1 or doc[0] != yaml.safe_load(app):
            print("FAIL routeros/store.yaml: не массив из одного приложения app.yaml")
            return 1
        print("OK   routeros/store.yaml")
        return 0
    open(store_path, "w", encoding="utf-8").write(want)
    print("записан routeros/store.yaml")
    return 0


sys.exit(main())
