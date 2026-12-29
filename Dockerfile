# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM docker.io/library/node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
# 不執行套件的安裝腳本。惡意套件大多靠這個攻擊，這裡用到的套件都不需要
RUN --mount=type=cache,target=/root/.npm npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
COPY lang/ ../lang/
RUN npm run build

FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
# 使用者電腦的系統和處理器，devdomain up 會帶進來。沒帶就不編 devdomain-host
ARG HOST_OS= HOST_ARCH=
WORKDIR /src
COPY go.mod ./
COPY cmd/ cmd/
COPY internal/ internal/
COPY lang/ lang/
COPY web/embed.go web/
COPY --from=web /src/web/dist/ web/dist/
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/devdomain ./cmd/devdomain
RUN --mount=type=cache,target=/root/.cache/go-build \
    mkdir -p /out/host && { [ -z "$HOST_OS" ] || CGO_ENABLED=0 GOOS=$HOST_OS GOARCH=$HOST_ARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/host/devdomain-host ./cmd/devdomain-host; }

FROM docker.io/library/caddy:2-alpine AS caddy
# 複製一次可以去掉檔案上的特殊權限。container 拿掉所有權限時，帶著特殊權限的執行檔會跑不起來。
RUN cp /usr/bin/caddy /caddy

FROM docker.io/library/alpine:3
RUN apk add --no-cache ca-certificates mailcap tzdata \
 && adduser -D -H -u 1000 devdomain \
 && install -d -o devdomain -g devdomain /data /run/devdomain /srv
COPY --from=caddy /caddy /opt/devdomain/caddy
COPY --from=build /out/devdomain /usr/local/bin/devdomain
COPY --from=build /out/host/ /opt/devdomain/host/
COPY pages/ /opt/devdomain/pages/
USER devdomain
VOLUME /data
EXPOSE 80 443 443/udp 8900
ENTRYPOINT ["devdomain"]
CMD ["serve"]
