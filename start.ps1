param(
    [string]$Python = "C:\Program Files\Python311\python.exe",
    [string]$Go = "C:\Program Files\Go\bin\go.exe"
)

$ErrorActionPreference = "Stop"
$projectDir = $PSScriptRoot
$configFile = Join-Path $projectDir "config.yaml"
$envFile = Join-Path $projectDir ".env"

if (-not (Test-Path -LiteralPath $Python)) {
    throw "Python 不存在：$Python"
}
if (-not (Test-Path -LiteralPath $Go)) {
    throw "Go 不存在：$Go"
}

# Load .env into process environment so Viper (Go) and Python drivers
# both see AUDIOBOOK_* overrides.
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

# We now prefer config.yaml (the new Go-friendly config) but still
# accept .env so the Python driver and HF_* settings keep working
# unchanged. The Controller's own port is read from whichever file is
# present.
if (-not (Test-Path -LiteralPath $configFile) -and -not (Test-Path -LiteralPath $envFile)) {
    throw "缺少 config.yaml 或 .env，请先配置 Controller。"
}

$env:PYTHONPATH = Join-Path $projectDir "worker\src"

# Reading the port: we first look in config.yaml's server.port key,
# then fall back to AUDIOBOOK_PORT= in .env. The parser is
# intentionally tiny — it only needs to find a single scalar.
function Read-AudiobookPort {
    param(
        [string]$YamlPath,
        [string]$EnvPath
    )
    if (Test-Path -LiteralPath $YamlPath) {
        $inServer = $false
        foreach ($line in Get-Content -LiteralPath $YamlPath) {
            if ($line -match '^\s*server\s*:\s*$') { $inServer = $true; continue }
            if ($inServer -and $line -match '^\s*\w') { break }
            if ($inServer -and $line -match '^\s*port\s*:\s*(\d+)') {
                return [int]$Matches[1]
            }
        }
    }
    if (Test-Path -LiteralPath $EnvPath) {
        $portLine = Get-Content -LiteralPath $EnvPath | Where-Object { $_ -match '^AUDIOBOOK_PORT=' } | Select-Object -Last 1
        if ($portLine) {
            return [int](($portLine -split '=', 2)[1].Trim())
        }
    }
    return 8787
}

# Polite single-process stop. On Windows, Stop-Process without
# -Force sends a WM_CLOSE / CTRL_BREAK_EVENT that Python's signal
# handlers can intercept; only after a short grace period do we
# fall back to TerminateProcess.
function Stop-Child {
    param($Proc, [string]$Name, [int]$GraceMs = 3000)
    if ($null -eq $Proc -or $Proc.HasExited) { return }
    try {
        Stop-Process -Id $Proc.Id -ErrorAction Stop
        if (-not $Proc.WaitForExit($GraceMs)) {
            Stop-Process -Id $Proc.Id -Force -ErrorAction SilentlyContinue
            Write-Host "  - $name 强制结束 (PID $($Proc.Id))"
        }
        else {
            Write-Host "  - $name 已停止 (PID $($Proc.Id))"
        }
    }
    catch {
        Stop-Process -Id $Proc.Id -Force -ErrorAction SilentlyContinue
        Write-Host "  - $name 强制结束 (PID $($Proc.Id))"
    }
}

$port = Read-AudiobookPort -YamlPath $configFile -EnvPath $envFile
$listener = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($listener) {
    try {
        $health = Invoke-RestMethod -Uri "http://127.0.0.1:$port/api/health" -TimeoutSec 3
        if ($health.status -in @("ok", "degraded")) {
            Write-Host "Audiobook Controller 已在运行（PID $($listener.OwningProcess)，端口 $port）。"
            exit 0
        }
    }
    catch {
        # A non-Audiobook process may own the configured port; report it below.
    }
    throw "端口 $port 已被 PID $($listener.OwningProcess) 占用，但不是可用的 Audiobook Controller。"
}

$driverKinds = @("tts", "asr_small", "asr_medium", "assembler")
$drivers = @()
$apiBinary = Join-Path $projectDir "backend\audiobook-api.exe"
$apiProc = $null
$apiExitedCleanly = $false

try {
    & $Go -C (Join-Path $projectDir "backend") build -o $apiBinary .
    if ($LASTEXITCODE -ne 0) { throw "Go Controller 编译失败" }

    foreach ($kind in $driverKinds) {
        $proc = Start-Process -FilePath $Python `
            -ArgumentList "-m", "audiobook.drivers", $kind `
            -WorkingDirectory $projectDir `
            -WindowStyle Hidden -PassThru
        $drivers += [pscustomobject]@{ Kind = $kind; Proc = $proc }
        Write-Host "Driver $kind 已启动，PID $($proc.Id)"
    }

    Write-Host "Controller 即将启动，所有 4 个 Driver 已就绪：tts / asr_small / asr_medium / assembler"
    Write-Host "服务地址：http://127.0.0.1:$port/"
    Write-Host "按 Ctrl+C 停止 Controller 和所有 Driver。"

    # The previous version used `& $apiBinary`, which buried the
    # user's Ctrl+C inside the Go process. Now we own the lifecycle
    # from PowerShell: the API runs in the same console, and we
    # poll WaitForExit() so Ctrl+C reaches us first. PowerShell
    # raises a PipelineStoppedException on Ctrl+C, which the
    # surrounding `catch` turns into an orderly teardown.
    $apiProc = Start-Process -FilePath $apiBinary `
        -WorkingDirectory $projectDir `
        -NoNewWindow -PassThru

    while (-not $apiProc.HasExited) {
        if ($apiProc.WaitForExit(250)) {
            $apiExitedCleanly = $true
            break
        }
    }
    if ($apiExitedCleanly) {
        Write-Host "Controller 已自行退出。"
    }
}
catch [System.Management.Automation.PipelineStoppedException] {
    Write-Host "`n[Ctrl+C] 收到中断信号，正在停止服务..."
}
catch {
    Write-Host "`n[错误] $($_.Exception.Message)"
}
finally {
    if ($apiProc -and -not $apiProc.HasExited) {
        Write-Host "正在停止 Controller (PID $($apiProc.Id))..."
        Stop-Child -Proc $apiProc -Name "Controller" -GraceMs 8000
    }
    if ($drivers.Count -gt 0) {
        Write-Host "正在停止所有 Driver..."
        foreach ($entry in $drivers) {
            Stop-Child -Proc $entry.Proc -Name "Driver $($entry.Kind)"
        }
    }
    Write-Host "所有进程已停止。"
}
