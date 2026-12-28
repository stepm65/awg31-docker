#!/usr/bin/env bash
# Проверка scripts/release-assets.sh на подставных архивах.
set -euo pipefail
cd "$(dirname "$0")/.."
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
v="$(tr -d ' \n' < VERSION)"
if bash scripts/release-assets.sh "$t" >/dev/null 2>&1; then echo "FAIL пустой каталог принят"; exit 1; fi
for a in arm64 arm-v7 amd64 arm-v5; do echo "$a" > "$t/awg31-$v-linux-$a.tar"; done
IMAGE_DIGEST=sha256:test bash scripts/release-assets.sh "$t" >/dev/null
(cd "$t" && sha256sum --quiet -c SHA256SUMS)
python3 - "$t" "$v" <<'PY'
import json, os, sys
d, v = sys.argv[1:]
info = json.load(open(os.path.join(d, "BUILD-INFO.json"), encoding="utf-8"))
sums = {l.split()[1]: l.split()[0] for l in open(os.path.join(d, "SHA256SUMS"))}
have = set(os.listdir(d)) - {"SHA256SUMS"}
assert set(sums) == have, (set(sums) ^ have)
assert {"install.rsc", "install-container.rsc", "router-setup.rsc", "uninstall.rsc", "check.rsc", "plan.rsc", "app.yaml", "store.yaml", "BUILD-INFO.json"} <= have, have
assert info["version"] == v and info["image"]["digest"] == "sha256:test" and info["base_image"], info
assert {f["name"]: f["sha256"] for f in info["files"]} == {k: s for k, s in sums.items() if k != "BUILD-INFO.json"}
PY
echo "OK   файлы релиза, SHA256SUMS и BUILD-INFO.json"
