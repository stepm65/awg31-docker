#!/usr/bin/env bash
# Сборка образов awg31 в .tar для офлайн-импорта на MikroTik (/container/add file=...).
#   usage: scripts/build-routeros.sh [платформы]
#   по умолчанию: linux/arm64 linux/arm/v7 (+ linux/amd64 для CHR, если указать)
# Результат: dist/awg31-<версия>-<платформа>.tar и SHA256SUMS на них (файлы релиза целиком: release-assets.sh).
# Нужен Docker с buildx и эмуляцией QEMU (docker run --privileged --rm tonistiigi/binfmt --install all).
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="$(tr -d ' \n' < VERSION)"
PLATFORMS=("${@:-linux/arm64 linux/arm/v7}")
read -r -a PLATFORMS <<< "${PLATFORMS[*]}"
mkdir -p dist
for p in "${PLATFORMS[@]}"; do
    case "$p" in
        linux/arm64|linux/arm/v7|linux/amd64|linux/arm/v5) ;;
        *) echo "платформа $p не поддерживается (arm64, arm/v7, amd64, arm/v5)" >&2; exit 1 ;;
    esac
    out="dist/awg31-${VERSION}-${p//\//-}.tar"
    echo ">> $p -> $out"
    # уровень сжатия 9: тот же gzip, но архив меньше на 20-30 КБ
    # type=docker даёт архив в формате «docker save»: его понимает /container/add file=
    file=Dockerfile; [ "$p" = linux/arm/v5 ] && file=Dockerfile.armv5
    docker buildx build --platform "$p" -f "$file" --build-arg VERSION="$VERSION" --build-arg PACKAGES_DATE="$(date -u +%F)" \
        -t "awg31:${VERSION}" --output "type=docker,dest=${out},compression=gzip,compression-level=9,force-compression=true" .
    # плотнее, чем умеет buildx: примерно на 6 % меньше при том же содержимом
    if command -v libdeflate-gzip >/dev/null; then python3 scripts/repack-tar.py "$out"; else echo "нет libdeflate-gzip (пакет libdeflate-tools): архив останется больше" >&2; fi
done
(cd dist && sha256sum awg31-"${VERSION}"-*.tar > SHA256SUMS && cat SHA256SUMS)
