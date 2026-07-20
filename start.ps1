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
$modelsDir = Join-Path $projectDir "inference"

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

# ── Read a YAML scalar value under a top-level section ──────────────
function Read-YamlValue {
    param([string]$YamlPath, [string]$Section, [string]$Key)
    if (-not (Test-Path -LiteralPath $YamlPath)) { return $null }
    $inSection = $false
    foreach ($line in Get-Content -LiteralPath $YamlPath) {
        if ($line -match "^\s*${Section}\s*:\s*$") { $inSection = $true; continue }
        if ($inSection -and $line -match '^\s*\w') { return $null }
        if ($inSection -and $line -match "^\s*${Key}\s*:\s*(.+?)\s*$") {
            return $Matches[1].Trim().Trim('"').Trim("'")
        }
    }
    return $null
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

# ── Resolve TTS / ASR dispatch mode from config ──────────────────────
$ttsBackend = Read-YamlValue -YamlPath $configFile -Section "tts" -Key "backend"
if (-not $ttsBackend) {
    $ttsBackend = if ($env:AUDIOBOOK_TTS_BACKEND) { $env:AUDIOBOOK_TTS_BACKEND } else { "local" }
}
$asrEnabledRaw = Read-YamlValue -YamlPath $configFile -Section "asr" -Key "enabled"
$asrEnabled = if ($null -eq $asrEnabledRaw) { $true } else { $asrEnabledRaw -eq "true" }

$needLocalTts = $ttsBackend -in @("local", "auto")
$needOnlineTts = $ttsBackend -in @("online", "auto")
$needLocalAsr = $asrEnabled

# ── Launch everything ────────────────────────────────────────────────
$apiBinary = Join-Path $projectDir "backend\audiobook-api.exe"
$apiProc = $null
$modelProcs = @()
$modelUrls = @{}
$viteProc = $null

try {
    # 1. Build Go backend
    & $Go -C (Join-Path $projectDir "backend") build -o $apiBinary .
    if ($LASTEXITCODE -ne 0) { throw "Go Controller 编译失败" }

    # 2. Start the Python model servers. They run as long as the
    # Controller and are reused across the lifetime of a job.
    if ($needLocalTts -or $needLocalAsr) {
        $env:PYTHONPATH = Join-Path $modelsDir "src"
    }
    if ($needLocalTts) {
        Write-Host "正在启动 TTS 模型服务（Qwen3-TTS）..."
        $ttsProc = Start-Process -FilePath $Python `
            -ArgumentList "-m", "audiobook_inference", "tts" `
            -WorkingDirectory $projectDir `
            -WindowStyle Hidden -PassThru
        $modelProcs += [pscustomobject]@{ Name = "TTS 模型服务"; Proc = $ttsProc }
        $modelUrls["tts"] = "http://{0}:{1}/" -f $env:AUDIOBOOK_TTS_HOST, $env:AUDIOBOOK_TTS_PORT
        if (-not $env:AUDIOBOOK_TTS_PORT) { $modelUrls["tts"] = "http://127.0.0.1:8791/" }
    }
    if ($needLocalAsr) {
        Write-Host "正在启动 ASR 模型服务（faster-whisper）..."
        $asrProc = Start-Process -FilePath $Python `
            -ArgumentList "-m", "audiobook_inference", "asr" `
            -WorkingDirectory $projectDir `
            -WindowStyle Hidden -PassThru
        $modelProcs += [pscustomobject]@{ Name = "ASR 模型服务"; Proc = $asrProc }
        $modelUrls["asr"] = "http://{0}:{1}/" -f $env:AUDIOBOOK_ASR_HOST, $env:AUDIOBOOK_ASR_PORT
        if (-not $env:AUDIOBOOK_ASR_PORT) { $modelUrls["asr"] = "http://127.0.0.1:8792/" }
    }

    # Wait for the model services to come up so the first job
    # doesn't race with the boot probe.
    foreach ($entry in $modelUrls.GetEnumerator()) {
        $url = $entry.Value + "health"
        $ready = $false
        for ($i = 0; $i -lt 30; $i++) {
            try {
                $r = Invoke-RestMethod -Uri $url -TimeoutSec 2
                if ($r.status -eq "ok") { $ready = $true; break }
            } catch { }
            Start-Sleep -Seconds 1
        }
        if (-not $ready) {
            Write-Warning "$($entry.Key) 模型服务未就绪（$url），Controller 仍会启动；任务执行可能需要等待模型加载。"
        } else {
            Write-Host "  - $($entry.Key) 模型服务已就绪：$url"
        }
    }

    # 3. Start Go API server
    $parts = @("Controller 即将启动，")
    if ($modelProcs.Count -gt 0) {
        $parts += "已就绪的模型服务：$($modelProcs.Name -join ' / ')"
    } else {
        $parts += "未启用本地模型（tts=$ttsBackend，asr=$asrEnabled）"
    }
    Write-Host ($parts -join "")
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
    if ($modelUrls["tts"]) { Write-Host "  TTS 模型 ：$($modelUrls["tts"])" }
    if ($modelUrls["asr"]) { Write-Host "  ASR 模型 ：$($modelUrls["asr"])" }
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
    # Stop Python model servers
    if ($modelProcs.Count -gt 0) {
        Write-Host "正在停止模型服务..."
        foreach ($entry in $modelProcs) {
            Stop-Child -Proc $entry.Proc -Name $entry.Name
        }
    }
    Write-Host "所有进程已停止。"
}
