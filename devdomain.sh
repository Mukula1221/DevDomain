#!/bin/sh
# DevDomain 在 macOS 和 Linux 上的指令入口。
# install、uninstall、up、down、open、doctor、trust、untrust 在本機執行，server 和 run 交給本機的 devdomain-host，
# 其他指令交給 container 裡的 devdomain。
set -u

root=$(cd "$(dirname "$0")" && pwd)
name=${DEVDOMAIN_NAME:-devdomain} # 想在同一台電腦放兩套時，用環境變數換名稱，port 也要一起換
host_dir=$root/host
host_exe=$host_dir/devdomain-host
export DEVDOMAIN_HOST_DIR="$host_dir"
# 每一套用自己的名稱放憑證，才不會互相蓋掉
label=DevDomain
[ "$name" = devdomain ] || label="DevDomain $name"

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

find_engine() {
  first=
  for e in ${DEVDOMAIN_ENGINE:-} docker podman; do
    command -v "$e" >/dev/null 2>&1 || continue
    [ -n "$first" ] || first=$e
    if "$e" ps >/dev/null 2>&1; then
      echo "$e"
      return
    fi
  done
  [ -n "$first" ] || die '找不到 Docker 或 Podman。先安裝其中一個，再執行一次。'
  echo "$first"
}

engine_works() { "$engine" ps >/dev/null 2>&1; }

engine_fix() {
  if [ "$(uname)" = Darwin ] && [ "$engine" = podman ]; then
    echo 'Podman 還沒開。執行 podman machine start，好了再試一次。'
  elif [ "$(uname)" = Darwin ]; then
    echo 'Docker 還沒開。打開 Docker Desktop，等它準備好再試一次。'
  else
    # 沒有權限的時候，原因寫在它自己的訊息裡
    echo "$engine 沒有回應：$("$engine" ps 2>&1 | head -1)"
  fi
}

compose() {
  "$engine" compose --project-directory "$root" -f "$root/compose.yaml" "$@"
}

setting() {
  "$engine" exec "$name" printenv "$1" 2>/dev/null || echo "$2"
}

# 同一台電腦上，用別的名稱放的那幾套。用 compose 加的標籤找，image 重建過也認得出來
other_sets() {
  "$engine" ps -a --filter label=com.docker.compose.service=devdomain --format '{{.Names}}' 2>/dev/null | grep -vxF "$name"
}

host_platform() {
  case $(uname -s) in Darwin) DEVDOMAIN_HOST_OS=darwin ;; *) DEVDOMAIN_HOST_OS=linux ;; esac
  case $(uname -m) in arm64 | aarch64) DEVDOMAIN_HOST_ARCH=arm64 ;; *) DEVDOMAIN_HOST_ARCH=amd64 ;; esac
  export DEVDOMAIN_HOST_OS DEVDOMAIN_HOST_ARCH
}

# token 讓 container 裡的管理程式和 devdomain-host 認得彼此，只存在這台電腦。
host_token() {
  mkdir -p "$host_dir"
  if [ ! -s "$host_dir/token" ]; then
    (umask 077 && od -An -N24 -tx1 /dev/urandom | tr -d ' \n' >"$host_dir/token")
  fi
  cat "$host_dir/token"
}

hash_of() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi 2>/dev/null | cut -d' ' -f1
}

# devdomain-host 在這台電腦上跑，負責認出開發 server。執行檔放在 image 裡，跟 container 永遠是同一版。
start_host() {
  inside=/opt/devdomain/host/devdomain-host
  new=$("$engine" exec "$name" sha256sum $inside 2>/dev/null | cut -d' ' -f1)
  if [ -z "$new" ]; then
    echo '這個 image 沒有 devdomain-host，不會自動接上專案。執行 ./devdomain.sh up --build 重新建立。'
    return
  fi
  DEVDOMAIN_HOST_PORT=$(setting DEVDOMAIN_HOST_PORT 8901)
  DEVDOMAIN_HTTPS_PORT=$(setting DEVDOMAIN_HTTPS_PORT 443)
  export DEVDOMAIN_HOST_PORT DEVDOMAIN_HTTPS_PORT
  # Linux 上直接裝的 Docker，container 只連得到橋接網路的位址，連不到 127.0.0.1。
  if [ "$DEVDOMAIN_HOST_OS" = linux ] && [ "$engine" = docker ]; then
    bridge=$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}' 2>/dev/null)
    [ -z "$bridge" ] || export DEVDOMAIN_HOST_LISTEN="127.0.0.1,$bridge"
  fi
  if [ "$new" != "$(hash_of "$host_exe")" ]; then
    if [ -x "$host_exe" ]; then
      "$host_exe" stop
      rm -f "$host_exe" # devdomain run 還開著時不能直接覆蓋，刪掉再放新的就可以
    fi
    "$engine" cp "$name:$inside" "$host_exe" >/dev/null 2>&1 && chmod +x "$host_exe"
    if [ "$new" != "$(hash_of "$host_exe")" ]; then
      echo 'devdomain-host 複製不出來，不會自動接上專案。自己新增的網域不受影響。'
      return
    fi
  fi
  "$host_exe" start || echo 'devdomain-host 沒有開起來，原因在上面。自己新增的網域不受影響。'
}

up() {
  engine_works || die "$(engine_fix)"
  DEVDOMAIN_MODE=ui
  host_platform
  DEVDOMAIN_HOST_TOKEN=$(host_token)
  export DEVDOMAIN_HOST_TOKEN
  build=
  for option in "$@"; do
    case $option in
      --cmd) DEVDOMAIN_MODE=cmd ;;
      --ui) ;;
      --build) build=--build ;;
      *) die '用法：./devdomain.sh up [--cmd] [--build]' ;;
    esac
  done
  export DEVDOMAIN_MODE
  # shellcheck disable=SC2086
  compose up -d $build || die '沒有啟動成功，原因在上面。如果是 port 被佔用，可以換一個再試，例如：
  DEVDOMAIN_HTTPS_PORT=8443 ./devdomain.sh up'
  i=0
  while [ $i -lt 120 ]; do
    if status=$("$engine" exec "$name" devdomain status 2>/dev/null); then
      case $status in
        *沒有在執行*) ;;
        *)
          start_host
          if [ "$DEVDOMAIN_MODE" = ui ]; then
            printf '\n已經啟動。管理畫面：%s\n' "$(page_url)"
          else
            printf '\n已經啟動 cmd 版。用 ./devdomain.sh help 看可以用的指令。\n'
          fi
          return
          ;;
      esac
    fi
    i=$((i + 1))
    sleep 0.5
  done
  die "等了一分鐘還沒準備好。用 $engine logs $name 看原因。"
}

page_url() { echo "http://localhost:$(setting DEVDOMAIN_UI_PORT 8900)"; }

running() {
  case $("$engine" ps --filter "name=^$name\$" --format '{{.Status}}' 2>/dev/null) in Up*) return 0 ;; esac
  return 1
}

# 放在平常就會找的資料夾，任何地方都能用 devdomain 指令
command_file=$HOME/.local/bin/devdomain
add_command() {
  case ":$PATH:" in *":$HOME/.local/bin:"*) ;; *) return 0 ;; esac
  # 另外取名的那一套不放，才不會搶走原本的。別人放的同名檔案也不蓋掉
  [ "$name" = devdomain ] || return 0
  [ ! -e "$command_file" ] || grep -q '^# DevDomain$' "$command_file" || return 0
  printf '#!/bin/sh\n# DevDomain\nexec "%s/devdomain.sh" "$@"\n' "$root" >"$command_file" && chmod +x "$command_file" || return 0
  echo '任何資料夾都能用 devdomain 指令，例如 devdomain run npm run dev。'
}

install_all() {
  up
  echo
  (trust) || echo '沒有信任憑證也能用，只是打開網域會有警告。想再加一次的話，執行 ./devdomain.sh trust。' # 後面幾步照做
  add_command
  [ "$(setting DEVDOMAIN_MODE ui)" != ui ] || open_url "$(page_url)"
}

uninstall_all() {
  engine_works || die "$(engine_fix)"
  cat <<'TEXT'
會移除這些東西：
  - 網域的設定、變更紀錄和憑證
  - 自動接上的專案清單和 server log。專案本身不會動到
  - 這台電腦對憑證的信任、DevDomain 的 image

TEXT
  if [ "${1:-}" != --yes ]; then
    printf '確定要移除嗎？輸入 y 繼續：'
    read -r answer || answer=
    case $answer in y | Y | yes) ;; *) die '沒有移除。' ;; esac
  fi
  (untrust) || true # 沒有信任過也沒關係
  [ ! -x "$host_exe" ] || "$host_exe" stop
  compose down --volumes || die '沒有移除乾淨，原因在上面。處理好再執行一次。'
  if [ -z "$(other_sets)" ]; then # 每一套用同樣的 image，還有別套時不能刪
    "$engine" images --format '{{.Repository}}:{{.Tag}}' | grep -E '(^|/)devdomain:[0-9]' | while IFS= read -r image; do "$engine" rmi "$image" >/dev/null 2>&1; done
  fi
  if [ "$name" = devdomain ] && grep -qs '^# DevDomain$' "$command_file"; then rm -f "$command_file"; fi
  rm -rf "${root:?}/host"
  printf '\n已經移除。最後刪掉這個資料夾就好：%s\n' "$root"
  printf '接過 AI 工具的話，也到那個工具移除 devdomain。Claude Code 執行：claude mcp remove --scope user devdomain\n'
}

# 還沒啟動時，從環境變數和 .env 看會用哪個 port
planned() {
  value=$(printenv "$1") || value=
  if [ -z "$value" ] && [ -f "$root/.env" ]; then
    value=$(sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*//p" "$root/.env" | tail -1 | tr -d "\"'\r")
  fi
  echo "${value:-$2}"
}

port_owner() {
  if command -v lsof >/dev/null 2>&1; then
    lsof -nP -iTCP:"$1" -sTCP:LISTEN 2>/dev/null | awk 'NR == 2 {print $1}'
  elif command -v ss >/dev/null 2>&1; then
    ss -Hltnp "sport = :$1" 2>/dev/null | awk 'NR == 1 {if (match($0, /"[^"]+"/)) print substr($0, RSTART + 1, RLENGTH - 2); else print "別的程式"}'
  fi
}

good() { printf '  正常    %s\n' "$1"; }
bad() {
  wrong=1
  printf '  有問題  %s\n          %s\n' "$1" "$2"
}

# 一項一項檢查，有問題的說明怎麼修。DevDomain 起不來、打不開管理畫面時用
doctor() {
  wrong=0
  if ! engine_works; then
    bad "$engine 沒有回應" "$(engine_fix)"
    return 1
  fi
  good "$engine 開著"
  if ! running; then
    bad 'DevDomain 沒有在跑' '執行 ./devdomain.sh up。'
    for x in DEVDOMAIN_HTTP_PORT:80 DEVDOMAIN_HTTPS_PORT:443 DEVDOMAIN_UI_PORT:8900 DEVDOMAIN_HOST_PORT:8901; do
      port=$(planned "${x%:*}" "${x#*:}")
      owner=$(port_owner "$port")
      [ -z "$owner" ] || bad "$port 已經被 $owner 用掉" "關掉那個程式，或在 .env 把 ${x%:*} 換成別的，再執行 ./devdomain.sh up。"
    done
    return 1
  fi
  good 'DevDomain 在跑'
  case $("$engine" exec "$name" devdomain status 2>/dev/null) in
    *沒有在執行*) bad 'Caddy 沒有在執行' "執行 $engine logs $name 看原因。最近改過設定的話，執行 ./devdomain.sh history 找到上一筆，再用 ./devdomain.sh restore 還原。" ;;
    *) good 'Caddy 在執行' ;;
  esac
  if command -v curl >/dev/null 2>&1; then
    https=$(setting DEVDOMAIN_HTTPS_PORT 443)
    if curl -s -o /dev/null --resolve "devdomain.localhost:$https:127.0.0.1" "https://devdomain.localhost:$https/"; then good '這台電腦信任憑證'; else bad '這台電腦還不信任憑證' '執行 ./devdomain.sh trust。'; fi
  fi
  if [ ! -x "$host_exe" ]; then
    bad '不會自動接上專案' '執行 ./devdomain.sh up。'
  elif ! "$host_exe" server >/dev/null 2>&1; then
    bad '認不到這台電腦上的開發 server' "背景程式沒有在跑，執行 ./devdomain.sh up。原因可能在 $host_dir/devdomain-host.log。"
  elif [ "$(hash_of "$host_exe")" != "$("$engine" exec "$name" sha256sum /opt/devdomain/host/devdomain-host 2>/dev/null | cut -d' ' -f1)" ]; then
    bad '背景程式的版本不一樣' '執行 ./devdomain.sh up，會換成同一版。'
  else
    good '會自動接上專案'
  fi
  [ "$(setting DEVDOMAIN_MODE ui)" != ui ] || printf '\n管理畫面在 %s，「說明」頁有更多檢查。\n' "$(page_url)"
  [ "$wrong" = 0 ]
}

open_url() {
  if command -v open >/dev/null 2>&1; then
    open "$1"
  elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "$1"
  else
    echo "$1"
  fi
}

root_cert() {
  cert=$(mktemp) || exit 1
  trap 'rm -f "$cert"' EXIT
  "$engine" exec "$name" devdomain cert >"$cert" || die '拿不到根憑證。先執行 ./devdomain.sh up。'
}

as_root() {
  if [ "$(id -u)" = 0 ]; then "$@"; else sudo "$@"; fi
}

# Chrome 和 Firefox 在 Linux 上用自己的憑證清單，不看系統的。
nss_databases() {
  for dir in "$HOME/.pki/nssdb" "$HOME/snap/chromium/current/.pki/nssdb" "$HOME"/.mozilla/firefox/*/ "$HOME"/snap/firefox/common/.mozilla/firefox/*/; do
    [ -f "${dir%/}/cert9.db" ] && printf '%s\n' "${dir%/}"
  done
}

trust() {
  root_cert
  if [ "$(uname)" = Darwin ]; then
    echo 'macOS 會要你輸入登入密碼。'
    security add-trusted-cert -r trustRoot -k "$HOME/Library/Keychains/login.keychain-db" "$cert" || die '沒有加進去。'
  else
    if command -v update-ca-certificates >/dev/null 2>&1; then
      as_root install -D -m 644 "$cert" "/usr/local/share/ca-certificates/$name-root.crt" && as_root update-ca-certificates || die '沒有加進系統的清單。'
    elif command -v update-ca-trust >/dev/null 2>&1; then
      as_root install -D -m 644 "$cert" "/etc/pki/ca-trust/source/anchors/$name-root.crt" && as_root update-ca-trust || die '沒有加進系統的清單。'
    else
      echo '認不出這個 Linux 的憑證清單，請自己把根憑證加進去。'
    fi
    if command -v certutil >/dev/null 2>&1; then
      nss_databases | while IFS= read -r db; do
        certutil -d "sql:$db" -D -n "$label" >/dev/null 2>&1
        certutil -d "sql:$db" -A -t 'C,,' -n "$label" -i "$cert" && echo "已加進瀏覽器的清單：$db"
      done
    else
      echo 'Chrome 和 Firefox 要另外處理：先安裝 certutil（Ubuntu 的套件叫 libnss3-tools），再執行一次。'
    fi
  fi
  echo '完成。打開網域如果還有警告，把瀏覽器全部關掉再打開。'
}

untrust() {
  if [ "$(uname)" = Darwin ]; then
    keychain=$HOME/Library/Keychains/login.keychain-db
    all=$(security find-certificate -a -Z -c 'DevDomain Local CA' "$keychain" | awk '/^SHA-1/ {print $3}')
    # 每一套的憑證名稱都一樣。還有別套時只刪自己的，不然別套的網域會跳警告
    if [ -n "$(other_sets)" ]; then
      own=$("$engine" exec "$name" devdomain cert 2>/dev/null | openssl x509 -noout -fingerprint -sha1 2>/dev/null | sed 's/.*=//; s/://g')
      [ -n "$own" ] || die '這台電腦還有別套 DevDomain，又拿不到這一套的憑證，分不出是哪一張，所以先留著。移除最後一套時會一起清掉。'
      all=$(printf '%s\n' "$all" | grep -ixF "$own")
    fi
    found=
    for sha in $all; do
      security delete-certificate -Z "$sha" "$keychain" && found=1
    done
    [ -n "$found" ] || die '這台電腦沒有信任 DevDomain 的憑證。'
  else
    if [ -f "/usr/local/share/ca-certificates/$name-root.crt" ]; then
      as_root rm -f "/usr/local/share/ca-certificates/$name-root.crt" && as_root update-ca-certificates --fresh
    fi
    if [ -f "/etc/pki/ca-trust/source/anchors/$name-root.crt" ]; then
      as_root rm -f "/etc/pki/ca-trust/source/anchors/$name-root.crt" && as_root update-ca-trust
    fi
    if command -v certutil >/dev/null 2>&1; then
      nss_databases | while IFS= read -r db; do certutil -d "sql:$db" -D -n "$label" >/dev/null 2>&1; done
    fi
  fi
  echo '已移除。'
}

host_help() {
  cat <<'HELP'

在本機執行的指令：
  install               啟動，並信任憑證
  uninstall             全部移除，會先問一次
  doctor                檢查哪裡有問題，說明怎麼修
  up [--cmd] [--build]  啟動。加 --cmd 是 cmd 版，加 --build 重新建立 image
  down                  停止並移除 container，也停掉 devdomain-host。設定和憑證會留著
  open                  用瀏覽器打開管理畫面
  trust                 讓這台電腦信任 DevDomain 的憑證
  untrust               移除上面加的信任
HELP
}

in_container() {
  tty=
  [ -t 0 ] && [ -t 1 ] && tty=-t
  # shellcheck disable=SC2086
  "$engine" exec -i $tty "$name" devdomain "$@"
  code=$?
  if [ $code = 125 ] || [ $code = 126 ]; then echo 'DevDomain 沒有在執行。先執行 ./devdomain.sh up。' >&2; fi
  return $code
}

engine=$(find_engine) || exit 1
command=${1:-help}
case $command in
  up)
    shift
    up "$@"
    ;;
  down)
    [ ! -x "$host_exe" ] || "$host_exe" stop
    compose down
    ;;
  open) open_url "$(page_url)" ;;
  install) install_all ;;
  uninstall)
    shift
    uninstall_all "$@"
    ;;
  doctor) doctor ;;
  trust) trust ;;
  server | run)
    [ -x "$host_exe" ] || die '還沒有 devdomain-host。先執行 ./devdomain.sh up。'
    exec "$host_exe" "$@" # 換成 devdomain-host，停止通知才送得到
    ;;
  untrust) untrust ;;
  export)
    if [ $# = 2 ]; then
      "$engine" exec "$name" devdomain export >"$2" && echo "已匯出到 $2"
    else
      in_container "$@"
    fi
    ;;
  import)
    option=
    if [ $# = 3 ] && [ "$2" = --add ]; then
      option=--add
      shift
    fi
    if [ $# = 2 ] && [ "$2" != --add ]; then # 檔案在這台電腦上，內容要送進 container
      [ -f "$2" ] || die "找不到 $2"
      # shellcheck disable=SC2086
      "$engine" exec -i "$name" devdomain import $option <"$2"
    else
      in_container "$@"
    fi
    ;;
  help | -h | --help)
    in_container help
    [ ! -x "$host_exe" ] || { echo && "$host_exe" help; }
    host_help
    ;;
  *) in_container "$@" ;;
esac
