param(
    [string]$Python = "C:\Program Files\Python312\python.exe",
    [string]$Go = "C:\Program Files\Go\bin\go.exe",
    [string]$Pnpm = "pnpm",
    [switch]$EnableAsrMedium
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

# ── Export config.yaml for Python drivers ───────────────────────────
# The Go Controller reads YAML directly. Drivers use AUDIOBOOK_* environment
# variables, so mirror the simple section/key YAML shape used by this project.
function Export-AudiobookYamlEnvironment {
    param([string]$YamlPath)
    if (-not (Test-Path -LiteralPath $YamlPath)) { return }

    $section = $null
    foreach ($rawLine in Get-Content -LiteralPath $YamlPath) {
        if ($rawLine -match '^\s*(?:#.*)?$') { continue }
        if ($rawLine -match '^([A-Za-z_][A-Za-z0-9_]*)\s*:\s*$') {
            $section = $Matches[1]
            continue
        }
        if ($section -and $rawLine -match '^\s+([A-Za-z_][A-Za-z0-9_]*)\s*:\s*(.*?)\s*$') {
            $key = $Matches[1]
            $value = $Matches[2] -replace '\s+#.*$', ''
            $value = $value.Trim().Trim('"').Trim("'")
            # Python's Settings model is flat. server/task keys lose their
            # YAML section prefix; tts/asr keys retain it.
            if ($section -in @("server", "task")) {
                $envName = "AUDIOBOOK_$key".ToUpperInvariant()
            } else {
                $envName = "AUDIOBOOK_$($section)_$key".ToUpperInvariant()
            }
            if (-not [Environment]::GetEnvironmentVariable($envName, "Process")) {
                [Environment]::SetEnvironmentVariable($envName, $value, "Process")
            }
        }
    }
    Write-Host "config.yaml 已导出为 Driver 环境变量 ($YamlPath)"
}

Export-AudiobookYamlEnvironment -YamlPath $configFile

# ── Read backend port ────────────────────────────────────────────────
function Read-AudiobookPort {
    param([string]$YamlPath, [string]$EnvPath)
    if ($env:AUDIOBOOK_PORT) { return [int]$env:AUDIOBOOK_PORT }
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

# ── Controller readiness ────────────────────────────────────────────
function Wait-ControllerReady {
    param($Proc, [int]$Port, [int]$TimeoutSeconds = 30)
    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    while ([DateTime]::UtcNow -lt $deadline) {
        if ($Proc.HasExited) {
            throw "Controller 启动失败，退出码 $($Proc.ExitCode)"
        }
        try {
            $health = Invoke-RestMethod -Uri "http://127.0.0.1:$Port/api/health" -TimeoutSec 2
            if ($health.status -in @("ok", "degraded")) { return }
        } catch { }
        Start-Sleep -Milliseconds 300
    }
    throw "Controller 在 $TimeoutSeconds 秒内未就绪（端口 $Port）"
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
# ASR Medium is intentionally opt-in: it is only needed for difficult
# validation tasks and has a much larger memory footprint.
$driverKinds = @("tts", "asr_small", "assembler")
if ($EnableAsrMedium) { $driverKinds += "asr_medium" }
$drivers = @()
$apiBinary = Join-Path $projectDir "backend\audiobook-api.exe"
$apiProc = $null
$viteProc = $null

try {
    # 1. Build Go backend
    & $Go -C (Join-Path $projectDir "backend") build -o $apiBinary .
    if ($LASTEXITCODE -ne 0) { throw "Go Controller 编译失败" }

    # 2. Start the Controller first; drivers depend on its internal HTTP API.
    $apiProc = Start-Process -FilePath $apiBinary `
        -WorkingDirectory $projectDir `
        -NoNewWindow -PassThru
    Wait-ControllerReady -Proc $apiProc -Port $port
    Write-Host "Controller 已就绪，PID $($apiProc.Id)，端口 $port"

    if (-not $env:AUDIOBOOK_CONTROLLER_URL) {
        $env:AUDIOBOOK_CONTROLLER_URL = "http://127.0.0.1:$port/"
    }

    # 3. Start essential Python drivers.
    foreach ($kind in $driverKinds) {
        $proc = Start-Process -FilePath $Python `
            -ArgumentList "-m", "audiobook.drivers", $kind `
            -WorkingDirectory $projectDir `
            -WindowStyle Hidden -PassThru
        $drivers += [pscustomobject]@{ Kind = $kind; Proc = $proc }
        Write-Host "Driver $kind 已启动，PID $($proc.Id)"
    }

    $driverSummary = $driverKinds -join " / "
    Write-Host "必要 Driver 已就绪：$driverSummary"
    if (-not $EnableAsrMedium) {
        Write-Host "ASR Medium 未启动；需要复检时使用 -EnableAsrMedium。"
    }

    # 4. Start Vite dev server (frontend).
    Write-Host "正在启动 Vite 开发服务器..."
    $viteProc = Start-Process -FilePath cmd.exe `
        -ArgumentList "/c", "`"$pnpmPath`" -C `"$frontendDir`" run dev" `
        -PassThru

    Write-Host "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    Write-Host "  后端 API ：http://127.0.0.1:$port/"
    Write-Host "  前端界面：http://127.0.0.1:5173/"
    Write-Host "  按 Ctrl+C 停止所有服务"
    Write-Host "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"

    # Supervise every essential child. Losing any one of them makes the local
    # stack incomplete, so stop the remaining children and report the failure.
    while ($true) {
        if ($apiProc.HasExited) {
            throw "Controller 已退出，退出码 $($apiProc.ExitCode)"
        }
        foreach ($entry in $drivers) {
            if ($entry.Proc.HasExited) {
                throw "Driver $($entry.Kind) 已退出，退出码 $($entry.Proc.ExitCode)"
            }
        }
        if ($viteProc.HasExited) {
            throw "Vite 已退出，退出码 $($viteProc.ExitCode)"
        }
        Start-Sleep -Milliseconds 250
    }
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
    # Stop Python drivers while the Controller is still available for their
    # final task/heartbeat requests.
    if ($drivers.Count -gt 0) {
        Write-Host "正在停止所有 Driver..."
        foreach ($entry in $drivers) {
            Stop-Child -Proc $entry.Proc -Name "Driver $($entry.Kind)"
        }
    }
    # Stop Go API after all drivers are down.
    if ($apiProc -and -not $apiProc.HasExited) {
        Write-Host "正在停止 Controller (PID $($apiProc.Id))..."
        Stop-Child -Proc $apiProc -Name "Controller" -GraceMs 8000
    }
    Write-Host "所有进程已停止。"
}
