#!/bin/sh
# 下載 DevDomain 並安裝。在終端機執行其中一個：
#
#   curl -fsSL https://github.com/Mukula1221/DevDomain/releases/latest/download/install.sh | sh
#   curl -fsSL http://localhost:8900/connect.sh | sh      （已經在 container 裡跑的時候）
#
# 第二個會裝目前在跑的那一版，並沿用原本的設定。
# 要裝在別的資料夾，先設定 DEVDOMAIN_FOLDER。
set -eu

t() {
  case ${DEVDOMAIN_LANG:-${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}} in zh* | nan*) printf '%s\n' "$1" ;; *) printf '%s\n' "$2" ;; esac
}

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

hash_of() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1
}

# 寫成一個函式，下載到一半斷線時才不會只執行前半段
main() {
  version= # 由正在跑的 DevDomain 送出來時會填上
  base=${DEVDOMAIN_RELEASES:-https://github.com/Mukula1221/DevDomain/releases}
  folder=${DEVDOMAIN_FOLDER:-$HOME/.local/share/devdomain}

  command -v docker >/dev/null 2>&1 || command -v podman >/dev/null 2>&1 || die "$(t '找不到 Docker 或 Podman。先安裝其中一個，再執行一次。' "Can't find Docker or Podman. Install one of them, then run this again.")"

  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  if [ -z "$version" ]; then
    curl -fsSL "$base/latest/download/devdomain.json" -o "$work/devdomain.json"
    version=$(sed -n 's/^  "version": "\([0-9.]*\)",*$/\1/p' "$work/devdomain.json")
    [ -n "$version" ] || die "$(t '查不到最新的版本。' "Couldn't find the latest version.")"
  fi
  t "正在下載 DevDomain $version" "Downloading DevDomain $version"
  file=DevDomain-$version.tar.gz
  curl -fsSL "$base/download/v$version/$file" -o "$work/$file"
  curl -fsSL "$base/download/v$version/$file.sha256" -o "$work/sum"
  [ "$(hash_of "$work/$file")" = "$(cut -d' ' -f1 "$work/sum")" ] || die "$(t '下載的檔案跟檢查碼不一樣，沒有安裝。' "The downloaded file doesn't match its checksum, so nothing was installed.")"

  # host、.env 和 sites 裡自己的檔案不在發布的檔案裡，會照原樣留著
  t "安裝到 $folder" "Installing to $folder"
  mkdir -p "$folder"
  tar -xzf "$work/$file" -C "$folder" --strip-components=1
  "$folder/devdomain.sh" install
}

main
