param(
    [string]$Python = "C:\Program Files\Python311\python.exe",
    [string]$Go = "C:\Program Files\Go\bin\go.exe",
    [string]$Pnpm = "pnpm"
)

$ErrorActionPreference = "Stop"
$projectDir = $PSScriptRoot
$configFile = Join-Path $projectDir "config.yaml"
$envFile = Join-Path $projectDir ".env"
$frontendDir = Join-Path $projectDir "frontend"

# ── Prerequisite checks ──────────────────────────────────────────────
if (-not (Test-Path -LiteralPath $Python))   { throw "Python 不存在：$Python" }
if (-not (Test-Path -LiteralPath $Go))        { throw "Go 不存在：$Go" }
# Resolve pnpm to its real .cmd path so Start-Process can execute it
$pnpmPath = (Get-Command $Pnpm -ErrorAction SilentlyContinue).Source
if (-not $pnpmPath) { throw "pnpm 不可用：$Pnpm" }

# ── Load .env ────────────────────────────────────────────────────────
if (Test-Path -LiteralPath $envFile) {
    foreach ($line in Get-Content -LiteralPath $envFile) {
        $line = $line.Trim()
        if ($line -and $line -notmatch '^\s*#') {
            $parts = $line -split '=', 2
            if ($parts.Count -eq 2) {
                $key = $parts[0].Trim()
                $val = $parts[1].Trim()
                [Environment]::SetEnvironmentVariable($key, $val)
            }
        }
    }
    Write-Host ".env 已加载 ($envFile)"
}

if (-not (Test-Path -LiteralPath $configFile) -and -not (Test-Path -LiteralPath $envFile)) {
    throw "缺少 config.yaml 或 .env，请先配置 Controller。"
}

$env:PYTHONPATH = Join-Path $projectDir "worker\src"

# ── Read backend port ────────────────────────────────────────────────
function Read-AudiobookPort {
    param([string]$YamlPath, [string]$EnvPath)
    if (Test-Path -LiteralPath $YamlPath) {
        $inServer = $false
        foreach ($line in Get-Content -LiteralPath $YamlPath) {
            if ($line -match '^\s*server\s*:\s*$') { $inServer = $true; continue }
            if ($inServer -and $line -match '^\s*\w') { break }
            if ($inServer -and $line -match '^\s*port\s*:\s*(\d+)') { return [int]$Matches[1] }
        }
    }
    if (Test-Path -LiteralPath $EnvPath) {
        $portLine = Get-Content -LiteralPath $EnvPath | Where-Object { $_ -match '^AUDIOBOOK_PORT=' } | Select-Object -Last 1
        if ($portLine) { return [int](($portLine -split '=', 2)[1].Trim()) }
    }
    return 8787
}

# ── Polite process stop ──────────────────────────────────────────────
function Stop-Child {
    param($Proc, [string]$Name, [int]$GraceMs = 3000)
    if ($null -eq $Proc -or $Proc.HasExited) { return }
    try {
        Stop-Process -Id $Proc.Id -ErrorAction Stop
        if (-not $Proc.WaitForExit($GraceMs)) {
            Stop-Process -Id $Proc.Id -Force -ErrorAction SilentlyContinue
            Write-Host "  - $Name 强制结束 (PID $($Proc.Id))"
        } else {
            Write-Host "  - $Name 已停止 (PID $($Proc.Id))"
        }
    } catch {
        Stop-Process -Id $Proc.Id -Force -ErrorAction SilentlyContinue
        Write-Host "  - $Name 强制结束 (PID $($Proc.Id))"
    }
}

# ── Port check ───────────────────────────────────────────────────────
$port = Read-AudiobookPort -YamlPath $configFile -EnvPath $envFile
$listener = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($listener) {
    try {
        $health = Invoke-RestMethod -Uri "http://127.0.0.1:$port/api/health" -TimeoutSec 3
        if ($health.status -in @("ok", "degraded")) {
            Write-Host "Audiobook Controller 已在运行（PID $($listener.OwningProcess)，端口 $port）。"
            exit 0
        }
    } catch { }
    throw "端口 $port 已被 PID $($listener.OwningProcess) 占用，但不是可用的 Audiobook Controller。"
}

# ── Install frontend dependencies (if needed) ────────────────────────
$nodeModules = Join-Path $frontendDir "node_modules"
$viteBin = Join-Path $nodeModules ".bin\vite.cmd"
if (-not (Test-Path -LiteralPath $viteBin)) {
    Write-Host "正在安装前端依赖..."
    & cmd /c "$pnpmPath -C `"$frontendDir`" install --frozen-lockfile"
    if ($LASTEXITCODE -ne 0) { throw "前端依赖安装失败" }
}

# ── Launch everything ────────────────────────────────────────────────
$driverKinds = @("tts", "asr_small", "asr_medium", "assembler")
$drivers = @()
$apiBinary = Join-Path $projectDir "backend\audiobook-api.exe"
$apiProc = $null
$viteProc = $null

try {
    # 1. Build Go backend
    & $Go -C (Join-Path $projectDir "backend") build -o $apiBinary .
    if ($LASTEXITCODE -ne 0) { throw "Go Controller 编译失败" }

    # 2. Start Python drivers
    foreach ($kind in $driverKinds) {
        $proc = Start-Process -FilePath $Python `
            -ArgumentList "-m", "audiobook.drivers", $kind `
            -WorkingDirectory $projectDir `
            -WindowStyle Hidden -PassThru
        $drivers += [pscustomobject]@{ Kind = $kind; Proc = $proc }
        Write-Host "Driver $kind 已启动，PID $($proc.Id)"
    }

    # 3. Start Go API server
    Write-Host "Controller 即将启动，所有 4 个 Driver 已就绪：tts / asr_small / asr_medium / assembler"
    $apiProc = Start-Process -FilePath $apiBinary `
        -WorkingDirectory $projectDir `
        -NoNewWindow -PassThru

    # 4. Start Vite dev server (frontend)
    Write-Host "正在启动 Vite 开发服务器..."
    $viteProc = Start-Process -FilePath cmd.exe `
        -ArgumentList "/c", "`"$pnpmPath`" -C `"$frontendDir`" run dev" `
        -PassThru

    Write-Host "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    Write-Host "  后端 API ：http://127.0.0.1:$port/"
    Write-Host "  前端界面：http://127.0.0.1:5173/"
    Write-Host "  按 Ctrl+C 停止所有服务"
    Write-Host "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"

    # Poll the API process; Ctrl+C breaks out via PipelineStoppedException
    while (-not $apiProc.HasExited) {
        if ($apiProc.WaitForExit(250)) { break }
    }
    Write-Host "Controller 已自行退出。"
}
catch [System.Management.Automation.PipelineStoppedException] {
    Write-Host "`n[Ctrl+C] 收到中断信号，正在停止所有服务..."
}
catch {
    Write-Host "`n[错误] $($_.Exception.Message)"
}
finally {
    # Stop Vite first (no graceful needed)
    if ($viteProc -and -not $viteProc.HasExited) {
        Write-Host "正在停止 Vite 开发服务器 (PID $($viteProc.Id))..."
        Stop-Child -Proc $viteProc -Name "Vite" -GraceMs 2000
    }
    # Stop Go API
    if ($apiProc -and -not $apiProc.HasExited) {
        Write-Host "正在停止 Controller (PID $($apiProc.Id))..."
        Stop-Child -Proc $apiProc -Name "Controller" -GraceMs 8000
    }
    # Stop Python drivers
    if ($drivers.Count -gt 0) {
        Write-Host "正在停止所有 Driver..."
        foreach ($entry in $drivers) {
            Stop-Child -Proc $entry.Proc -Name "Driver $($entry.Kind)"
        }
    }
    Write-Host "所有进程已停止。"
}
