#!/usr/bin/env bash
# Собирает файлы релиза в один каталог и описывает их.
#   usage: scripts/release-assets.sh [каталог]      (по умолчанию dist, где уже лежат .tar)
# Добавляет скрипты и манифесты RouterOS, BUILD-INFO.json (из чего собрано) и SHA256SUMS на все
# файлы, кроме самого себя. Переменные (их задаёт CI, локально можно не задавать):
#   IMAGE_DIGEST — дайджест опубликованного образа; GITHUB_SHA, GITHUB_REPOSITORY, GITHUB_RUN_ID.
set -euo pipefail
cd "$(dirname "$0")/.."
dir="${1:-dist}"
version="$(tr -d ' \n' < VERSION)"
shopt -s nullglob
tars=("$dir"/awg31-"$version"-*.tar)
[ "${#tars[@]}" -gt 0 ] || { echo "в $dir нет архивов awg31-$version-*.tar" >&2; exit 1; }
cp routeros/*.rsc routeros/app.yaml routeros/store.yaml "$dir"/

arg() { sed -n "s/^ARG $1=//p" Dockerfile | head -1; }
DIR="$dir" VERSION="$version" GO_IMAGE="$(arg GO_IMAGE)" BASE_IMAGE="$(arg ALPINE_IMAGE)" \
AWG_GO_REF="$(arg AWG_GO_REF)" AWG_GO_COMMIT="$(arg AWG_GO_COMMIT)" COMMIT="${GITHUB_SHA:-$(git rev-parse HEAD 2>/dev/null || true)}" \
python3 - <<'PY'
import datetime, hashlib, json, os
e = os.environ
d = e["DIR"]
skip = {"SHA256SUMS", "BUILD-INFO.json"}
files = []
for name in sorted(os.listdir(d)):
    path = os.path.join(d, name)
    if name in skip or not os.path.isfile(path):
        continue
    data = open(path, "rb").read()
    files.append({"name": name, "size": len(data), "sha256": hashlib.sha256(data).hexdigest()})
repo, run = e.get("GITHUB_REPOSITORY", ""), e.get("GITHUB_RUN_ID", "")
info = {
    "version": e["VERSION"],
    "commit": e["COMMIT"],
    "built_at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "build_run": f"https://github.com/{repo}/actions/runs/{run}" if repo and run else "",
    "image": {"name": f"ghcr.io/{repo or 'stepm65/awg31-docker'}:{e['VERSION']}", "digest": e.get("IMAGE_DIGEST", "")},
    "go_image": e["GO_IMAGE"],
    "base_image": e["BASE_IMAGE"],
    "amneziawg_go": {"ref": e["AWG_GO_REF"], "commit": e["AWG_GO_COMMIT"]},
    "files": files,
}
for key in ("commit", "go_image", "base_image"):
    if not info[key]:
        raise SystemExit(f"BUILD-INFO: пусто поле {key}")
if not info["amneziawg_go"]["commit"]:
    raise SystemExit("BUILD-INFO: в Dockerfile не найден AWG_GO_COMMIT")
with open(os.path.join(d, "BUILD-INFO.json"), "w", encoding="utf-8") as f:
    json.dump(info, f, ensure_ascii=False, indent=2)
    f.write("\n")
PY
(cd "$dir" && rm -f SHA256SUMS && find . -maxdepth 1 -type f ! -name SHA256SUMS -printf '%f\n' | LC_ALL=C sort | xargs -d '\n' sha256sum > SHA256SUMS && sha256sum --quiet -c SHA256SUMS)
cat "$dir/SHA256SUMS"
