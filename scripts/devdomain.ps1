# DevDomain 在 Windows 上的指令入口。
# install、uninstall、up、down、open、doctor、trust、untrust 在本機執行，server 和 run 交給本機的 devdomain-host，
# 其他指令交給 container 裡的 devdomain。

$root = Split-Path $PSScriptRoot
# 想在同一台電腦放兩套時，用環境變數換名稱，port 也要一起換
$name = if ($env:DEVDOMAIN_NAME) { $env:DEVDOMAIN_NAME } else { 'devdomain' }
$hostDir = Join-Path $root 'host'
$hostExe = Join-Path $hostDir 'devdomain-host.exe'
$utf8 = New-Object System.Text.UTF8Encoding $false

# container 印出來的是 UTF-8，主控台不換編碼的話中文會變亂碼。
$oldEncoding = [Console]::OutputEncoding
[Console]::OutputEncoding = $utf8
$OutputEncoding = $utf8

# 中文以外都說英文。第一個是中文，第二個是英文
function T([string]$zh, [string]$en) { if ($language -match '^(zh|nan)') { return $zh } else { return $en } }

function Stop-WithMessage([string]$text) {
    [Console]::Error.WriteLine($text)
    if ($holding) { Read-Host (T '按 Enter 關閉' 'Press Enter to close') | Out-Null } # 從開始功能表打開的，不停住就看不到原因
    exit 1
}

# 舊版 PowerShell 把參數交給別的程式時，會弄丟空的參數和裡面的雙引號，結尾的反斜線也會讓後面的參數黏在一起，要先跳脫
function ConvertTo-NativeArgument([string]$text) {
    if (-not $text) { return '""' }
    $text = $text -replace '(\\*)"', '$1$1\"'
    if ($text -match '\s') { $text = $text -replace '(\\+)$', '$1$1' }
    return $text
}

function Show-NotRunning { [Console]::Error.WriteLine((T 'DevDomain 未執行。請先執行 devdomain up。' 'DevDomain isn''t running. Run devdomain up first.')) }

# 用 .NET 開程式時沒有人幫忙加引號，要自己包起來
function Join-NativeArguments([string[]]$list) {
    return ($list | ForEach-Object { '"' + ($_ -replace '(\\*)"', '$1$1\"' -replace '(\\+)$', '$1$1') + '"' }) -join ' '
}

# logs export 這種指令，內容存到 -o 指定的檔案。舊版 PowerShell 的 > 會存成 UTF-16，用變數接也會弄丟開頭的 BOM，所以照原樣一個 byte 一個 byte 存。
# 先寫到旁邊的暫存檔，成功才換過去，失敗時不會蓋掉原本的
function Save-Export([string[]]$words) {
    $at = [Array]::IndexOf($words, '-o')
    $file = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($words[$at + 1])
    if (-not [IO.Directory]::Exists((Split-Path $file))) { Stop-WithMessage (T "找不到資料夾 $(Split-Path $file)" "Can't find the folder $(Split-Path $file)") }
    $options = @(for ($i = 0; $i -lt $words.Count; $i++) { if ($i -ne $at -and $i -ne $at + 1) { $words[$i] } })
    $info = New-Object Diagnostics.ProcessStartInfo (Get-Command $engine -CommandType Application | Select-Object -First 1).Source
    $info.Arguments = Join-NativeArguments (@('exec', '-e', "DEVDOMAIN_LANG=$language", $name, 'devdomain') + $options)
    $info.UseShellExecute = $false
    $info.RedirectStandardOutput = $true
    $part = "$file.$PID.tmp"
    try {
        $out = [IO.File]::Create($part)
        try {
            $process = [Diagnostics.Process]::Start($info)
            $process.StandardOutput.BaseStream.CopyTo($out)
            $process.WaitForExit()
        }
        finally { $out.Dispose() }
        if ($process.ExitCode -eq 0) {
            Move-Item -LiteralPath $part -Destination $file -Force
            T "已匯出到 $file" "Exported to $file" | Write-Host
        }
        return $process.ExitCode
    }
    finally { if ([IO.File]::Exists($part)) { [IO.File]::Delete($part) } }
}

function Find-Engine {
    $installed = @(@($env:DEVDOMAIN_ENGINE, 'docker', 'podman') | Where-Object { $_ -and (Get-Command $_ -ErrorAction SilentlyContinue) } | Select-Object -Unique)
    if ($installed.Count -eq 0) { Stop-WithMessage (T '找不到 Docker 或 Podman。請安裝其中一個，再重新執行。' 'Can''t find Docker or Podman. Install one of them, then run this again.') }
    if ($installed.Count -gt 1) {
        foreach ($engine in $installed) {
            & $engine ps 2>&1 | Out-Null
            if ($LASTEXITCODE -eq 0) { return $engine }
        }
    }
    return $installed[0]
}

function Test-Engine {
    & $engine ps 2>&1 | Out-Null
    return $LASTEXITCODE -eq 0
}

function Get-EngineFix {
    if ($engine -eq 'podman') { return (T 'Podman 尚未啟動。請執行 podman machine start，啟動後再試一次。' 'Podman isn''t running. Run podman machine start, then try again.') }
    return (T 'Docker 尚未啟動。請開啟 Docker Desktop，就緒後再試一次。' 'Docker isn''t running. Open Docker Desktop, wait until it''s ready, then try again.')
}

function Get-Setting([string]$key, [string]$fallback) {
    $value = & $engine exec $name printenv $key 2>$null
    if ($LASTEXITCODE -eq 0 -and $value) { return "$value".Trim() }
    return $fallback
}

# 舊版 PowerShell 會把 stderr 的每一行包成錯誤物件
filter ConvertTo-Line {
    $line = if ($_ -is [System.Management.Automation.ErrorRecord]) { $_.Exception.Message } else { "$_" }
    $line -replace '\x1b\[[0-9;]*m', ''
}

# 先換到這個資料夾，才會讀這裡的 .env。podman-compose 不認得 --project-directory
function Invoke-Compose {
    Push-Location -LiteralPath $root
    try {
        & $engine compose -f (Join-Path $root 'compose.yaml') @args 2>&1 | ConvertTo-Line |
            Where-Object { $_.Trim() -and $_ -notmatch 'Executing external compose provider|^System\.Management\.Automation' }
    } finally {
        Pop-Location
    }
}

function Get-RestartCount { return [int]"$(& $engine inspect -f '{{.RestartCount}}' $name 2>$null)" }

# token 讓 container 裡的管理程式和 devdomain-host 認得彼此，只存在這台電腦。
function Get-HostToken {
    [IO.Directory]::CreateDirectory($hostDir) | Out-Null
    $file = Join-Path $hostDir 'token'
    if (-not [IO.File]::Exists($file)) {
        $bytes = New-Object byte[] 24
        [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
        [IO.File]::WriteAllText($file, [BitConverter]::ToString($bytes).Replace('-', '').ToLower() + "`n", $utf8)
    }
    return [IO.File]::ReadAllText($file).Trim()
}

# 不能用 Get-FileHash。使用者從 PowerShell 7 執行時，舊版 PowerShell 可能載不到。
function Get-Hash([string]$file) {
    if (-not [IO.File]::Exists($file)) { return '' }
    $stream = [IO.File]::OpenRead($file)
    try { return [BitConverter]::ToString([System.Security.Cryptography.SHA256]::Create().ComputeHash($stream)).Replace('-', '') }
    finally { $stream.Close() }
}

# compose.yaml 寫的版本。想從別的地方下載 image 時，用環境變數或 .env 的 DEVDOMAIN_IMAGE 換
function Get-Image {
    $version = [regex]::Match([IO.File]::ReadAllText((Join-Path $root 'compose.yaml')), '(?m)^\s+VERSION: (\S+)').Groups[1].Value
    return "$(Get-Planned 'DEVDOMAIN_IMAGE' 'ghcr.io/mukula1221/devdomain'):$version"
}

# 有現成的就下載，不用在這台電腦建立。下載不到時，compose 會自己建立
function Get-ReadyImage {
    $image = Get-Image
    & $engine image inspect $image 2>&1 | Out-Null
    if ($LASTEXITCODE -eq 0) { return }
    T "正在下載 $image" "Downloading $image"
    & $engine pull $image
    if ($LASTEXITCODE -ne 0) { T '無法下載 image，改為在這台電腦建立，需要數分鐘。' 'Couldn''t download it, so it will be built on this computer. This takes a few minutes.' }
}

# 原本用 docker run 直接開的，換成 compose 管理的，才接得上這台電腦。設定和憑證都留著
function Convert-PlainContainer {
    $image = & $engine ps -a --filter "name=^$name`$" --format '{{.Image}}' 2>$null
    # 不能看 com.docker.compose.project。用 compose 建的 image 也帶著，docker run 開的會跟著有
    if (-not $image -or (& $engine ps -a --filter "name=^$name`$" --filter label=com.docker.compose.container-number --format '{{.Names}}' 2>$null)) { return }
    if ("$image" -notmatch '(^|/)devdomain([:@]|$)') { Stop-WithMessage (T "已有其他 container 使用 $name 這個名稱，請先重新命名或移除。" "Another container is already named $name. Rename or remove it first.") }
    T '正在移轉以 docker run 啟動的 DevDomain，設定和憑證會保留。' 'Taking over the DevDomain you started with docker run. Your settings and certificate are kept.'
    $lines = @()
    foreach ($line in @(& $engine inspect -f '{{range .Config.Env}}{{println .}}{{end}}' $name)) {
        $key, $value = "$line".Trim().Split('=', 2)
        if ($key -in 'DEVDOMAIN_HTTP_PORT', 'DEVDOMAIN_HTTPS_PORT', 'DEVDOMAIN_UI_PORT', 'DEVDOMAIN_HOST_PORT' -and $value -and -not (Get-Planned $key '')) { $lines += "$key=$value"; [Environment]::SetEnvironmentVariable($key, $value) }
    }
    if ($lines) { [IO.File]::AppendAllText((Join-Path $root '.env'), ($lines -join "`n") + "`n", $utf8) } # 下次啟動也要用同樣的 port
    $volume = @(& $engine inspect -f '{{range .Mounts}}{{.Destination}}|{{.Name}}{{println}}{{end}}' $name) | Where-Object { "$_".StartsWith('/data|') } | ForEach-Object { "$_".Trim().Substring(6) } | Select-Object -First 1
    & $engine stop $name 2>&1 | Out-Null
    if ($volume -and $volume -ne "${name}_data") {
        & $engine run --rm --user 0 --entrypoint cp -v "${volume}:/from" -v "${name}_data:/to" (Get-Image) -a /from/. /to/
        if ($LASTEXITCODE -ne 0) { & $engine start $name 2>&1 | Out-Null; Stop-WithMessage (T '無法移轉原本的設定，未做任何變更。原因請見上方訊息。' 'Couldn''t move your settings, so nothing was changed. The reason is shown above.') }
    }
    & $engine rm $name 2>&1 | Out-Null
}

function Expand-Gzip([string]$from, [string]$to) {
    $in = [IO.File]::OpenRead($from)
    try {
        $out = [IO.File]::Create($to)
        try { (New-Object IO.Compression.GZipStream $in, ([IO.Compression.CompressionMode]::Decompress)).CopyTo($out) } finally { $out.Close() }
    }
    finally { $in.Close() }
}

# image 裡給這台電腦用的 devdomain-host。跟 container 永遠是同一版
function Get-HostInside { return "/opt/devdomain/host/windows-$(Get-Architecture)" }
function Get-Architecture { if ("$env:PROCESSOR_ARCHITEW6432 $env:PROCESSOR_ARCHITECTURE" -match 'ARM64') { return 'arm64' } else { return 'amd64' } }
function Get-HostHash { return "$(& $engine exec $name cat "$(Get-HostInside).sha256" 2>$null)".Trim() }

# devdomain-host 在這台電腦上跑，負責認出開發 server，也負責更新 DevDomain。
function Start-HostProgram {
    $new = Get-HostHash
    if (-not $new) { return (T '這個 image 沒有 devdomain-host，無法自動偵測專案。請執行 devdomain up --build 重新建立。' 'This image has no devdomain-host, so projects won''t be detected automatically. Run devdomain up --build to rebuild it.') }
    $env:DEVDOMAIN_HOST_DIR = $hostDir
    $env:DEVDOMAIN_ENGINE = $engine
    $env:DEVDOMAIN_NAME = $name
    foreach ($key in 'DEVDOMAIN_PROXY', 'DEVDOMAIN_RELEASES', 'DEVDOMAIN_IMAGE') { [Environment]::SetEnvironmentVariable($key, (Get-Planned $key '')) }
    $env:DEVDOMAIN_HOST_PORT = Get-Setting 'DEVDOMAIN_HOST_PORT' '8901'
    $env:DEVDOMAIN_HTTPS_PORT = Get-Setting 'DEVDOMAIN_HTTPS_PORT' '443'
    $env:DEVDOMAIN_UI_PORT = if ((Get-Setting 'DEVDOMAIN_MODE' 'ui') -eq 'ui') { Get-Setting 'DEVDOMAIN_UI_PORT' '8900' } # cmd 版沒有管理畫面
    $old = Get-Hash $hostExe
    if ($new -ne $old) {
        if ($old) {
            & $hostExe stop
            # devdomain run 還開著的話，舊的執行檔刪不掉，但是可以改名
            [IO.File]::Move($hostExe, "$hostExe.$([DateTime]::Now.Ticks).old")
        }
        # podman 的服務從 container 複製過檔案之後，就讀不到任何 container 的 log。先讀過一次就不會（podman#29822）
        & $engine logs --tail 1 $name 2>&1 | Out-Null
        & $engine cp "${name}:$(Get-HostInside).gz" "$hostExe.gz" 2>&1 | Out-Null
        if ([IO.File]::Exists("$hostExe.gz")) { Expand-Gzip "$hostExe.gz" $hostExe; [IO.File]::Delete("$hostExe.gz") }
        Get-ChildItem $hostDir -Filter '*.old' | Remove-Item -ErrorAction SilentlyContinue # 還在用的留到下次
        if ((Get-Hash $hostExe) -ne $new) { return (T '無法複製 devdomain-host，因此無法自動偵測專案。手動新增的網域不受影響。' 'Couldn''t copy devdomain-host, so projects won''t be detected automatically. Domains you added yourself aren''t affected.') }
    }
    $env:DEVDOMAIN_LANG = $system # 使用者選的，devdomain-host 自己會讀
    & $hostExe start
    $env:DEVDOMAIN_LANG = $language
    if ($LASTEXITCODE -ne 0) { return (T 'devdomain-host 啟動失敗，原因請見上方訊息。手動新增的網域不受影響。' 'devdomain-host didn''t start. The reason is shown above. Domains you added yourself aren''t affected.') }
    $me = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
    if ($me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        T '目前以系統管理員身分執行，devdomain-host 也會有系統管理員權限。一般使用時，請在一般終端機執行。' 'You''re running this as administrator, so devdomain-host has administrator rights too. A normal terminal is enough for everyday use.'
    }
}

function Start-DevDomain([string[]]$options) {
    if (-not (Test-Engine)) { Stop-WithMessage (Get-EngineFix) }
    $env:DEVDOMAIN_MODE = 'ui'
    $env:DEVDOMAIN_LANG = $system # 使用者選的不用給。換了的話，container 會重新建立，網域會斷一下
    $env:DEVDOMAIN_HOST_TOKEN = Get-HostToken
    $env:DEVDOMAIN_HOST_OS = 'windows'
    $env:DEVDOMAIN_HOST_ARCH = Get-Architecture
    $compose = @('up', '-d')
    foreach ($option in $options) {
        switch ($option) {
            '--cmd' { $env:DEVDOMAIN_MODE = 'cmd' }
            '--ui' { }
            '--build' { $compose += '--build' }
            default { Stop-WithMessage (T '用法：devdomain up [--cmd] [--build]' 'Usage: devdomain up [--cmd] [--build]') }
        }
    }
    if ($compose -notcontains '--build') { Get-ReadyImage }
    Convert-PlainContainer
    $zone = $env:TZ
    $env:TZ = Get-Planned 'TZ' (Get-TimeZoneName)
    Invoke-Compose @compose
    $env:DEVDOMAIN_LANG = $language
    $env:TZ = $zone # 從 DevDomain 啟動的伺服器不要受影響
    if ($LASTEXITCODE -ne 0) {
        Stop-WithMessage ((T '啟動失敗，原因請見上方訊息。如果 port 已被佔用，可改用其他 port，例如：' 'It didn''t start. The reason is shown above. If a port is in use, you can try another one, for example:') + "`n  `$env:DEVDOMAIN_HTTPS_PORT = 8443`n  .\devdomain up")
    }
    $before = Get-RestartCount
    for ($i = 0; $i -lt 120; $i++) {
        & $engine exec $name devdomain status --quiet 2>&1 | Out-Null
        if ($LASTEXITCODE -eq 0) {
            Start-HostProgram
            if ($env:DEVDOMAIN_MODE -eq 'ui') { ''; T "已啟動。請點選右下角的 DevDomain 圖示，或開啟 $(Get-PageUrl)" "DevDomain is running. Click its icon near the clock, or open $(Get-PageUrl)" }
            else { ''; T '已啟動 cmd 版。執行 devdomain help 檢視可用的指令。' 'The command-line version is running. Run devdomain help to see the commands.' }
            if (-not $installing -and -not (Test-CurrentTrusted)) { T '瀏覽器尚未信任憑證，開啟網域時會顯示警告。請執行 devdomain trust。' 'The browser doesn''t trust the certificate yet, so domains will show a warning. Run devdomain trust once to fix that.' }
            return
        }
        # 一開就停掉的，等再久也不會好。早一點說，自己更新時才能早一點換回舊版
        if ((Get-RestartCount) -ge $before + 3) {
            & $engine logs --tail 10 $name 2>&1 | ConvertTo-Line
            Stop-WithMessage (T 'container 啟動後隨即停止，原因請見上方訊息。' 'The container stops right after it starts. The reason is shown above.')
        }
        Start-Sleep -Milliseconds 500
    }
    Stop-WithMessage (T "等待一分鐘後仍未就緒。請執行 $engine logs $name 檢視原因。" "It still isn't ready after a minute. Run $engine logs $name to see why.")
}

function Get-RootCertificate {
    $pem = & $engine exec $name devdomain cert
    if ($LASTEXITCODE -ne 0) { Stop-WithMessage (T '無法取得根憑證。請先執行 devdomain up。' 'Couldn''t get the root certificate. Run devdomain up first.') }
    $file = Join-Path ([IO.Path]::GetTempPath()) 'devdomain-root.crt'
    [IO.File]::WriteAllText($file, ($pem -join "`n") + "`n", $utf8)
    return $file
}

# 不能用 Cert: 磁碟機。使用者從 PowerShell 7 執行時會載不到，查什麼都是「無」，也不會報錯。
function Get-TrustedRoots {
    $store = New-Object System.Security.Cryptography.X509Certificates.X509Store 'Root', 'CurrentUser'
    $store.Open('ReadOnly')
    try { return @($store.Certificates) }
    finally { $store.Close() }
}

function Test-Trusted([string]$thumbprint) {
    return (Get-TrustedRoots).Thumbprint -contains $thumbprint
}

function Add-Trust {
    $file = Get-RootCertificate
    $cert = New-Object System.Security.Cryptography.X509Certificates.X509Certificate2 $file
    if (Test-Trusted $cert.Thumbprint) {
        T '憑證已受信任，不需再次設定。' 'The certificate is already trusted. Nothing to do.'
    }
    else {
        T 'Windows 詢問是否安裝憑證時，請按「是」。' 'Windows will ask whether to install the certificate. Click Yes.'
        certutil.exe -user -addstore Root $file | Out-Null
        if (Test-Trusted $cert.Thumbprint) { (T '完成。如果開啟網域時仍顯示警告，請關閉所有瀏覽器視窗後重新開啟。' 'Done. If a domain still shows a warning, close every browser window and open it again.') }
        else { $failed = T '憑證未加入。可能是按了「否」，或公司的電腦政策不允許。' 'The certificate wasn''t added. You may have clicked No, or your company''s policy may not allow it.' }
    }
    Remove-Item $file
    if ($failed -and -not $installing) { Stop-WithMessage $failed }
    if ($failed) { $failed; T '未信任憑證時仍可使用，但開啟網域會顯示警告。如需重試，請執行 devdomain trust。' 'You can use DevDomain without trusting the certificate, but domains will show a warning. To try again, run devdomain trust.' } # 安裝的後面幾步照做
}

function Get-PageUrl { return "http://localhost:$(Get-Setting 'DEVDOMAIN_UI_PORT' '8900')" }

# 這一套現在的根憑證。container 沒在跑就拿不到，是空白
function Get-OwnThumbprint {
    $pem = & $engine exec $name devdomain cert 2>$null
    if ($LASTEXITCODE -ne 0) { return '' }
    $cert = New-Object System.Security.Cryptography.X509Certificates.X509Certificate2 (, [Text.Encoding]::ASCII.GetBytes(($pem -join "`n")))
    return $cert.Thumbprint
}

# 信任清單裡有沒有現在這一張根憑證
function Test-CurrentTrusted {
    $own = Get-OwnThumbprint
    return -not $own -or (Test-Trusted $own) # 拿不到就不要亂提醒
}

# 同一台電腦上，用別的名稱放的那幾套。用 compose 加的標籤找，image 重建過也認得出來
function Get-OtherSets {
    return @(& $engine ps -a --filter label=com.docker.compose.service=devdomain --format '{{.Names}}' 2>$null | Where-Object { $_ -and $_ -ne $name })
}

function Get-ShortcutPath {
    $title = if ($name -eq 'devdomain') { 'DevDomain' } else { "DevDomain $name" }
    return Join-Path ([Environment]::GetFolderPath('Programs')) "$title.lnk"
}

# 開始功能表的捷徑，重開機之後不用再打開終端機
function Add-Shortcut {
    $link = (New-Object -ComObject WScript.Shell).CreateShortcut((Get-ShortcutPath))
    $link.TargetPath = Join-Path $root 'devdomain.cmd'
    $link.Arguments = 'launch'
    $link.WorkingDirectory = $root
    $link.Description = T '啟動 DevDomain，或開啟管理畫面' 'Start DevDomain, or open its page'
    if ([IO.File]::Exists($hostExe)) { $link.IconLocation = "$hostExe,0" }
    $link.Save()
}

# 放在 Windows 本來就會找的資料夾，不用改 PATH，任何地方都能用 devdomain 指令
function Get-CommandPath { return Join-Path $env:LOCALAPPDATA 'Microsoft\WindowsApps\devdomain.cmd' }

function Test-OurCommand { return [IO.File]::Exists((Get-CommandPath)) -and [IO.File]::ReadAllText((Get-CommandPath)).Contains('rem DevDomain') }

function Add-Command {
    $file = Get-CommandPath
    $folder = Split-Path $file
    $findable = $env:PATH.Split(';') | Where-Object { $_.TrimEnd('\') -eq $folder }
    # 另外取名的那一套不放，才不會搶走原本的。別人放的同名檔案也不蓋掉
    if ($name -ne 'devdomain' -or -not $findable -or ([IO.File]::Exists($file) -and -not (Test-OurCommand))) { return }
    $target = Join-Path $root 'devdomain.cmd'
    $lines = @('@echo off', 'rem DevDomain', "call `"$target`" %*", 'exit /b %ERRORLEVEL%')
    if ($target -match '[^\x00-\x7f]') {
        # cmd 用視窗目前的編碼讀這個檔案，每個視窗可能不一樣。資料夾名稱有中文時，先換成 UTF-8 再讀那一行
        $lines = @('@echo off', 'rem DevDomain', 'setlocal', 'for /f "tokens=2 delims=:." %%a in (''chcp'') do set "old=%%a"', 'chcp 65001 >nul',
            "call `"$target`" %*", 'set "code=%ERRORLEVEL%"', 'chcp %old% >nul', 'exit /b %code%')
    }
    [IO.File]::WriteAllText($file, ($lines -join "`r`n") + "`r`n", $utf8)
    (T '可在任何資料夾使用 devdomain 指令，例如 devdomain run npm run dev。' 'You can use the devdomain command in any folder, such as devdomain run npm run dev.')
}

function Test-Running { return "$(& $engine ps --filter "name=^$name`$" --format '{{.Status}}' 2>$null)" -like 'Up*' }

function Open-Page {
    if ((Get-Setting 'DEVDOMAIN_MODE' 'ui') -eq 'ui') { Start-Process (Get-PageUrl) }
}

function Install-DevDomain {
    $script:installing = $true
    Start-DevDomain @()
    ''
    Add-Trust
    Add-Shortcut
    Add-Command
    T '已將「DevDomain」加入開始功能表。重新開機後，請先啟動 Docker 或 Podman，再從開始功能表啟動 DevDomain。' 'DevDomain is now in the Start menu. After restarting your computer, open Docker or Podman first, then start DevDomain from there.'
    Open-Page
}

function Uninstall-DevDomain([string[]]$options) {
    if (-not (Test-Engine)) { Stop-WithMessage (Get-EngineFix) }
    T @'
將移除以下項目：
  - 網域的設定、變更紀錄和憑證
  - 自動偵測的專案清單和伺服器 log。專案檔案不受影響
  - 開始功能表的捷徑、這台電腦對憑證的信任、DevDomain 的 image

'@ @'
This removes:
  - Domain settings, change history and certificates
  - The list of projects and their server logs. Your projects are not touched
  - The Start menu shortcut, this computer's trust in the certificate, and the DevDomain image

'@
    if ($options -notcontains '--yes' -and (Read-Host (T '確定要移除嗎？輸入 y 繼續' 'Remove DevDomain? Type y to continue')) -notin 'y', 'Y', 'yes') { Stop-WithMessage (T '已取消移除。' 'Nothing was removed.') }
    Remove-Trust
    if ([IO.File]::Exists($hostExe)) { $env:DEVDOMAIN_HOST_DIR = $hostDir; & $hostExe stop }
    Invoke-Compose down --volumes
    if ($LASTEXITCODE -ne 0) { Stop-WithMessage (T '部分項目無法移除，原因請見上方訊息。排除後請重新執行。' 'Couldn''t remove everything. The reason is shown above. Fix it, then run this again.') }
    if (@(Get-OtherSets).Count -eq 0) { # 每一套用同樣的 image，還有別套時不能刪
        foreach ($image in @(& $engine images --format '{{.Repository}}:{{.Tag}}' | Where-Object { $_ -match '(^|/)devdomain:\d' })) { & $engine rmi $image 2>&1 | Out-Null }
    }
    if ([IO.File]::Exists((Get-ShortcutPath))) { [IO.File]::Delete((Get-ShortcutPath)) }
    # 登入 Windows 時開啟。名稱跟 backend/internal/host/login 一樣
    Remove-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name ([IO.Path]::GetFileNameWithoutExtension((Get-ShortcutPath))) -ErrorAction SilentlyContinue
    if ($name -eq 'devdomain' -and (Test-OurCommand)) { [IO.File]::Delete((Get-CommandPath)) }
    if ([IO.Directory]::Exists($hostDir)) {
        try { [IO.Directory]::Delete($hostDir, $true) }
        catch { Stop-WithMessage (T "其他項目已移除，但無法刪除 $hostDir，可能有 devdomain run 仍在執行。請關閉後刪除整個資料夾。" "Everything else was removed, but $hostDir couldn't be deleted. A devdomain run may still be open. Close it, then delete the whole folder.") }
    }
    ''
    T "已移除。最後請刪除這個資料夾：$root" "DevDomain was removed. You can now delete this folder: $root"
    (T '如果曾連接 AI 工具，請一併在該工具移除 devdomain。Claude Code 請執行：claude mcp remove --scope user devdomain' 'If you connected an AI tool, remove devdomain there too. For Claude Code, run: claude mcp remove --scope user devdomain')
}

# 還沒啟動時，從環境變數和 .env 看會用哪個 port
function Get-Planned([string]$key, [string]$fallback) {
    $value = [Environment]::GetEnvironmentVariable($key)
    $file = Join-Path $root '.env'
    if (-not $value -and [IO.File]::Exists($file)) {
        $line = [IO.File]::ReadAllLines($file) | Where-Object { $_ -match "^\s*$key\s*=" } | Select-Object -Last 1
        if ($line) { $value = $line.Split('=', 2)[1].Trim().Trim('"', "'") }
    }
    if ($value) { return $value }
    return $fallback
}

# Windows 的顯示語言。終端機的編碼顯示不了中文時（例如 UTF-8），Get-UICulture 一律回答英文，所以要問 .NET 自己查到的
function Get-DisplayLanguage {
    $property = [Globalization.CultureInfo].GetProperty('UserDefaultUICulture', [Reflection.BindingFlags]'NonPublic, Static')
    if ($property) { return $property.GetValue($null).Name }
    return (Get-UICulture).Name
}

# 變更紀錄和 log 的時間要跟這台電腦一樣。container 只認得 Asia/Taipei 這種名稱，Windows 自己的時區名稱不行
function Get-TimeZoneName {
    try {
        [void][Windows.Globalization.Calendar, Windows.Globalization, ContentType = WindowsRuntime]
        return (New-Object Windows.Globalization.Calendar).GetTimeZone()
    } catch { return 'UTC' } # 用 PowerShell 7 直接執行這個檔時拿不到
}

function Get-PortOwner([int]$port) {
    $found = Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $found) { return $null }
    $process = Get-Process -Id $found.OwningProcess -ErrorAction SilentlyContinue
    if ($process) { return $process.ProcessName }
    return (T '其他程式' 'another program')
}

# 一項一項檢查，有問題的說明怎麼修。DevDomain 起不來、打不開管理畫面時用
function Test-Everything {
    $script:wrong = 0
    function Good([string]$text) { "  $(T '正常  ' 'OK     ')  $text" }
    function Bad([string]$text, [string]$fix) { $script:wrong++; "  $(T '有問題' 'Problem')  $text"; "           $fix" }
    if (-not (Test-Engine)) { return (Bad (T "$engine 沒有回應" "$engine isn't responding") (Get-EngineFix)) }
    Good (T "$engine 執行中" "$engine is running")
    if (-not (Test-Running)) {
        $state = "$(& $engine ps -a --filter "name=^$name`$" --format '{{.Status}}' 2>$null)"
        Bad (T 'DevDomain 未執行' 'DevDomain isn''t running') $(if ($state) { (T "container 已停止（$state）。請執行 devdomain up。" "The container is stopped ($state). Run devdomain up.") } else { (T '請執行 devdomain up。' 'Run devdomain up.') })
        foreach ($x in @(('DEVDOMAIN_HTTP_PORT', '80'), ('DEVDOMAIN_HTTPS_PORT', '443'), ('DEVDOMAIN_UI_PORT', '8900'), ('DEVDOMAIN_HOST_PORT', '8901'))) {
            $port = Get-Planned $x[0] $x[1]
            $owner = Get-PortOwner $port
            if ($owner) { Bad (T "$port 已被 $owner 佔用" "Port $port is already used by $owner") (T "請關閉佔用的程式，或在 .env 將 $($x[0]) 改為其他 port，再執行 devdomain up。" "Close that program, or set $($x[0]) in .env to another port, then run devdomain up.") }
        }
        return
    }
    Good (T 'DevDomain 執行中' 'DevDomain is running')
    & $engine exec $name devdomain status --quiet 2>&1 | Out-Null
    if ($LASTEXITCODE -ne 0) { Bad (T 'Caddy 未執行' 'Caddy isn''t running') (T "執行 $engine logs $name 檢視原因。如果最近修改過設定，請執行 devdomain history 找到上一筆，再使用 devdomain restore 還原。" "Run $engine logs $name to see why. If you changed settings recently, find the previous entry with devdomain history and go back to it with devdomain restore.") }
    else { Good (T 'Caddy 執行中' 'Caddy is running') }
    if (Test-CurrentTrusted) { Good (T '這台電腦已信任憑證' 'This computer trusts the certificate') } else { Bad (T '這台電腦尚未信任憑證' 'This computer doesn''t trust the certificate yet') (T '請執行 devdomain trust。' 'Run devdomain trust.') }
    if (-not [IO.File]::Exists($hostExe)) { Bad (T '無法自動偵測專案' 'Projects won''t be detected automatically') (T '請執行 devdomain up。' 'Run devdomain up.') }
    else {
        $env:DEVDOMAIN_HOST_DIR = $hostDir
        & $hostExe server 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { Bad (T '無法偵測這台電腦上的伺服器' 'Can''t see the servers on this computer') (T "背景程式未執行，請執行 devdomain up。原因可能記錄在 $(Join-Path $hostDir 'devdomain-host.log')。" "The background program isn't running. Run devdomain up. The reason may be in $(Join-Path $hostDir 'devdomain-host.log').") }
        elseif ((Get-Hash $hostExe) -ne (Get-HostHash)) { Bad (T '背景程式的版本不符' 'The background program is a different version') (T '請執行 devdomain up 更新到相同版本。' 'Run devdomain up to switch it to the same version.') }
        else { Good (T '自動偵測專案正常' 'Projects are detected automatically') }
    }
    if ((Get-Setting 'DEVDOMAIN_MODE' 'ui') -eq 'ui') { ''; T "管理畫面在 $(Get-PageUrl)，「說明」頁提供更多檢查。" "DevDomain is at $(Get-PageUrl). The Help page has more checks." }
}

function Remove-Trust {
    $own = Get-OwnThumbprint
    $alone = @(Get-OtherSets).Count -eq 0
    if (-not $own -and -not $alone) { return (T '這台電腦還有其他 DevDomain，且無法取得目前這一套的憑證，因此保留憑證。移除最後一套時會一併移除。' 'There is another DevDomain on this computer and this one''s certificate couldn''t be read, so it isn''t clear which certificate to remove. It was left in place and will be cleaned up when you remove the last one.') }
    # 每一套的憑證名稱都一樣。還有別套時只刪自己的，不然別套的網域會跳警告
    $prints = @(Get-TrustedRoots | Where-Object { $_.Thumbprint -eq $own -or ($alone -and $_.Subject -like 'CN=DevDomain Local CA*') } | ForEach-Object { $_.Thumbprint } | Select-Object -Unique)
    if ($prints.Count -eq 0) { return (T '這台電腦未信任 DevDomain 的憑證。' 'This computer doesn''t trust a DevDomain certificate.') }
    T 'Windows 詢問是否刪除憑證時，請按「是」。' 'Windows will ask whether to delete the certificate. Click Yes.'
    foreach ($print in $prints) { certutil.exe -user -delstore Root $print | Out-Null }
    if (@($prints | Where-Object { Test-Trusted $_ }).Count -gt 0) { Stop-WithMessage (T '部分憑證未移除，可能是按了「否」。' 'Some certificates weren''t removed. You may have clicked No.') }
    (T '已移除。' 'Removed.')
}

function Show-HostHelp {
    T @'

在本機執行的指令：
  install               啟動、信任憑證，並建立開始功能表捷徑
  uninstall             移除 DevDomain，執行前會先確認
  doctor                檢查環境，並說明如何修正問題
  up [--cmd] [--build]  啟動。--cmd 使用 cmd 版，--build 重新建立 image
  down                  停止並移除 container，並停止 devdomain-host。設定和憑證會保留
  upgrade [--check]     更新 DevDomain。--check 只檢查是否有新版
  open                  在瀏覽器開啟管理畫面
  trust                 讓這台電腦信任 DevDomain 的憑證
  untrust               取消信任 DevDomain 的憑證
'@ @'

Commands that run on this computer:
  install               Start, trust the certificate, and add a Start menu shortcut
  uninstall             Remove everything. Asks first
  doctor                Check for problems and explain how to fix them
  up [--cmd] [--build]  Start. --cmd is the command-line version, --build rebuilds the image
  down                  Stop and remove the container, and stop devdomain-host. Settings and certificates are kept
  upgrade [--check]     Update DevDomain. --check only looks for a new version
  open                  Open DevDomain in the browser
  trust                 Make this computer trust the DevDomain certificate
  untrust               Undo trust
'@
}

$code = 0
try {
    # 環境變數和 .env 指定的，再來是 Windows 的顯示語言
    $system = Get-Planned 'DEVDOMAIN_LANG' (Get-DisplayLanguage)
    # 使用者在「外觀和語言」選的，devdomain-host 會記在這裡
    $file = Join-Path $hostDir 'language'
    $chosen = if ([IO.File]::Exists($file)) { [IO.File]::ReadAllText($file).Trim() }
    $language = if ($chosen) { $chosen } else { $system }
    $env:DEVDOMAIN_LANG = $language

    $engine = Find-Engine
    $command = if ($args.Count -gt 0) { $args[0] } else { 'help' }
    $rest = @($args | Select-Object -Skip 1)
    $native = @($args | ForEach-Object { ConvertTo-NativeArgument $_ })

    if ($command -eq 'up') { Start-DevDomain $rest }
    elseif ($command -eq 'down') {
        $env:DEVDOMAIN_HOST_DIR = $hostDir
        if ([IO.File]::Exists($hostExe)) { & $hostExe stop }
        Invoke-Compose down
        $code = $LASTEXITCODE
    }
    elseif ($command -eq 'open') { Start-Process (Get-PageUrl) }
    elseif ($command -eq 'install') { Install-DevDomain }
    elseif ($command -eq 'uninstall') { Uninstall-DevDomain $rest }
    elseif ($command -eq 'launch') {
        $quiet = $rest -contains '--quiet' # 登入 Windows 時由 devdomain-host 執行，沒有視窗
        $holding = -not $quiet
        if (-not (Test-Engine)) { Stop-WithMessage (Get-EngineFix) }
        if (-not (Test-Running)) { Start-DevDomain @() }
        elseif ([IO.File]::Exists($hostExe)) { Start-HostProgram } # container 會自己恢復，背景程式不會
        if (-not $quiet) { Open-Page }
    }
    elseif ($command -eq 'doctor') { Test-Everything; if ($script:wrong) { $code = 1 } }
    elseif ($command -eq 'trust') { Add-Trust }
    elseif ($command -in 'server', 'group', 'container', 'run', 'upgrade') {
        if (-not [IO.File]::Exists($hostExe)) { Stop-WithMessage (T '找不到 devdomain-host。請先執行 devdomain up。' 'devdomain-host isn''t here yet. Run devdomain up first.') }
        $env:DEVDOMAIN_HOST_DIR = $hostDir
        & $hostExe @native
        $code = $LASTEXITCODE
    }
    elseif ($command -eq 'untrust') { Remove-Trust }
    elseif ($command -eq 'export' -and $rest.Count -eq 1) {
        $text = & $engine exec $name devdomain export
        $code = $LASTEXITCODE
        if ($code -eq 0) {
            $file = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($rest[0])
            [IO.File]::WriteAllText($file, ($text -join "`n") + "`n", $utf8)
            T "已匯出到 $file" "Exported to $file"
        }
    }
    elseif ((($command -in 'logs', 'events', 'stats' -and $rest[0] -eq 'export') -or ($command -eq 'cert' -and $rest[0] -eq 'new')) -and $rest -contains '-o' -and $rest[-1] -ne '-o') {
        $code = Save-Export (@($command) + $rest)
        if ($code -eq 125 -or $code -eq 126) { Show-NotRunning }
    }
    elseif ($command -eq 'import' -and $rest.Count -gt 0 -and $rest[-1] -ne '--add') { # 檔案在這台電腦上，內容要送進 container
        if (-not (Test-Path $rest[-1])) { Stop-WithMessage (T "找不到 $($rest[-1])" "Can't find $($rest[-1])") }
        $options = @($rest | Select-Object -SkipLast 1)
        $text = [IO.File]::ReadAllText((Resolve-Path $rest[-1]), $utf8)
        $text | & $engine exec -i -e "DEVDOMAIN_LANG=$language" $name devdomain import @options
        $code = $LASTEXITCODE
        if ($code -eq 0 -and $options -contains '--from' -and $options -notcontains '--yes' -and $options -notcontains '-y') { # 上面只列出來。內容是用管線送進去的，那邊沒辦法問
            if ((Read-Host (T '要加入嗎？輸入 y 繼續' 'Add them? Type y to continue')) -in 'y', 'Y', 'yes') {
                $text | & $engine exec -i -e "DEVDOMAIN_LANG=$language" $name devdomain import @options --yes
                $code = $LASTEXITCODE
            }
            else { T '已取消加入。' 'Nothing was added.' }
        }
    }
    else {
        $flags = @('exec', '-i', '-e', "DEVDOMAIN_LANG=$language")
        if (-not [Console]::IsInputRedirected -and -not [Console]::IsOutputRedirected) { $flags += '-t' }
        & $engine @flags $name devdomain @native
        $code = $LASTEXITCODE
        if ($command -in 'help', '-h', '--help') {
            if ([IO.File]::Exists($hostExe)) { ''; & $hostExe help }
            Show-HostHelp
            $code = 0
        }
        elseif ($code -eq 125 -or $code -eq 126) { Show-NotRunning }
    }
}
finally {
    [Console]::OutputEncoding = $oldEncoding
}
exit $code
