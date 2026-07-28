param(
    [string]$Python = "",
    [string]$Go = "go",
    [string]$Dotnet = "dotnet",
    [switch]$SkipFrontendBuild
)

$ErrorActionPreference = "Stop"
$projectDir = $PSScriptRoot
$configFile = Join-Path $projectDir "config.yaml"
$envFile = Join-Path $projectDir ".env"
$frontendDir = Join-Path $projectDir "frontend"
$browserProject = Join-Path $projectDir "desktop\src\Audiobook.Browser\Audiobook.Browser.csproj"
$browserPublish = Join-Path $projectDir "desktop\artifacts\browser"

function Resolve-AudiobookCommand {
    param([string]$Command, [string]$Label)
    if (Test-Path -LiteralPath $Command -PathType Leaf) {
        return (Resolve-Path -LiteralPath $Command).Path
    }
    $resolved = Get-Command $Command -ErrorAction SilentlyContinue
    if ($resolved) { return $resolved.Source }
    throw "$Label 不可用：$Command"
}

function Write-Step {
    param([string]$Message)
    Write-Host "  ◆ " -NoNewline -ForegroundColor Cyan
    Write-Host $Message
}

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
    Write-Step ".env 已加载"
}

if (-not (Test-Path -LiteralPath $configFile) -and -not (Test-Path -LiteralPath $envFile)) {
    throw "缺少 config.yaml 或 .env，请先配置 Controller。"
}

# ── Read backend port ────────────────────────────────────────────────
function Read-AudiobookPort {
    param([string]$YamlPath, [string]$EnvPath)
    if (Test-Path -LiteralPath $EnvPath) {
        $portLine = Get-Content -LiteralPath $EnvPath | Where-Object { $_ -match '^AUDIOBOOK_PORT=' } | Select-Object -Last 1
        if ($portLine) { return [int](($portLine -split '=', 2)[1].Trim()) }
    }
    if (Test-Path -LiteralPath $YamlPath) {
        $inServer = $false
        foreach ($line in Get-Content -LiteralPath $YamlPath) {
            if ($line -match '^\s*server\s*:\s*$') { $inServer = $true; continue }
            if ($inServer -and $line -match '^\s*\w') { break }
            if ($inServer -and $line -match '^\s*port\s*:\s*(\d+)') { return [int]$Matches[1] }
        }
    }
    return 8787
}

# ── Port check ───────────────────────────────────────────────────────
$port = Read-AudiobookPort -YamlPath $configFile -EnvPath $envFile
$listener = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($listener) {
    try {
        $health = Invoke-RestMethod -Uri "http://127.0.0.1:$port/api/health" -TimeoutSec 3
        if ($health.status -in @("ok", "degraded", "starting")) {
            Write-Host "Audiobook Controller 已在运行（PID $($listener.OwningProcess)，端口 $port）。"
            exit 0
        }
    } catch { }
    throw "端口 $port 已被 PID $($listener.OwningProcess) 占用，但不是可用的 Audiobook Controller。"
}

$goPath = Resolve-AudiobookCommand -Command $Go -Label "Go"
if ($Python) {
    $env:AUDIOBOOK_INFERENCE_PYTHON = Resolve-AudiobookCommand -Command $Python -Label "Python"
} elseif (Test-Path -LiteralPath "C:\Program Files\Python311\python.exe") {
    # Keep the existing workstation setup working while remaining portable.
    $env:AUDIOBOOK_INFERENCE_PYTHON = "C:\Program Files\Python311\python.exe"
}

if (-not $SkipFrontendBuild) {
    $dotnetPath = Resolve-AudiobookCommand -Command $Dotnet -Label ".NET SDK"
    Write-Step "发布 Avalonia WASM 前端"
    & $dotnetPath publish $browserProject -c Release -o $browserPublish -p:SkipBundledBackendBuild=true
    if ($LASTEXITCODE -ne 0) { throw "Avalonia WASM 前端构建失败" }

    $frontendDist = Join-Path $frontendDir "dist"
    if (Test-Path -LiteralPath $frontendDist) {
        Remove-Item -LiteralPath $frontendDist -Recurse -Force
    }
    Copy-Item -LiteralPath (Join-Path $browserPublish "wwwroot") -Destination $frontendDist -Recurse
} else {
    Write-Step "已跳过前端构建（-SkipFrontendBuild）"
}

# ── Copy frontend dist into the embed directory ─────────────────────
# The Go binary uses go:embed to bake the frontend assets into the
# executable. We copy the freshly built frontend/dist into the
# webui package directory so `go build` picks it up.
$embedDist = Join-Path $projectDir "backend\internal\webui\dist"
$frontendDist = Join-Path $frontendDir "dist"
if (Test-Path -LiteralPath $frontendDist -PathType Container) {
    if (Test-Path -LiteralPath $embedDist) {
        Remove-Item -LiteralPath $embedDist -Recurse -Force
    }
    Copy-Item -LiteralPath $frontendDist -Destination $embedDist -Recurse
    Write-Step "前端产物已复制到 embed 目录"
}

# ── Launch the Go Controller ────────────────────────────────────────
# The Controller's in-process inference manager takes care of
# starting / supervising the local Python TTS & ASR model services
# (see backend/internal/inference). All we have to do here is build
# and start the Controller binary; lifecycle messages for the model
# services will appear in the Controller's own log.
$apiBinary = Join-Path $projectDir "backend\audiobook-api.exe"
$apiProc = $null
$scriptExitCode = 0

try {
    $env:CGO_ENABLED = "0"
    Write-Step "构建 Go Controller"
    & $goPath -C (Join-Path $projectDir "backend") build -o $apiBinary .
    if ($LASTEXITCODE -ne 0) { throw "Go Controller 编译失败" }

    Write-Host ""
    Write-Host "  AUDIOBOOK READY" -ForegroundColor Green
    Write-Host "  http://127.0.0.1:$port/" -ForegroundColor Cyan
    Write-Host "  Ctrl+C 可停止 Controller 及其本地推理服务" -ForegroundColor DarkGray
    Write-Host ""

    $apiProc = Start-Process -FilePath $apiBinary `
        -WorkingDirectory $projectDir `
        -NoNewWindow -PassThru

    # Poll the API process; Ctrl+C breaks out via PipelineStoppedException
    while (-not $apiProc.HasExited) {
        if ($apiProc.WaitForExit(250)) { break }
    }
    if ($apiProc.ExitCode -ne 0) {
        $scriptExitCode = $apiProc.ExitCode
        Write-Host "Controller 异常退出（code=$scriptExitCode）。" -ForegroundColor Red
    } else {
        Write-Host "Controller 已退出。" -ForegroundColor DarkGray
    }
}
catch [System.Management.Automation.PipelineStoppedException] {
    Write-Host "`n[Ctrl+C] 收到中断信号，正在停止 Controller..."
}
catch {
    $scriptExitCode = 1
    Write-Host "`n[错误] $($_.Exception.Message)" -ForegroundColor Red
}
finally {
    # Stop the Go API. The Go side has already SIGTERMed its
    # inference children in its own shutdown handler; killing the
    # Controller process here is a backstop for crashes.
    if ($apiProc -and -not $apiProc.HasExited) {
        Write-Host "正在停止 Controller (PID $($apiProc.Id))..."
        try {
            Stop-Process -Id $apiProc.Id -ErrorAction Stop
            if (-not $apiProc.WaitForExit(8000)) {
                Stop-Process -Id $apiProc.Id -Force -ErrorAction SilentlyContinue
                Write-Host "  - Controller 强制结束 (PID $($apiProc.Id))"
            } else {
                Write-Host "  - Controller 已停止 (PID $($apiProc.Id))"
            }
        } catch {
            Stop-Process -Id $apiProc.Id -Force -ErrorAction SilentlyContinue
            Write-Host "  - Controller 强制结束 (PID $($apiProc.Id))"
        }
    }
    Write-Host "所有进程已停止。"
}

exit $scriptExitCode
