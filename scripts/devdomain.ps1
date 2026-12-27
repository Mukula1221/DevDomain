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

function Stop-WithMessage([string]$text) {
    [Console]::Error.WriteLine($text)
    if ($holding) { Read-Host '按 Enter 關閉' | Out-Null } # 從開始功能表打開的，不停住就看不到原因
    exit 1
}

# 舊版 PowerShell 把參數交給別的程式時，會弄丟空的參數和裡面的雙引號，結尾的反斜線也會讓後面的參數黏在一起，要先跳脫
function ConvertTo-NativeArgument([string]$text) {
    if (-not $text) { return '""' }
    $text = $text -replace '(\\*)"', '$1$1\"'
    if ($text -match '\s') { $text = $text -replace '(\\+)$', '$1$1' }
    return $text
}

function Find-Engine {
    $installed = @(@($env:DEVDOMAIN_ENGINE, 'docker', 'podman') | Where-Object { $_ -and (Get-Command $_ -ErrorAction SilentlyContinue) } | Select-Object -Unique)
    if ($installed.Count -eq 0) { Stop-WithMessage '找不到 Docker 或 Podman。先安裝其中一個，再執行一次。' }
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
    if ($engine -eq 'podman') { return 'Podman 還沒開。執行 podman machine start，好了再試一次。' }
    return 'Docker 還沒開。打開 Docker Desktop，等它準備好再試一次。'
}

function Get-Setting([string]$key, [string]$fallback) {
    $value = & $engine exec $name printenv $key 2>$null
    if ($LASTEXITCODE -eq 0 -and $value) { return "$value".Trim() }
    return $fallback
}

function Invoke-Compose {
    & $engine compose --project-directory $root -f (Join-Path $root 'compose.yaml') @args 2>&1 |
        ForEach-Object {
            # 舊版 PowerShell 會把 stderr 的每一行包成錯誤物件
            $line = if ($_ -is [System.Management.Automation.ErrorRecord]) { $_.Exception.Message } else { "$_" }
            $line -replace '\x1b\[[0-9;]*m', ''
        } |
        Where-Object { $_.Trim() -and $_ -notmatch 'Executing external compose provider|^System\.Management\.Automation' }
}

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

# devdomain-host 在這台電腦上跑，負責認出開發 server。執行檔放在 image 裡，跟 container 永遠是同一版。
function Start-HostProgram {
    $inside = '/opt/devdomain/host/devdomain-host'
    $new = "$(& $engine exec $name sha256sum $inside 2>$null)".Split(' ')[0]
    if (-not $new) { return '這個 image 沒有 devdomain-host，不會自動接上專案。執行 devdomain up --build 重新建立。' }
    $env:DEVDOMAIN_HOST_DIR = $hostDir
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
        & $engine cp "${name}:$inside" $hostExe 2>&1 | Out-Null
        Get-ChildItem $hostDir -Filter '*.old' | Remove-Item -ErrorAction SilentlyContinue # 還在用的留到下次
        if ((Get-Hash $hostExe) -ne $new) { return 'devdomain-host 複製不出來，不會自動接上專案。手動新增的網域不受影響。' }
    }
    & $hostExe start
    if ($LASTEXITCODE -ne 0) { return 'devdomain-host 沒有開起來，原因在上面。手動新增的網域不受影響。' }
    $me = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
    if ($me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        '目前是用系統管理員身分執行，devdomain-host 也會有系統管理員權限。平常用一般的終端機執行就好。'
    }
}

function Start-DevDomain([string[]]$options) {
    if (-not (Test-Engine)) { Stop-WithMessage (Get-EngineFix) }
    $env:DEVDOMAIN_MODE = 'ui'
    $env:DEVDOMAIN_HOST_TOKEN = Get-HostToken
    $env:DEVDOMAIN_HOST_OS = 'windows'
    $env:DEVDOMAIN_HOST_ARCH = if ("$env:PROCESSOR_ARCHITEW6432 $env:PROCESSOR_ARCHITECTURE" -match 'ARM64') { 'arm64' } else { 'amd64' }
    $compose = @('up', '-d')
    foreach ($option in $options) {
        switch ($option) {
            '--cmd' { $env:DEVDOMAIN_MODE = 'cmd' }
            '--ui' { }
            '--build' { $compose += '--build' }
            default { Stop-WithMessage '用法：devdomain up [--cmd] [--build]' }
        }
    }
    Invoke-Compose @compose
    if ($LASTEXITCODE -ne 0) {
        Stop-WithMessage "沒有啟動成功，原因在上面。如果是 port 被佔用，可以換一個再試，例如：`n  `$env:DEVDOMAIN_HTTPS_PORT = 8443`n  .\devdomain up"
    }
    for ($i = 0; $i -lt 120; $i++) {
        $status = & $engine exec $name devdomain status 2>$null
        if ($LASTEXITCODE -eq 0 -and "$status" -notmatch '沒有在執行') {
            Start-HostProgram
            if ($env:DEVDOMAIN_MODE -eq 'ui') { "`n已經啟動。點右下角的 DevDomain 圖示，或打開 $(Get-PageUrl)" }
            else { "`n已經啟動 cmd 版。用 devdomain help 看可以用的指令。" }
            if (-not $installing -and -not (Test-CurrentTrusted)) { '瀏覽器還不信任憑證，打開網域會有警告。執行一次 devdomain trust 就好。' }
            return
        }
        Start-Sleep -Milliseconds 500
    }
    Stop-WithMessage "等了一分鐘還沒準備好。用 $engine logs $name 看原因。"
}

function Get-RootCertificate {
    $pem = & $engine exec $name devdomain cert
    if ($LASTEXITCODE -ne 0) { Stop-WithMessage '拿不到根憑證。先執行 devdomain up。' }
    $file = Join-Path ([IO.Path]::GetTempPath()) 'devdomain-root.crt'
    [IO.File]::WriteAllText($file, ($pem -join "`n") + "`n", $utf8)
    return $file
}

# 不能用 Cert: 磁碟機。使用者從 PowerShell 7 執行時會載不到，查什麼都是「沒有」，也不會報錯。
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
        '已經信任過了，不用再做。'
    }
    else {
        'Windows 會問要不要安裝憑證，請按「是」。'
        certutil.exe -user -addstore Root $file | Out-Null
        if (Test-Trusted $cert.Thumbprint) { '完成。打開網域如果還有警告，把瀏覽器全部關掉再打開。' }
        else { $failed = '沒有加進去。可能是按了「否」，或公司的電腦政策不允許。' }
    }
    Remove-Item $file
    if ($failed -and -not $installing) { Stop-WithMessage $failed }
    if ($failed) { "$failed`n沒有信任憑證也能用，只是打開網域會有警告。想再加一次的話，執行 devdomain trust。" } # 安裝的後面幾步照做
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
    $link.Description = '啟動 DevDomain，或打開管理畫面'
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
    '任何資料夾都能用 devdomain 指令，例如 devdomain run npm run dev。'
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
    '開始功能表多了「DevDomain」。重開機之後先開 Docker 或 Podman，再從那裡啟動。'
    Open-Page
}

function Uninstall-DevDomain([string[]]$options) {
    if (-not (Test-Engine)) { Stop-WithMessage (Get-EngineFix) }
    @"
會移除這些東西：
  - 網域的設定、變更紀錄和憑證
  - 自動接上的專案清單和 server log。專案本身不會動到
  - 開始功能表的捷徑、這台電腦對憑證的信任、DevDomain 的 image

"@
    if ($options -notcontains '--yes' -and (Read-Host '確定要移除嗎？輸入 y 繼續') -notin 'y', 'Y', 'yes') { Stop-WithMessage '沒有移除。' }
    Remove-Trust
    if ([IO.File]::Exists($hostExe)) { $env:DEVDOMAIN_HOST_DIR = $hostDir; & $hostExe stop }
    Invoke-Compose down --volumes
    if ($LASTEXITCODE -ne 0) { Stop-WithMessage '沒有移除乾淨，原因在上面。處理好再執行一次。' }
    if (@(Get-OtherSets).Count -eq 0) { # 每一套用同樣的 image，還有別套時不能刪
        foreach ($image in @(& $engine images --format '{{.Repository}}:{{.Tag}}' | Where-Object { $_ -match '(^|/)devdomain:\d' })) { & $engine rmi $image 2>&1 | Out-Null }
    }
    if ([IO.File]::Exists((Get-ShortcutPath))) { [IO.File]::Delete((Get-ShortcutPath)) }
    if ($name -eq 'devdomain' -and (Test-OurCommand)) { [IO.File]::Delete((Get-CommandPath)) }
    if ([IO.Directory]::Exists($hostDir)) {
        try { [IO.Directory]::Delete($hostDir, $true) }
        catch { Stop-WithMessage "其他都移除了，只剩 $hostDir 刪不掉，可能還有 devdomain run 開著。關掉之後把整個資料夾刪掉就好。" }
    }
    "`n已經移除。最後刪掉這個資料夾就好：$root"
    '接過 AI 工具的話，也到那個工具移除 devdomain。Claude Code 執行：claude mcp remove --scope user devdomain'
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

function Get-PortOwner([int]$port) {
    $found = Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $found) { return $null }
    $process = Get-Process -Id $found.OwningProcess -ErrorAction SilentlyContinue
    if ($process) { return $process.ProcessName }
    return '別的程式'
}

# 一項一項檢查，有問題的說明怎麼修。DevDomain 起不來、打不開管理畫面時用
function Test-Everything {
    $script:wrong = 0
    function Good([string]$text) { "  正常    $text" }
    function Bad([string]$text, [string]$fix) { $script:wrong++; "  有問題  $text"; "          $fix" }
    if (-not (Test-Engine)) { return (Bad "$engine 沒有回應" (Get-EngineFix)) }
    Good "$engine 開著"
    if (-not (Test-Running)) {
        $state = "$(& $engine ps -a --filter "name=^$name`$" --format '{{.Status}}' 2>$null)"
        Bad 'DevDomain 沒有在跑' $(if ($state) { "container 停著（$state）。執行 devdomain up。" } else { '執行 devdomain up。' })
        foreach ($x in @(('DEVDOMAIN_HTTP_PORT', '80'), ('DEVDOMAIN_HTTPS_PORT', '443'), ('DEVDOMAIN_UI_PORT', '8900'), ('DEVDOMAIN_HOST_PORT', '8901'))) {
            $port = Get-Planned $x[0] $x[1]
            $owner = Get-PortOwner $port
            if ($owner) { Bad "$port 已經被 $owner 用掉" "關掉那個程式，或在 .env 把 $($x[0]) 換成別的，再執行 devdomain up。" }
        }
        return
    }
    Good 'DevDomain 在跑'
    if ("$(& $engine exec $name devdomain status 2>$null)" -match '沒有在執行') { Bad 'Caddy 沒有在執行' "執行 $engine logs $name 看原因。最近改過設定的話，執行 devdomain history 找到上一筆，再用 devdomain restore 還原。" }
    else { Good 'Caddy 在執行' }
    if (Test-CurrentTrusted) { Good '這台電腦信任憑證' } else { Bad '這台電腦還不信任憑證' '執行 devdomain trust。' }
    if (-not [IO.File]::Exists($hostExe)) { Bad '不會自動接上專案' '執行 devdomain up。' }
    else {
        $env:DEVDOMAIN_HOST_DIR = $hostDir
        & $hostExe server 2>&1 | Out-Null
        if ($LASTEXITCODE -ne 0) { Bad '認不到這台電腦上的開發 server' "背景程式沒有在跑，執行 devdomain up。原因可能在 $(Join-Path $hostDir 'devdomain-host.log')。" }
        elseif ((Get-Hash $hostExe) -ne "$(& $engine exec $name sha256sum /opt/devdomain/host/devdomain-host 2>$null)".Split(' ')[0]) { Bad '背景程式的版本不一樣' '執行 devdomain up，會換成同一版。' }
        else { Good '會自動接上專案' }
    }
    if ((Get-Setting 'DEVDOMAIN_MODE' 'ui') -eq 'ui') { "`n管理畫面在 $(Get-PageUrl)，「說明」頁有更多檢查。" }
}

function Remove-Trust {
    $own = Get-OwnThumbprint
    $alone = @(Get-OtherSets).Count -eq 0
    if (-not $own -and -not $alone) { return '這台電腦還有別套 DevDomain，又拿不到這一套的憑證，分不出是哪一張，所以先留著。移除最後一套時會一起清掉。' }
    # 每一套的憑證名稱都一樣。還有別套時只刪自己的，不然別套的網域會跳警告
    $prints = @(Get-TrustedRoots | Where-Object { $_.Thumbprint -eq $own -or ($alone -and $_.Subject -like 'CN=DevDomain Local CA*') } | ForEach-Object { $_.Thumbprint } | Select-Object -Unique)
    if ($prints.Count -eq 0) { return '這台電腦沒有信任 DevDomain 的憑證。' }
    'Windows 會問要不要刪除憑證，請按「是」。'
    foreach ($print in $prints) { certutil.exe -user -delstore Root $print | Out-Null }
    if (@($prints | Where-Object { Test-Trusted $_ }).Count -gt 0) { Stop-WithMessage '還有憑證沒移除，可能是按了「否」。' }
    '已移除。'
}

function Show-HostHelp {
    @'

在本機執行的指令：
  install               啟動、信任憑證，並在開始功能表放捷徑
  uninstall             全部移除，會先問一次
  doctor                檢查哪裡有問題，說明怎麼修
  up [--cmd] [--build]  啟動。加 --cmd 是 cmd 版，加 --build 重新建立 image
  down                  停止並移除 container，也停掉 devdomain-host。設定和憑證會留著
  open                  用瀏覽器打開管理畫面
  trust                 讓這台電腦信任 DevDomain 的憑證
  untrust               移除上面加的信任
'@
}

$code = 0
try {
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
        $holding = $true
        if (-not (Test-Engine)) { Stop-WithMessage (Get-EngineFix) }
        if (-not (Test-Running)) { Start-DevDomain @() }
        elseif ([IO.File]::Exists($hostExe)) { Start-HostProgram } # container 會自己恢復，背景程式不會
        Open-Page
    }
    elseif ($command -eq 'doctor') { Test-Everything; if ($script:wrong) { $code = 1 } }
    elseif ($command -eq 'trust') { Add-Trust }
    elseif ($command -in 'server', 'run') {
        if (-not [IO.File]::Exists($hostExe)) { Stop-WithMessage '還沒有 devdomain-host。先執行 devdomain up。' }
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
            "已匯出到 $file"
        }
    }
    elseif ($command -eq 'import' -and $rest.Count -gt 0 -and $rest[-1] -ne '--add') { # 檔案在這台電腦上，內容要送進 container
        if (-not (Test-Path $rest[-1])) { Stop-WithMessage "找不到 $($rest[-1])" }
        $options = @($rest | Select-Object -SkipLast 1)
        [IO.File]::ReadAllText((Resolve-Path $rest[-1]), $utf8) | & $engine exec -i $name devdomain import @options
        $code = $LASTEXITCODE
    }
    else {
        $flags = @('exec', '-i')
        if (-not [Console]::IsInputRedirected -and -not [Console]::IsOutputRedirected) { $flags += '-t' }
        & $engine @flags $name devdomain @native
        $code = $LASTEXITCODE
        if ($command -in 'help', '-h', '--help') {
            if ([IO.File]::Exists($hostExe)) { ''; & $hostExe help }
            Show-HostHelp
            $code = 0
        }
        elseif ($code -eq 125 -or $code -eq 126) { [Console]::Error.WriteLine('DevDomain 沒有在執行。先執行 devdomain up。') }
    }
}
finally {
    [Console]::OutputEncoding = $oldEncoding
}
exit $code
