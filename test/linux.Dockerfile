# 一台獨立的 Linux，裡面裝自己的 Docker。給 test/linux.mjs 用。
FROM docker.io/library/alpine:3
RUN apk add --no-cache bash ca-certificates curl docker docker-cli-buildx docker-cli-compose git iproute2 nodejs openssl tini
ENTRYPOINT ["tini", "--"]
CMD ["dockerd"]
