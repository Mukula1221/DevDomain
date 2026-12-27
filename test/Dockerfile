# 跑單元測試用的環境：Go 加上真的 Caddy。
FROM docker.io/library/golang:1.27-alpine
COPY --from=docker.io/library/caddy:2-alpine /usr/bin/caddy /usr/local/bin/caddy
WORKDIR /src
