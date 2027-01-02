# Downloads DevDomain and installs it. Run one of these in PowerShell:
#
#   irm https://github.com/Mukula1221/DevDomain/releases/latest/download/install.ps1 | iex
#   irm http://127.0.0.1:8900/connect.ps1 | iex      (when it already runs in a container)
#
# The second one installs the version that is running and keeps its settings.
# Set $env:DEVDOMAIN_FOLDER first to install somewhere else.
#
# Keep this file in plain ASCII without a BOM. Windows PowerShell misreads anything else
# when the text comes straight from the web. DevDomain itself speaks your language once it runs.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # the progress bar makes downloads many times slower
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    $version = '' # filled in when the running DevDomain hands out this script
    $base = if ($env:DEVDOMAIN_RELEASES) { $env:DEVDOMAIN_RELEASES.TrimEnd('/') } else { 'https://github.com/Mukula1221/DevDomain/releases' }
    $folder = if ($env:DEVDOMAIN_FOLDER) { $env:DEVDOMAIN_FOLDER } else { Join-Path $env:LOCALAPPDATA 'Programs\DevDomain' }

    if (-not (Get-Command docker, podman -ErrorAction SilentlyContinue)) { throw 'DevDomain needs Docker or Podman. Install one of them, then run this again.' }

    $from = if ($version) { "$base/download/v$version" } else { "$base/latest/download" }
    $work = Join-Path ([IO.Path]::GetTempPath()) ('devdomain-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory $work | Out-Null
    try {
        Invoke-WebRequest -UseBasicParsing "$from/devdomain.json" -OutFile "$work\devdomain.json"
        $release = [IO.File]::ReadAllText("$work\devdomain.json") | ConvertFrom-Json
        if ($release.version -notmatch '^\d+\.\d+\.\d+$' -or $release.zip.name -notmatch '^[\w.-]+$') { throw 'The release description does not make sense.' }
        Write-Host "Downloading DevDomain $($release.version)"
        Invoke-WebRequest -UseBasicParsing "$base/download/v$($release.version)/$($release.zip.name)" -OutFile "$work\new.zip"
        $stream = [IO.File]::OpenRead("$work\new.zip")
        try { $hash = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($stream)).Replace('-', '') } finally { $stream.Close() }
        if ($hash -ne $release.zip.sha256) { throw 'The downloaded file does not match its checksum.' }
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [IO.Compression.ZipFile]::ExtractToDirectory("$work\new.zip", "$work\files")
        $new = (Get-ChildItem "$work\files" -Directory | Select-Object -First 1).FullName

        # host, .env and your own files in sites are not part of a release, so they stay as they are
        Write-Host "Installing to $folder"
        New-Item -ItemType Directory -Force $folder | Out-Null
        Copy-Item "$new\*" $folder -Recurse -Force
    }
    finally { Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue }
    & (Join-Path $folder 'devdomain.cmd') install
}
