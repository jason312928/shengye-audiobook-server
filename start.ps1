param(
    [string]$Python = "C:\Program Files\Python311\python.exe",
    [string]$Go = "C:\Program Files\Go\bin\go.exe"
)

$ErrorActionPreference = "Stop"
$projectDir = $PSScriptRoot
$envFile = Join-Path $projectDir ".env"

if (-not (Test-Path -LiteralPath $Python)) {
    throw "Python 不存在：$Python"
}
if (-not (Test-Path -LiteralPath $Go)) {
    throw "Go 不存在：$Go"
}
if (-not (Test-Path -LiteralPath $envFile)) {
    throw "缺少 .env，请先配置 Controller 和数据目录。"
}

$env:PYTHONPATH = Join-Path $projectDir "worker\src"
$portLine = Get-Content -LiteralPath $envFile | Where-Object { $_ -match '^AUDIOBOOK_PORT=' } | Select-Object -Last 1
$port = if ($portLine) { [int](($portLine -split '=', 2)[1].Trim()) } else { 8787 }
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

try {
    & $Go -C (Join-Path $projectDir "backend") build -o $apiBinary ./cmd/audiobook-api
    if ($LASTEXITCODE -ne 0) { throw "Go Controller 编译失败" }

    foreach ($kind in $driverKinds) {
        $proc = Start-Process -FilePath $Python `
            -ArgumentList "-m", "audiobook.drivers", $kind `
            -WorkingDirectory $projectDir `
            -WindowStyle Hidden -PassThru
        $drivers += $proc
        Write-Host "Driver $kind 已启动，PID $($proc.Id)"
    }

    Write-Host "Controller 即将启动，所有 4 个 Driver 已就绪：tts / asr_small / asr_medium / assembler"
    Write-Host "服务地址：http://127.0.0.1:$port/"
    Write-Host "按 Ctrl+C 停止 Controller 和所有 Driver。"

    & $apiBinary
}
finally {
    foreach ($proc in $drivers) {
        if ($null -ne $proc -and -not $proc.HasExited) {
            Stop-Process -Id $proc.Id -Force
        }
    }
    Write-Host "Driver 进程已停止。"
}
