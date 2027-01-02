#!/bin/sh
# 從 logo 重做 Windows 要用的檔案：小圖示 icon.ico，還有寫進 devdomain-host.exe 的名稱和圖示。
# 名稱會出現在通知上面和工作列的設定裡，沒有寫的話會變成「devdomain-host.exe」。
# 執行：podman run --rm -v "${PWD}:/src" -w /src docker.io/library/alpine:3 sh backend/internal/host/tray/icon.sh
set -eu
apk add -q --no-cache rsvg-convert icoutils llvm
icon=backend/internal/host/tray/icon.ico
raw=
for size in 16 20 24 32 40 48 64; do
  rsvg-convert -w $size -h $size frontend/public/icon.svg -o /tmp/$size.png
  raw="$raw --raw=/tmp/$size.png"
done
# shellcheck disable=SC2086
icotool -c -o $icon $raw
cat >/tmp/app.rc <<RC
1 ICON "$PWD/$icon"
1 VERSIONINFO
BEGIN
  BLOCK "StringFileInfo"
  BEGIN
    BLOCK "040404B0"
    BEGIN
      VALUE "FileDescription", "DevDomain"
      VALUE "ProductName", "DevDomain"
    END
  END
  BLOCK "VarFileInfo"
  BEGIN
    VALUE "Translation", 0x0404, 0x04B0
  END
END
RC
for arch in amd64:x86_64 arm64:aarch64; do
  llvm-windres --no-preprocess --target=${arch#*:}-w64-mingw32 -O coff /tmp/app.rc backend/cmd/devdomain-host/app_windows_${arch%:*}.syso
done
