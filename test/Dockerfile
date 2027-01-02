# 跑單元測試用的環境：Go、真的 Caddy，還有找檔案要用的 git。
FROM docker.io/library/golang:1.27-alpine
RUN apk add --no-cache git
COPY --from=docker.io/library/caddy:2-alpine /usr/bin/caddy /usr/local/bin/caddy
# 有 git 之後，go 會想把版本寫進執行檔。掛進來的資料夾擁有者不一樣，git 不肯讀，就會編譯失敗
ENV GOFLAGS=-buildvcs=false
WORKDIR /src/backend
