# 一台獨立的 Linux，裡面裝自己的 Docker。給 test/linux.mjs 用。
# 用 Ubuntu 是因為 GitHub 和很多人的電腦都是。Alpine 的 sh 行為不一樣，有些問題測不出來。
FROM docker.io/library/ubuntu:latest
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl docker-buildx docker-compose-v2 docker.io git iproute2 iptables nodejs openssl procps tini && rm -rf /var/lib/apt/lists/*
ENTRYPOINT ["tini", "--"]
CMD ["dockerd"]
