#!/usr/bin/env python3
"""Пересжимает слои архива образа (docker save) плотнее: libdeflate, уровень 12. Содержимое слоёв не меняется,
архив меньше примерно на 6 %. Имена файлов в архиве — суммы их содержимого, поэтому описания переписываются.
usage: scripts/repack-tar.py <архив.tar>      нужен libdeflate-gzip (пакет libdeflate-tools)"""
import gzip
import hashlib
import io
import json
import os
import subprocess
import sys
import tarfile


def sha(b):
    return hashlib.sha256(b).hexdigest()


path = sys.argv[1]
entries, data = [], {}
with tarfile.open(path) as t:
    for m in t:
        entries.append(m)
        if m.isfile():
            data[m.name] = t.extractfile(m).read()

manifest = json.loads(data["manifest.json"])
if len(manifest) != 1:
    sys.exit("repack: в архиве не один образ")
image, renamed, sizes = manifest[0], {}, {}
diffs = json.loads(data[image["Config"]])["rootfs"]["diff_ids"]
if len(diffs) != len(image["Layers"]):
    sys.exit("repack: слоёв не столько, сколько в описании образа")
B = "blobs/sha256/"


def put(old, new):
    """Заменяет файл архива и запоминает его новое имя."""
    if not old.startswith(B) or sha(data[old]) != old[len(B):]:
        sys.exit(f"repack: имя {old} — не сумма содержимого")
    name = B + sha(new)
    renamed[old], data[name] = name, new
    sizes[name] = len(new)


for layer, diff in zip(image["Layers"], diffs):
    raw = gzip.decompress(data[layer])
    if "sha256:" + sha(raw) != diff:
        sys.exit(f"repack: содержимое слоя {layer} не сходится с описанием образа")
    new = subprocess.run(["libdeflate-gzip", "-12", "-c"], input=raw, stdout=subprocess.PIPE, check=True).stdout
    if gzip.decompress(new) != raw:
        sys.exit("repack: слой после сжатия другой")
    if len(new) < len(data[layer]):
        put(layer, new)


def fix(d):
    """Описание файла: новая сумма и размер."""
    n = renamed.get(B + d["digest"].removeprefix("sha256:"))
    if n:
        d["digest"], d["size"] = "sha256:" + n[len(B):], sizes[n]


def dump(v):
    return json.dumps(v, separators=(",", ":")).encode()


if renamed:
    index = json.loads(data["index.json"])
    for d in index["manifests"]:
        old = B + d["digest"].removeprefix("sha256:")
        m = json.loads(data[old])
        for x in m["layers"]:
            fix(x)
        put(old, dump(m))
        fix(d)
    data["index.json"] = dump(index)
    image["Layers"] = [renamed.get(x, x) for x in image["Layers"]]
    data["manifest.json"] = dump(manifest)

before = os.path.getsize(path)
with tarfile.open(path + ".new", "w", format=tarfile.USTAR_FORMAT) as t:
    for m in entries:
        if m.isfile():
            m.name = renamed.get(m.name, m.name)
            m.size = len(data[m.name])
            t.addfile(m, io.BytesIO(data[m.name]))
        else:
            t.addfile(m)
os.replace(path + ".new", path)
print(f"{os.path.basename(path)}: {before} -> {os.path.getsize(path)} байт")
