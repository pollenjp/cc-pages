# Release に載せる zip を、Windows で入れて動かして確かめる。release.yml の smoke の job から呼ぶ。
#
#   pwsh .github/scripts/windows-smoke.ps1 -Zip dist/cc-pages-windows-amd64.zip -Version v0.1.0
#
# 確かめること:
#   - <zip>.sha256 が `<sha256 の 16 進>  <zip の名前>` の 1 行で、値が zip と合う
#   - zip の中は cc-pages.exe だけ (直下)
#   - cc-pages.exe --version と version が "cc-pages <Version>" の 1 行を出す
#   - ホームの .config\cc-pages\config.toml の addr で serve が待ち受け、既定のデータ root
#     (ホームの .local\share\cc-pages) に new が作ったページ・status・link が会話のページに出る
#
# ホーム (USERPROFILE。Linux・macOS では HOME) は空の一時ディレクトリに向け、runner のホームを
# 使わない。手元の Linux の pwsh でも、Linux の build を cc-pages.exe の名前で zip にすれば流せる。
param(
    [Parameter(Mandatory)] [string] $Zip,
    [Parameter(Mandatory)] [string] $Version,
    [int] $Port = 7788
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

# 待ち受けまでと、知らせを受けた serve がページを出すまでを待つ上限 (秒)
$WaitSeconds = 15

function Fail([string] $Message) {
    throw $Message
}

# Invoke-Exe は cc-pages.exe を打ち、終了コードが 0 でなければ落とす。stdout を返す。
function Invoke-Exe([string[]] $Arguments) {
    $out = & $script:Exe @Arguments
    if ($LASTEXITCODE -ne 0) {
        Fail "cc-pages $($Arguments -join ' ') が終了コード $LASTEXITCODE で終わった"
    }
    return $out
}

# Wait-Page は url が 200 で、本文に want を含むまで待つ。待ちきれなければ $false。
function Wait-Page([string] $Url, [string] $Want) {
    $deadline = (Get-Date).AddSeconds($WaitSeconds)
    while ((Get-Date) -lt $deadline) {
        try {
            $res = Invoke-WebRequest -Uri $Url -UseBasicParsing -TimeoutSec 5
            if ($res.StatusCode -eq 200 -and $res.Content.Contains($Want)) {
                return $true
            }
        } catch {
            # 立ち上がる前・索引に載る前は 404 や接続の失敗になる
        }
        Start-Sleep -Milliseconds 300
    }
    return $false
}

# Local は cc-pages が出す URL (http://localhost:<port>/...) を 127.0.0.1 に向け直す。
# serve は 127.0.0.1 だけで待ち受ける。localhost が ::1 を先に引くと、繋がらないと分かるまで
# Windows では待たされるので、確かめる側は直に打つ。
function Local([string] $Url) {
    return $Url -replace '^http://localhost:', 'http://127.0.0.1:'
}

try {
    $zipPath = (Resolve-Path -LiteralPath $Zip).Path
    $name = Split-Path -Leaf $zipPath

    # 1. .sha256 の形と値
    $sha = [System.IO.File]::ReadAllText("$zipPath.sha256")
    $m = [regex]::Match($sha, '^([0-9a-f]{64})  (\S+)\n\z')
    if (-not $m.Success) {
        Fail "$name.sha256 が「<sha256 の 16 進>  <zip の名前>」の 1 行でない: '$sha'"
    }
    if ($m.Groups[2].Value -cne $name) {
        Fail "$name.sha256 の名前が $name でない: $($m.Groups[2].Value)"
    }
    $got = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($got -ne $m.Groups[1].Value) {
        Fail "$name の SHA-256 が .sha256 と合わない: $got"
    }

    # 2. zip の中は cc-pages.exe だけ
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($zipPath)
    try {
        $entries = @($archive.Entries | ForEach-Object { $_.FullName })
    } finally {
        $archive.Dispose()
    }
    if ($entries.Count -ne 1 -or $entries[0] -cne 'cc-pages.exe') {
        Fail "$name の中が cc-pages.exe だけでない: $($entries -join ', ')"
    }

    # 3. 展開して版を見る
    $tmp = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { [System.IO.Path]::GetTempPath() }
    $work = Join-Path $tmp ("cc-pages-smoke-" + [guid]::NewGuid().ToString('N'))
    $bin = Join-Path $work 'bin'
    Expand-Archive -LiteralPath $zipPath -DestinationPath $bin
    $script:Exe = Join-Path $bin 'cc-pages.exe'
    if ($IsLinux -or $IsMacOS) {
        chmod +x $script:Exe  # 手元で試すとき。Expand-Archive は実行の権限を戻さない
    }
    foreach ($arg in '--version', 'version') {
        $out = @(Invoke-Exe @($arg))
        if ($out.Count -ne 1 -or $out[0] -cne "cc-pages $Version") {
            Fail "cc-pages $arg = '$($out -join ' | ')', want 'cc-pages $Version'"
        }
    }

    # 4. config.toml の port で serve を起こし、new・status・link を打つ
    $fakeHome = Join-Path $work 'home'
    $configDir = [System.IO.Path]::Combine($fakeHome, '.config', 'cc-pages')
    New-Item -ItemType Directory -Force -Path $configDir | Out-Null
    Set-Content -LiteralPath (Join-Path $configDir 'config.toml') -Value "addr = `"127.0.0.1:$Port`"" -Encoding utf8
    $env:USERPROFILE = $fakeHome
    $env:HOME = $fakeHome
    foreach ($v in 'CC_PAGES_ADDR', 'CC_PAGES_ROOT') {
        Remove-Item "Env:$v" -ErrorAction SilentlyContinue
    }

    $stdoutLog = Join-Path $work 'serve.out.log'
    $stderrLog = Join-Path $work 'serve.err.log'
    $serve = Start-Process -FilePath $script:Exe -ArgumentList 'serve' -NoNewWindow -PassThru `
        -RedirectStandardOutput $stdoutLog -RedirectStandardError $stderrLog
    try {
        $base = "http://127.0.0.1:$Port"
        if (-not (Wait-Page "$base/" 'cc-pages')) {
            Fail "serve が config.toml の addr ($base) で待ち受けない"
        }

        $session = 'smoke-0001'
        $page = (Invoke-Exe @('new', '--session', $session, '--title', 'smoke page', '--summary', 'smoke')) | ConvertFrom-Json
        $sessions = [System.IO.Path]::Combine($fakeHome, '.local', 'share', 'cc-pages', 'sessions')
        if (-not $page.dir.StartsWith($sessions + [System.IO.Path]::DirectorySeparatorChar, [System.StringComparison]::OrdinalIgnoreCase)) {
            Fail "new のページが既定のデータ root ($sessions) の下に無い: $($page.dir)"
        }
        Set-Content -LiteralPath (Join-Path $page.dir 'index.html') -Value '<p>smoke-body-0001</p>' -Encoding utf8
        if (-not (Wait-Page (Local $page.url) 'smoke-body-0001')) {
            Fail "new で作ったページが出ない (serve に知らせが届いていない): $($page.url)"
        }

        $status = (Invoke-Exe @('status', '--session', $session, '--now', 'smoke-now-0001', '--next', 'smoke-next-0001')) | ConvertFrom-Json
        if (-not (Wait-Page (Local $status.url) 'smoke-now-0001')) {
            Fail "status が会話のページに出ない: $($status.url)"
        }

        $link = (Invoke-Exe @('link', '--session', $session, '--url', 'https://example.com/smoke-link-0001', '--label', 'smoke-link-0001')) | ConvertFrom-Json
        if (-not (Wait-Page (Local $link.url) 'smoke-link-0001')) {
            Fail "link が会話のページに出ない: $($link.url)"
        }

        if (-not (Wait-Page "$base/s/$session/" 'smoke-link-0001')) {
            Fail "/s/$session/ が会話のページに送らない"
        }
    } catch {
        Write-Host '--- serve の stderr ---'
        Get-Content -LiteralPath $stderrLog -ErrorAction SilentlyContinue | Write-Host
        throw
    } finally {
        Stop-Process -Id $serve.Id -Force -ErrorAction SilentlyContinue
        $serve.WaitForExit(5000) | Out-Null
    }

    Write-Host "ok: $name ($Version)"
} catch {
    Write-Host "::error::$($_.Exception.Message)"
    exit 1
}
