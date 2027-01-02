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

# 中文以外都說英文。第一個是中文，第二個是英文
t() {
  case $language in zh* | nan*) printf '%s\n' "$1" ;; *) printf '%s\n' "$2" ;; esac
}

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
  [ -n "$first" ] || die "$(t '找不到 Docker 或 Podman。請安裝其中一個，再重新執行。' "Can't find Docker or Podman. Install one of them, then run this again.")"
  echo "$first"
}

engine_works() { "$engine" ps >/dev/null 2>&1; }

engine_fix() {
  if [ "$(uname)" = Darwin ] && [ "$engine" = podman ]; then
    t 'Podman 尚未啟動。請執行 podman machine start，啟動後再試一次。' "Podman isn't running. Run podman machine start, then try again."
  elif [ "$(uname)" = Darwin ]; then
    t 'Docker 尚未啟動。請開啟 Docker Desktop，就緒後再試一次。' "Docker isn't running. Open Docker Desktop, wait until it's ready, then try again."
  else
    # 沒有權限的時候，原因寫在它自己的訊息裡
    t "$engine 沒有回應：$("$engine" ps 2>&1 | head -1)" "$engine isn't responding: $("$engine" ps 2>&1 | head -1)"
  fi
}

# 先換到這個資料夾，才會讀這裡的 .env。podman-compose 不認得 --project-directory
compose() {
  (cd "$root" && "$engine" compose -f "$root/compose.yaml" "$@")
}

# compose.yaml 寫的版本。想從別的地方下載 image 時，用環境變數或 .env 的 DEVDOMAIN_IMAGE 換
image_name() {
  echo "$(planned DEVDOMAIN_IMAGE ghcr.io/mukula1221/devdomain):$(sed -n 's/^  *VERSION: //p' "$root/compose.yaml")"
}

# 有現成的就下載，不用在這台電腦建立。下載不到時，compose 會自己建立
ready_image() {
  image=$(image_name)
  "$engine" image inspect "$image" >/dev/null 2>&1 && return
  t "正在下載 $image" "Downloading $image"
  "$engine" pull "$image" || t '無法下載 image，改為在這台電腦建立，需要數分鐘。' "Couldn't download it, so it will be built on this computer. This takes a few minutes."
}

# 原本用 docker run 直接開的，換成 compose 管理的，才接得上這台電腦。設定和憑證都留著
adopt_plain() {
  from=$("$engine" ps -a --filter "name=^$name\$" --format '{{.Image}}' 2>/dev/null)
  [ -n "$from" ] || return 0
  # 不能看 com.docker.compose.project。用 compose 建的 image 也帶著，docker run 開的會跟著有
  [ -z "$("$engine" ps -a --filter "name=^$name\$" --filter label=com.docker.compose.container-number --format '{{.Names}}' 2>/dev/null)" ] || return 0
  printf '%s' "$from" | grep -qE '(^|/)devdomain([:@]|$)' || die "$(t "已有其他 container 使用 $name 這個名稱，請先重新命名或移除。" "Another container is already named $name. Rename or remove it first.")"
  t '正在移轉以 docker run 啟動的 DevDomain，設定和憑證會保留。' 'Taking over the DevDomain you started with docker run. Your settings and certificate are kept.'
  for key in DEVDOMAIN_HTTP_PORT DEVDOMAIN_HTTPS_PORT DEVDOMAIN_UI_PORT DEVDOMAIN_HOST_PORT; do
    value=$("$engine" inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$name" | sed -n "s/^$key=//p")
    if [ -n "$value" ] && [ -z "$(planned $key '')" ]; then
      printf '%s=%s\n' "$key" "$value" >>"$root/.env" # 下次啟動也要用同樣的 port
    fi
  done
  volume=$("$engine" inspect -f '{{range .Mounts}}{{.Destination}}|{{.Name}}{{println}}{{end}}' "$name" | sed -n 's/^\/data|//p')
  "$engine" stop "$name" >/dev/null 2>&1
  if [ -n "$volume" ] && [ "$volume" != "${name}_data" ]; then
    if ! "$engine" run --rm --user 0 --entrypoint cp -v "$volume:/from" -v "${name}_data:/to" "$(image_name)" -a /from/. /to/; then
      "$engine" start "$name" >/dev/null 2>&1
      die "$(t '無法移轉原本的設定，未做任何變更。原因請見上方訊息。' "Couldn't move your settings, so nothing was changed. The reason is shown above.")"
    fi
  fi
  "$engine" rm "$name" >/dev/null 2>&1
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

# 變更紀錄和 log 的時間要跟這台電腦一樣
time_zone() {
  zone=$(readlink /etc/localtime)
  case $zone in *zoneinfo/*) echo "${zone#*zoneinfo/}" ;; *) cat /etc/timezone 2>/dev/null || echo UTC ;; esac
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

# image 裡給這台電腦用的 devdomain-host。跟 container 永遠是同一版
host_inside() {
  host_platform
  echo "/opt/devdomain/host/$DEVDOMAIN_HOST_OS-$DEVDOMAIN_HOST_ARCH"
}

inside_hash() { "$engine" exec "$name" cat "$(host_inside).sha256" 2>/dev/null; }

# devdomain-host 在這台電腦上跑，負責認出開發 server，也負責更新 DevDomain。
start_host() {
  new=$(inside_hash)
  if [ -z "$new" ]; then
    t '這個 image 沒有 devdomain-host，無法自動偵測專案。請執行 ./devdomain.sh up --build 重新建立。' "This image has no devdomain-host, so projects won't be detected automatically. Run ./devdomain.sh up --build to rebuild it."
    return
  fi
  DEVDOMAIN_HOST_PORT=$(setting DEVDOMAIN_HOST_PORT 8901)
  DEVDOMAIN_HTTPS_PORT=$(setting DEVDOMAIN_HTTPS_PORT 443)
  DEVDOMAIN_UI_PORT=
  [ "$(setting DEVDOMAIN_MODE ui)" != ui ] || DEVDOMAIN_UI_PORT=$(setting DEVDOMAIN_UI_PORT 8900) # cmd 版沒有管理畫面
  DEVDOMAIN_ENGINE=$engine
  DEVDOMAIN_NAME=$name
  DEVDOMAIN_PROXY=$(planned DEVDOMAIN_PROXY '')
  DEVDOMAIN_RELEASES=$(planned DEVDOMAIN_RELEASES '')
  DEVDOMAIN_IMAGE=$(planned DEVDOMAIN_IMAGE '')
  export DEVDOMAIN_HOST_PORT DEVDOMAIN_HTTPS_PORT DEVDOMAIN_UI_PORT DEVDOMAIN_ENGINE DEVDOMAIN_NAME DEVDOMAIN_PROXY DEVDOMAIN_RELEASES DEVDOMAIN_IMAGE
  # 直接裝在 Linux 上時，container 連不到這台電腦的 127.0.0.1，要多開一個它連得到的位址
  if [ "$DEVDOMAIN_HOST_OS" = linux ]; then
    back=$("$engine" exec "$name" sed -n 's/[[:space:]].*host\.docker\.internal.*//p' /etc/hosts 2>/dev/null | head -1)
    # 一般使用者執行的 podman，只連得到對外的位址。self 是開在那裡，但是只接受自己連進來的
    [ "$("$engine" info -f '{{.Host.Security.Rootless}}' 2>/dev/null)" != true ] || back=self
    [ -z "$back" ] || export DEVDOMAIN_HOST_LISTEN="127.0.0.1,$back"
  fi
  if [ "$new" != "$(hash_of "$host_exe")" ]; then
    if [ -x "$host_exe" ]; then
      "$host_exe" stop
      rm -f "$host_exe" # devdomain run 還開著時不能直接覆蓋，刪掉再放新的就可以
    fi
    # podman 的服務從 container 複製過檔案之後，就讀不到任何 container 的 log。先讀過一次就不會（podman#29822）
    "$engine" logs --tail 1 "$name" >/dev/null 2>&1
    "$engine" cp "$name:$(host_inside).gz" "$host_exe.gz" >/dev/null 2>&1 && gunzip -f "$host_exe.gz" && chmod +x "$host_exe"
    if [ "$new" != "$(hash_of "$host_exe")" ]; then
      t '無法複製 devdomain-host，因此無法自動偵測專案。手動新增的網域不受影響。' "Couldn't copy devdomain-host, so projects won't be detected automatically. Domains you added yourself aren't affected."
      return
    fi
  fi
  DEVDOMAIN_LANG="$system" "$host_exe" start || t 'devdomain-host 啟動失敗，原因請見上方訊息。手動新增的網域不受影響。' "devdomain-host didn't start. The reason is shown above. Domains you added yourself aren't affected."
}

up() {
  engine_works || die "$(engine_fix)"
  DEVDOMAIN_MODE=ui
  DEVDOMAIN_LANG=$system # 使用者選的不用給。換了的話，container 會重新建立，網域會斷一下
  host_platform
  DEVDOMAIN_HOST_TOKEN=$(host_token)
  export DEVDOMAIN_HOST_TOKEN
  build=
  for option in "$@"; do
    case $option in
      --cmd) DEVDOMAIN_MODE=cmd ;;
      --ui) ;;
      --build) build=--build ;;
      *) die "$(t '用法：./devdomain.sh up [--cmd] [--build]' 'Usage: ./devdomain.sh up [--cmd] [--build]')" ;;
    esac
  done
  export DEVDOMAIN_MODE
  [ -n "$build" ] || ready_image
  adopt_plain
  # shellcheck disable=SC2086
  (export TZ && TZ=$(planned TZ "$(time_zone)") && compose up -d $build) || die "$(t '啟動失敗，原因請見上方訊息。如果 port 已被佔用，可改用其他 port，例如：' "It didn't start. The reason is shown above. If a port is in use, you can try another one, for example:")
  DEVDOMAIN_HTTPS_PORT=8443 ./devdomain.sh up"
  DEVDOMAIN_LANG=$language
  before=$(restarts)
  i=0
  while [ $i -lt 120 ]; do
    if caddy_runs; then
      start_host
      echo
      if [ "$DEVDOMAIN_MODE" = ui ]; then
        t "已啟動。管理畫面：$(page_url)" "DevDomain is running. Open $(page_url)"
      else
        t '已啟動 cmd 版。執行 ./devdomain.sh help 檢視可用的指令。' 'The command-line version is running. Run ./devdomain.sh help to see the commands.'
      fi
      return
    fi
    # 一開就停掉的，等再久也不會好。早一點說，自己更新時才能早一點換回舊版
    if [ "$(restarts)" -ge $((before + 3)) ]; then
      "$engine" logs --tail 10 "$name"
      die "$(t 'container 啟動後隨即停止，原因請見上方訊息。' 'The container stops right after it starts. The reason is shown above.')"
    fi
    i=$((i + 1))
    sleep 0.5
  done
  die "$(t "等待一分鐘後仍未就緒。請執行 $engine logs $name 檢視原因。" "It still isn't ready after a minute. Run $engine logs $name to see why.")"
}

# 看結束代碼就知道 Caddy 開了沒，不比對文字
caddy_runs() { "$engine" exec "$name" devdomain status --quiet >/dev/null 2>&1; }

restarts() { "$engine" inspect -f '{{.RestartCount}}' "$name" 2>/dev/null || echo 0; }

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
  t '可在任何資料夾使用 devdomain 指令，例如 devdomain run npm run dev。' 'You can use the devdomain command in any folder, such as devdomain run npm run dev.'
}

install_all() {
  up
  echo
  (trust) || t '未信任憑證時仍可使用，但開啟網域會顯示警告。如需重試，請執行 ./devdomain.sh trust。' 'You can use DevDomain without trusting the certificate, but domains will show a warning. To try again, run ./devdomain.sh trust.' # 後面幾步照做
  add_command
  [ "$(setting DEVDOMAIN_MODE ui)" != ui ] || open_url "$(page_url)"
}

uninstall_all() {
  engine_works || die "$(engine_fix)"
  t '將移除以下項目：
  - 網域的設定、變更紀錄和憑證
  - 自動偵測的專案清單和伺服器 log。專案檔案不受影響
  - 這台電腦對憑證的信任、DevDomain 的 image
' "This removes:
  - Domain settings, change history and certificates
  - The list of projects and their server logs. Your projects are not touched
  - This computer's trust in the certificate, and the DevDomain image
"
  if [ "${1:-}" != --yes ]; then
    printf '%s ' "$(t '確定要移除嗎？輸入 y 繼續：' 'Remove DevDomain? Type y to continue:')"
    read -r answer || answer=
    case $answer in y | Y | yes) ;; *) die "$(t '已取消移除。' 'Nothing was removed.')" ;; esac
  fi
  (untrust) || true # 沒有信任過也沒關係
  [ ! -x "$host_exe" ] || "$host_exe" stop
  compose down --volumes || die "$(t '部分項目無法移除，原因請見上方訊息。排除後請重新執行。' "Couldn't remove everything. The reason is shown above. Fix it, then run this again.")"
  if [ -z "$(other_sets)" ]; then # 每一套用同樣的 image，還有別套時不能刪
    "$engine" images --format '{{.Repository}}:{{.Tag}}' | grep -E '(^|/)devdomain:[0-9]' | while IFS= read -r image; do "$engine" rmi "$image" >/dev/null 2>&1; done
  fi
  if [ "$name" = devdomain ] && grep -qs '^# DevDomain$' "$command_file"; then rm -f "$command_file"; fi
  rm -rf "${root:?}/host"
  echo
  t "已移除。最後請刪除這個資料夾：$root" "DevDomain was removed. You can now delete this folder: $root"
  t '如果曾連接 AI 工具，請一併在該工具移除 devdomain。Claude Code 請執行：claude mcp remove --scope user devdomain' 'If you connected an AI tool, remove devdomain there too. For Claude Code, run: claude mcp remove --scope user devdomain'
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
    ss -Hltnp "sport = :$1" 2>/dev/null | awk -v other="$(t '其他程式' 'another program')" 'NR == 1 {if (match($0, /"[^"]+"/)) print substr($0, RSTART + 1, RLENGTH - 2); else print other}'
  fi
}

good() { printf '  %s  %s\n' "$(t '正常  ' 'OK     ')" "$1"; }
bad() {
  wrong=1
  printf '  %s  %s\n           %s\n' "$(t '有問題' 'Problem')" "$1" "$2"
}

# 一項一項檢查，有問題的說明怎麼修。DevDomain 起不來、打不開管理畫面時用
doctor() {
  wrong=0
  if ! engine_works; then
    bad "$(t "$engine 沒有回應" "$engine isn't responding")" "$(engine_fix)"
    return 1
  fi
  good "$(t "$engine 執行中" "$engine is running")"
  if ! running; then
    bad "$(t 'DevDomain 未執行' "DevDomain isn't running")" "$(t '請執行 ./devdomain.sh up。' 'Run ./devdomain.sh up.')"
    for x in DEVDOMAIN_HTTP_PORT:80 DEVDOMAIN_HTTPS_PORT:443 DEVDOMAIN_UI_PORT:8900 DEVDOMAIN_HOST_PORT:8901; do
      port=$(planned "${x%:*}" "${x#*:}")
      owner=$(port_owner "$port")
      [ -z "$owner" ] || bad "$(t "$port 已被 $owner 佔用" "Port $port is already used by $owner")" "$(t "請關閉佔用的程式，或在 .env 將 ${x%:*} 改為其他 port，再執行 ./devdomain.sh up。" "Close that program, or set ${x%:*} in .env to another port, then run ./devdomain.sh up.")"
    done
    return 1
  fi
  good "$(t 'DevDomain 執行中' 'DevDomain is running')"
  if caddy_runs; then
    good "$(t 'Caddy 執行中' 'Caddy is running')"
  else
    bad "$(t 'Caddy 未執行' "Caddy isn't running")" "$(t "執行 $engine logs $name 檢視原因。如果最近修改過設定，請執行 ./devdomain.sh history 找到上一筆，再使用 ./devdomain.sh restore 還原。" "Run $engine logs $name to see why. If you changed settings recently, find the previous entry with ./devdomain.sh history and go back to it with ./devdomain.sh restore.")"
  fi
  if command -v curl >/dev/null 2>&1; then
    https=$(setting DEVDOMAIN_HTTPS_PORT 443)
    if curl -s -o /dev/null --resolve "devdomain.localhost:$https:127.0.0.1" "https://devdomain.localhost:$https/"; then good "$(t '這台電腦已信任憑證' 'This computer trusts the certificate')"; else bad "$(t '這台電腦尚未信任憑證' "This computer doesn't trust the certificate yet")" "$(t '請執行 ./devdomain.sh trust。' 'Run ./devdomain.sh trust.')"; fi
    if curl_exe=$(windows curl.exe); then # 自己簽的憑證查不到有沒有被撤銷
      if "$curl_exe" -s -o NUL --ssl-no-revoke --resolve "devdomain.localhost:$https:127.0.0.1" "https://devdomain.localhost:$https/"; then good "$(t 'Windows 已信任憑證' 'Windows trusts the certificate')"; else bad "$(t 'Windows 尚未信任憑證，或連不到這個 WSL' "Windows doesn't trust the certificate yet, or can't reach this WSL")" "$(t '請執行 ./devdomain.sh trust。' 'Run ./devdomain.sh trust.')"; fi
    fi
  fi
  if [ ! -x "$host_exe" ]; then
    bad "$(t '無法自動偵測專案' "Projects won't be detected automatically")" "$(t '請執行 ./devdomain.sh up。' 'Run ./devdomain.sh up.')"
  elif ! "$host_exe" server >/dev/null 2>&1; then
    bad "$(t '無法偵測這台電腦上的伺服器' "Can't see the servers on this computer")" "$(t "背景程式未執行，請執行 ./devdomain.sh up。原因可能記錄在 $host_dir/devdomain-host.log。" "The background program isn't running. Run ./devdomain.sh up. The reason may be in $host_dir/devdomain-host.log.")"
  elif [ "$(hash_of "$host_exe")" != "$(inside_hash)" ]; then
    bad "$(t '背景程式的版本不符' 'The background program is a different version')" "$(t '請執行 ./devdomain.sh up 更新到相同版本。' 'Run ./devdomain.sh up to switch it to the same version.')"
  else
    good "$(t '自動偵測專案正常' 'Projects are detected automatically')"
  fi
  [ "$(setting DEVDOMAIN_MODE ui)" != ui ] || t "
管理畫面在 $(page_url)，「說明」頁提供更多檢查。" "
DevDomain is at $(page_url). The Help page has more checks."
  [ "$wrong" = 0 ]
}

# 在 WSL 裡，瀏覽器在 Windows 上。印出某個 Windows 程式的位置，不是 WSL 或找不到時什麼都不印
windows() {
  [ -n "${WSL_DISTRO_NAME:-}" ] || return 1
  command -v "$1" 2>/dev/null && return
  for dir in /mnt/c/Windows/System32 /mnt/c/Windows; do # 使用者可能設定了不要帶 Windows 的 PATH
    [ -x "$dir/$1" ] && echo "$dir/$1" && return
  done
  return 1
}

open_url() {
  if explorer=$(windows explorer.exe); then
    "$explorer" "$1" || true # 打開了也會回傳 1
  elif command -v open >/dev/null 2>&1; then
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
  "$engine" exec "$name" devdomain cert >"$cert" || die "$(t '無法取得根憑證。請先執行 ./devdomain.sh up。' "Couldn't get the root certificate. Run ./devdomain.sh up first.")"
}

# 每一種 Linux 放憑證的資料夾和更新的指令不一樣。印出要放在哪裡、要執行什麼
system_store() {
  while read -r dir update; do
    [ -d "$dir" ] && command -v "$update" >/dev/null 2>&1 && echo "$dir/$name-root.crt $update" && return
  done <<'X'
/etc/pki/ca-trust/source/anchors update-ca-trust
/etc/ca-certificates/trust-source/anchors update-ca-trust
/etc/pki/trust/anchors update-ca-certificates
X
  # Debian、Ubuntu 和 Alpine。資料夾不一定已經建立
  command -v update-ca-certificates >/dev/null 2>&1 && echo "/usr/local/share/ca-certificates/$name-root.crt update-ca-certificates"
}

as_root() {
  if [ "$(id -u)" = 0 ]; then "$@"; else sudo "$@"; fi
}

# Chrome 和 Firefox 在 Linux 上用自己的憑證清單，不看系統的。
nss_databases() {
  for dir in "$HOME/.pki/nssdb" "$HOME/snap/chromium/current/.pki/nssdb" "$HOME"/.mozilla/firefox/*/ "$HOME"/snap/firefox/common/.mozilla/firefox/*/ \
    "${XDG_CONFIG_HOME:-$HOME/.config}"/mozilla/firefox/*/ "$HOME"/.var/app/org.mozilla.firefox/.mozilla/firefox/*/ "$HOME"/.var/app/org.mozilla.firefox/config/mozilla/firefox/*/; do
    [ -f "${dir%/}/cert9.db" ] && printf '%s\n' "${dir%/}"
  done
}

trust() {
  root_cert
  if [ "$(uname)" = Darwin ]; then
    t 'macOS 會要求輸入登入密碼。' 'macOS will ask for your login password.'
    security add-trusted-cert -r trustRoot -k "$HOME/Library/Keychains/login.keychain-db" "$cert" || die "$(t '憑證未加入。' "The certificate wasn't added.")"
  else
    store=$(system_store)
    if [ -n "$store" ]; then
      as_root install -D -m 644 "$cert" "${store% *}" && as_root "${store##* }" || die "$(t '憑證未加入系統清單。' "It wasn't added to the system's list.")"
    else
      t '無法辨識這個 Linux 的憑證清單，請手動加入根憑證。' "Couldn't find this Linux system's certificate store. Add the root certificate yourself."
    fi
    if command -v certutil >/dev/null 2>&1; then
      nss_databases | while IFS= read -r db; do
        certutil -d "sql:$db" -D -n "$label" >/dev/null 2>&1
        certutil -d "sql:$db" -A -t 'C,,' -n "$label" -i "$cert" && t "已加入瀏覽器清單：$db" "Added to the browser's list: $db"
      done
    else
      [ -n "${WSL_DISTRO_NAME:-}" ] || t 'Chrome 和 Firefox 需另外設定：請安裝 certutil（Ubuntu 的套件名稱為 libnss3-tools），再重新執行。' 'Chrome and Firefox need one more step: install certutil (the libnss3-tools package on Ubuntu), then run this again.'
    fi
    if certutil_exe=$(windows certutil.exe); then
      t 'Windows 會詢問是否安裝憑證，請選「是」。' 'Windows will ask whether to install the certificate. Choose Yes.'
      "$certutil_exe" -user -addstore Root "$(wslpath -w "$cert")" >/dev/null || die "$(t '憑證未加入 Windows 的清單，因此 Windows 的瀏覽器會顯示警告。' "It wasn't added to Windows, so browsers on Windows will show a warning.")"
    fi
  fi
  t '完成。如果開啟網域時仍顯示警告，請關閉所有瀏覽器視窗後重新開啟。' 'Done. If a domain still shows a warning, close every browser window and open it again.'
}

untrust() {
  if [ "$(uname)" = Darwin ]; then
    keychain=$HOME/Library/Keychains/login.keychain-db
    all=$(security find-certificate -a -Z -c 'DevDomain Local CA' "$keychain" | awk '/^SHA-1/ {print $3}')
    # 每一套的憑證名稱都一樣。還有別套時只刪自己的，不然別套的網域會跳警告
    if [ -n "$(other_sets)" ]; then
      own=$("$engine" exec "$name" devdomain cert 2>/dev/null | openssl x509 -noout -fingerprint -sha1 2>/dev/null | sed 's/.*=//; s/://g')
      [ -n "$own" ] || die "$(t '這台電腦還有其他 DevDomain，且無法取得目前這一套的憑證，因此保留憑證。移除最後一套時會一併移除。' "There is another DevDomain on this computer and this one's certificate couldn't be read, so it isn't clear which certificate to remove. It was left in place and will be cleaned up when you remove the last one.")"
      all=$(printf '%s\n' "$all" | grep -ixF "$own")
    fi
    found=
    for sha in $all; do
      security delete-certificate -Z "$sha" "$keychain" && found=1
    done
    [ -n "$found" ] || die "$(t '這台電腦未信任 DevDomain 的憑證。' "This computer doesn't trust a DevDomain certificate.")"
  else
    store=$(system_store)
    if [ -n "$store" ] && [ -f "${store% *}" ]; then
      fresh=
      [ "${store##* }" != update-ca-certificates ] || fresh=--fresh
      # shellcheck disable=SC2086
      as_root rm -f "${store% *}" && as_root "${store##* }" $fresh
    fi
    if command -v certutil >/dev/null 2>&1; then
      nss_databases | while IFS= read -r db; do certutil -d "sql:$db" -D -n "$label" >/dev/null 2>&1; done
    fi
    if certutil_exe=$(windows certutil.exe); then
      root_cert
      # 用指紋找，才不會刪到直接裝在 Windows 上的那一套
      sha=$(sed '/CERTIFICATE/d' "$cert" | base64 -d | sha1sum | cut -d' ' -f1)
      "$certutil_exe" -user -delstore Root "$sha" >/dev/null 2>&1
    fi
  fi
  t '已移除。' 'Removed.'
}

host_help() {
  t '
在本機執行的指令：
  install               啟動，並信任憑證
  uninstall             移除 DevDomain，執行前會先確認
  doctor                檢查環境，並說明如何修正問題
  up [--cmd] [--build]  啟動。--cmd 使用 cmd 版，--build 重新建立 image
  down                  停止並移除 container，並停止 devdomain-host。設定和憑證會保留
  upgrade [--check]     更新 DevDomain。--check 只檢查是否有新版
  open                  在瀏覽器開啟管理畫面
  trust                 讓這台電腦信任 DevDomain 的憑證
  untrust               取消信任 DevDomain 的憑證' '
Commands that run on this computer:
  install               Start, and trust the certificate
  uninstall             Remove everything. Asks first
  doctor                Check for problems and explain how to fix them
  up [--cmd] [--build]  Start. --cmd is the command-line version, --build rebuilds the image
  down                  Stop and remove the container, and stop devdomain-host. Settings and certificates are kept
  upgrade [--check]     Update DevDomain. --check only looks for a new version
  open                  Open DevDomain in the browser
  trust                 Make this computer trust the DevDomain certificate
  untrust               Undo trust'
}

in_container() {
  tty=
  [ -t 0 ] && [ -t 1 ] && tty=-t
  # shellcheck disable=SC2086
  "$engine" exec -i $tty -e "DEVDOMAIN_LANG=$language" "$name" devdomain "$@"
  code=$?
  not_running $code
  return $code
}

not_running() {
  if [ "$1" = 125 ] || [ "$1" = 126 ]; then t 'DevDomain 未執行。請先執行 ./devdomain.sh up。' "DevDomain isn't running. Run ./devdomain.sh up first." >&2; fi
}

# logs export 這種指令，內容存到 -o 指定的檔案。先寫到旁邊的暫存檔，成功才換過去，失敗時不會蓋掉原本的
export_records() {
  file=
  count=$#
  while [ "$count" -gt 0 ]; do # 把 -o 和後面的檔案拿掉，其他的照原本的順序
    word=$1
    shift
    count=$((count - 1))
    if [ "$word" = -o ] && [ -z "$file" ] && [ "$count" -gt 0 ]; then
      file=$1
      shift
      count=$((count - 1))
    else
      set -- "$@" "$word"
    fi
  done
  if [ -z "$file" ]; then
    in_container "$@"
    return
  fi
  part=$file.$$.tmp
  : >"$part" && chmod 600 "$part" # cert new 的內容有私鑰
  "$engine" exec -e "DEVDOMAIN_LANG=$language" "$name" devdomain "$@" >"$part"
  code=$?
  if [ $code = 0 ] && mv -f "$part" "$file"; then
    t "已匯出到 $file" "Exported to $file"
    return
  fi
  rm -f "$part"
  not_running $code
  [ $code != 0 ] || code=1 # 換不過去
  return $code
}

# 環境變數和 .env 指定的，再來是系統的
system=$(planned DEVDOMAIN_LANG "${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}")
[ -n "$system" ] || system=$(defaults read -g AppleLocale 2>/dev/null) || system=en
# 使用者在「外觀和語言」選的，devdomain-host 會記在這裡
language=$(cat "$host_dir/language" 2>/dev/null)
language=${language:-$system}
export DEVDOMAIN_LANG="$language"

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
  server | group | container | run | upgrade)
    [ -x "$host_exe" ] || die "$(t '找不到 devdomain-host。請先執行 ./devdomain.sh up。' "devdomain-host isn't here yet. Run ./devdomain.sh up first.")"
    exec "$host_exe" "$@" # 換成 devdomain-host，停止通知才送得到
    ;;
  untrust) untrust ;;
  export)
    if [ $# = 2 ]; then
      "$engine" exec "$name" devdomain export >"$2" && t "已匯出到 $2" "Exported to $2"
    else
      in_container "$@"
    fi
    ;;
  logs | events | stats)
    if [ "${2:-}" = export ]; then export_records "$@"; else in_container "$@"; fi
    ;;
  cert)
    if [ "${2:-}" = new ]; then export_records "$@"; else in_container "$@"; fi
    ;;
  import)
    if [ $# -ge 4 ] && [ "$2" = --from ]; then
      from=$3 yes='' file=''
      shift 3
      for arg in "$@"; do
        case $arg in --yes | -y) yes=--yes ;; *) file=$arg ;; esac
      done
      [ -f "$file" ] || die "$(t "找不到 $file" "Can't find $file")"
      read_file() { "$engine" exec -i -e "DEVDOMAIN_LANG=$language" "$name" devdomain import --from "$from" "$@" <"$file"; }
      if [ -z "$yes" ]; then # 先列出來。內容是從檔案送進去的，那邊沒辦法問
        read_file || exit $?
        printf '%s ' "$(t '要加入嗎？輸入 y 繼續：' 'Add them? Type y to continue:')"
        read -r answer || answer=
        case $answer in y | Y | yes) ;; *) t '已取消加入。' 'Nothing was added.' && exit 0 ;; esac
      fi
      read_file --yes
      exit $?
    fi
    option=
    if [ $# = 3 ] && [ "$2" = --add ]; then
      option=--add
      shift
    fi
    if [ $# = 2 ] && [ "$2" != --add ]; then # 檔案在這台電腦上，內容要送進 container
      [ -f "$2" ] || die "$(t "找不到 $2" "Can't find $2")"
      # shellcheck disable=SC2086
      "$engine" exec -i -e "DEVDOMAIN_LANG=$language" "$name" devdomain import $option <"$2"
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
