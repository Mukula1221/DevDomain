# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM docker.io/library/node:24-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
# 不執行套件的安裝腳本。惡意套件大多靠這個攻擊，這裡用到的套件都不需要
RUN --mount=type=cache,target=/root/.npm npm ci --ignore-scripts --no-audit --no-fund
COPY frontend/ ./
COPY backend/lang/languages.json ../backend/lang/
RUN npm run build

FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27-alpine AS build
RUN apk add --no-cache libcap-setcap
ARG TARGETOS TARGETARCH
ARG VERSION=dev
# 使用者電腦的系統和處理器，devdomain up 會帶進來，只編那一種比較快。放到網路上的 image 給每一種電腦用，HOST_OS 是 all。
# 沒帶就不編 devdomain-host
ARG HOST_OS= HOST_ARCH=
WORKDIR /src
COPY backend/go.mod ./
COPY backend/cmd/ cmd/
COPY backend/internal/ internal/
COPY backend/lang/ lang/
COPY --from=web /src/frontend/dist/ internal/webui/dist/
# 帶著可以開 80 和 443 的權限，原因寫在 internal/lowport
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/devdomain ./cmd/devdomain \
 && setcap cap_net_bind_service=p /out/devdomain
# 壓縮過，六種電腦的加起來才 20 MB。hash 是解壓縮之後的，腳本用來比對電腦上那一份是不是同一版
RUN --mount=type=cache,target=/root/.cache/go-build \
    mkdir -p /out/host \
 && case "$HOST_OS" in \
      '') list= ;; \
      all) list='windows-amd64 windows-arm64 darwin-amd64 darwin-arm64 linux-amd64 linux-arm64' ;; \
      *) list="$HOST_OS-$HOST_ARCH" ;; \
    esac \
 && for one in $list; do \
      CGO_ENABLED=0 GOOS=${one%-*} GOARCH=${one#*-} \
      go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/host/$one ./cmd/devdomain-host || exit 1; \
      sha256sum /out/host/$one | cut -d' ' -f1 >/out/host/$one.sha256; \
      gzip -9 /out/host/$one; \
    done

FROM docker.io/library/caddy:2-alpine AS caddy
# 複製一次可以去掉檔案上的特殊權限。container 拿掉所有權限時，帶著特殊權限的執行檔會跑不起來。
RUN cp /usr/bin/caddy /caddy

FROM docker.io/library/alpine:3
ARG VERSION=dev
LABEL org.opencontainers.image.title="DevDomain" \
      org.opencontainers.image.description="Open your local dev servers at https://name.localhost" \
      org.opencontainers.image.source="https://github.com/Mukula1221/DevDomain" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="$VERSION" \
      devdomain.enable="false"
RUN apk add --no-cache ca-certificates mailcap tzdata \
 && adduser -D -H -u 1000 devdomain \
 && install -d -o devdomain -g devdomain /data /run/devdomain /srv
COPY --from=caddy /caddy /opt/devdomain/caddy
COPY --from=build /out/devdomain /usr/local/bin/devdomain
COPY --from=build /out/host/ /opt/devdomain/host/
COPY backend/pages/ /opt/devdomain/pages/
COPY scripts/install.ps1 scripts/install.sh /opt/devdomain/install/
USER devdomain
VOLUME /data
EXPOSE 80 443 443/udp 8900
ENTRYPOINT ["devdomain"]
CMD ["serve"]
