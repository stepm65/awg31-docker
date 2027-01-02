# syntax=docker/dockerfile:1
#
# Образ awg31: amneziawg-go (userspace-реализация) + awg/awg-quick + управляющий демон awgd.
# Сборка: docker build -t awg31 .
# Версия берётся из файла VERSION; --build-arg VERSION=… её переопределяет (CI).
# Платформы: linux/amd64, linux/arm64, linux/arm/v7 (MikroTik arm64 и arm32, см. docs/MIKROTIK.md).

# Базовые образы закреплены по дайджесту: сборка не изменится, если образ под тем же тегом заменят.
# Обновлять их нужно самим, иначе исправления безопасности не попадут в образ: CI предупреждает, когда
# под тегом вышел новый, а govulncheck проверяет ту версию Go, что записана здесь.
# Обновить: поменять тег (у Go — полная версия, 1.27.5) и запустить scripts/pin-base-images.sh.
ARG GO_IMAGE=golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa
ARG ALPINE_IMAGE=alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e

# Версии upstream фиксируются и по тегу, и по коммиту: если тег в upstream
# переставят, сборка упадёт, а не соберёт другой код.
ARG AWG_GO_REF=v3.1.20261116
ARG AWG_GO_COMMIT=08fe3d33bbb116be09a6183d02609311b8b0c9e8
ARG AWG_TOOLS_REF=v3.1.20260812
ARG AWG_TOOLS_COMMIT=ee0f0a9aa34ff0a0da4b3433b9512781cfe02843

# ---------- amneziawg-go ----------
FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS build-awg-go
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG AWG_GO_REF
ARG AWG_GO_COMMIT
RUN apk add --no-cache git
WORKDIR /src
RUN git clone --depth=1 --branch "${AWG_GO_REF}" https://github.com/amnezia-vpn/amneziawg-go.git . \
 && test "$(git rev-parse HEAD)" = "${AWG_GO_COMMIT}"
RUN set -eux; \
    GOARM=""; \
    if [ "$TARGETARCH" = "arm" ]; then GOARM="${TARGETVARIANT#v}"; fi; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" GOARM="$GOARM" \
    go build -trimpath -ldflags="-s -w" -o /out/amneziawg-go .

# ---------- awgd (этот репозиторий) ----------
FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS build-awgd
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=
WORKDIR /src
COPY go.mod VERSION ./
COPY cmd ./cmd
COPY internal ./internal
COPY routeros ./routeros
COPY scripts/slim-static.sh /slim-static.sh
RUN sh /slim-static.sh internal/web/static routeros/router-setup.rsc
RUN set -eux; \
    GOARM=""; \
    if [ "$TARGETARCH" = "arm" ]; then GOARM="${TARGETVARIANT#v}"; fi; \
    V="${VERSION:-$(tr -d ' \n' < VERSION)}"; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" GOARM="$GOARM" \
    go build -trimpath -ldflags="-s -w -X awg31/internal/version.Version=${V}" -o /out/awgd ./cmd/awgd

# ---------- awg + awg-quick (C, собирается под целевую архитектуру) ----------
FROM ${ALPINE_IMAGE} AS build-tools
ARG AWG_TOOLS_REF
ARG AWG_TOOLS_COMMIT
RUN apk add --no-cache git make build-base linux-headers bash
WORKDIR /src
RUN git clone --depth=1 --branch "${AWG_TOOLS_REF}" https://github.com/amnezia-vpn/amneziawg-tools.git . \
 && test "$(git rev-parse HEAD)" = "${AWG_TOOLS_COMMIT}"
RUN make -C src && strip src/wg

# ---------- итоговый образ ----------
# --- файловая система образа ---
# Собирается через «apk add --root» в отдельном каталоге и ужимается
# scripts/slim-rootfs.sh, а итоговый образ — FROM scratch с одним этим слоем. Так в образ
# не попадают apk и OpenSSL (они нужны только менеджеру пакетов: awgd — Go со своим TLS),
# лишние модули iptables, nft-вариант iptables, модули bash, демон conntrackd и т. п.
# Причина — флеш-память роутеров: распакованный образ был ~38 МБ, архив 12 МБ.
#
# iptables-legacy: он работает и на ядрах без nf_tables (например, на RouterOS).
# conntrack-tools: мониторинг соединений, если ядро не отдаёт /proc/net/nf_conntrack.
# tini (под init.sh, см. там же): подбирает осиротевшие процессы (amneziawg-go уходит в фон и после
# выключения туннеля оставался зомби у awgd). Сигналы остановки ему передаёт init.sh.
# iproute2-minimal: только «ip», без tc/ss/bridge и без libelf/libzstd.
FROM ${ALPINE_IMAGE} AS rootfs
RUN apk add --no-cache binutils
# Дата сборки (передаёт CI). Без неё слой с пакетами мог бы неделями браться из кэша сборки, и исправления
# безопасности Alpine в образ не попали бы.
ARG PACKAGES_DATE=
RUN set -eux; \
    echo "packages as of ${PACKAGES_DATE:-now}"; \
    mkdir -p /rootfs/etc/apk; \
    cp -a /etc/apk/keys /etc/apk/repositories /rootfs/etc/apk/; \
    apk add --no-cache --root /rootfs --initdb \
        alpine-baselayout busybox busybox-binsh musl ca-certificates-bundle \
        bash iproute2-minimal iptables iptables-legacy openresolv conntrack-tools tini; \
    apk info --root /rootfs -v | sort | sed 's/^/package: /'
COPY --from=build-awg-go /out/amneziawg-go /rootfs/usr/bin/amneziawg-go
COPY --from=build-awgd /out/awgd /rootfs/usr/bin/awgd
COPY --from=build-tools /src/src/wg /rootfs/usr/bin/awg
COPY --from=build-tools /src/src/wg-quick/linux.bash /rootfs/usr/bin/awg-quick
COPY entrypoint.sh init.sh /rootfs/
RUN sed -i -e '1!{/^[[:space:]]*#/d;}' /rootfs/entrypoint.sh /rootfs/init.sh
COPY scripts/slim-rootfs.sh /slim-rootfs.sh
RUN set -eux; \
    chmod 0755 /rootfs/usr/bin/amneziawg-go /rootfs/usr/bin/awgd /rootfs/usr/bin/awg /rootfs/usr/bin/awg-quick /rootfs/entrypoint.sh /rootfs/init.sh; \
    mkdir -p /rootfs/data /rootfs/run/awg31; \
    chmod 700 /rootfs/data /rootfs/run/awg31; \
    sh /slim-rootfs.sh /rootfs; \
    chroot /rootfs /bin/sh -c 'ip -V && iptables -V && ip6tables -V && iptables-restore --version && test -x /usr/sbin/conntrack && bash --version | head -n 1 && awg --version && tini --version'

FROM scratch
# Метка версии заполняется только при --build-arg VERSION (так делает CI);
# версия самого приложения всегда берётся из файла VERSION.
ARG VERSION=
LABEL org.opencontainers.image.title="awg31" \
      org.opencontainers.image.description="AmneziaWG 3.1 в Docker с WebUI" \
      org.opencontainers.image.version="${VERSION}"
COPY --from=rootfs /rootfs/ /

ENV PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
    DATA_DIR=/data \
    RUN_DIR=/run/awg31 \
    UI_LISTEN=:8443 \
    UI_TLS=auto \
    AWG_AUTO_ROUTE=on \
    WG_QUICK_USERSPACE_IMPLEMENTATION=amneziawg-go

VOLUME ["/data"]
EXPOSE 8443/tcp

HEALTHCHECK --interval=60s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/usr/bin/awgd", "healthcheck"]

ENTRYPOINT ["/init.sh"]
