$ErrorActionPreference = "Stop"

$projectRoot = $PSScriptRoot
$statePrefix = Join-Path $env:TEMP "entregai-tunnel"
$pidFile = "$statePrefix.pid"
$stdoutLog = "$statePrefix.out.log"
$stderrLog = "$statePrefix.err.log"

$docker = Get-Command docker.exe -ErrorAction SilentlyContinue
if (-not $docker) {
    throw "Docker CLI nao encontrado. Instale o Docker Desktop e tente novamente."
}

& $docker.Source info *> $null
if ($LASTEXITCODE -ne 0) {
    $desktopPath = Join-Path $env:LOCALAPPDATA "Programs\DockerDesktop\Docker Desktop.exe"
    if (-not (Test-Path $desktopPath)) {
        throw "Docker Desktop nao esta iniciado e nao foi encontrado em $desktopPath."
    }

    Start-Process -FilePath $desktopPath | Out-Null
    $dockerReady = $false
    for ($i = 0; $i -lt 60; $i++) {
        Start-Sleep -Seconds 2
        & $docker.Source info *> $null
        if ($LASTEXITCODE -eq 0) {
            $dockerReady = $true
            break
        }
    }
    if (-not $dockerReady) {
        throw "Docker Desktop nao ficou pronto. Abra o Docker Desktop e tente novamente."
    }
}

Push-Location $projectRoot
try {
    & $docker.Source compose up -d
    if ($LASTEXITCODE -ne 0) {
        throw "Nao foi possivel iniciar o app com Docker Compose."
    }
}
finally {
    Pop-Location
}

$appReady = $false
for ($i = 0; $i -lt 30; $i++) {
    try {
        $health = Invoke-WebRequest -Uri "http://127.0.0.1:8080/healthz" -TimeoutSec 3 -UseBasicParsing
        if ($health.StatusCode -eq 200) {
            $appReady = $true
            break
        }
    }
    catch {
        Start-Sleep -Seconds 2
    }
}
if (-not $appReady) {
    throw "O app nao respondeu em http://127.0.0.1:8080/healthz."
}

$cloudflared = Get-Command cloudflared.exe -ErrorAction SilentlyContinue
if ($cloudflared) {
    $cloudflaredPath = $cloudflared.Source
}
else {
    $cloudflaredPath = "C:\Program Files (x86)\cloudflared\cloudflared.exe"
}
if (-not (Test-Path $cloudflaredPath)) {
    throw "cloudflared nao encontrado. Instale-o com: winget install --id Cloudflare.cloudflared"
}

$matchingProcesses = @(Get-CimInstance Win32_Process -Filter "Name = 'cloudflared.exe'" -ErrorAction SilentlyContinue |
    Where-Object { $_.CommandLine -like "*tunnel*--url*http://127.0.0.1:8080*" })
foreach ($process in $matchingProcesses) {
    Stop-Process -Id $process.ProcessId -Force -ErrorAction SilentlyContinue
}
Remove-Item $pidFile, $stdoutLog, $stderrLog -Force -ErrorAction SilentlyContinue

$tunnelProcess = Start-Process -FilePath $cloudflaredPath `
    -ArgumentList @("tunnel", "--url", "http://127.0.0.1:8080") `
    -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput $stdoutLog -RedirectStandardError $stderrLog
Set-Content -Path $pidFile -Value $tunnelProcess.Id -NoNewline

$publicUrl = $null
for ($i = 0; $i -lt 30; $i++) {
    Start-Sleep -Seconds 2
    if ($tunnelProcess.HasExited) {
        break
    }
    $logs = (Get-Content $stdoutLog, $stderrLog -Raw -ErrorAction SilentlyContinue) -join "`n"
    if ($logs -match "https://[a-z0-9-]+\.trycloudflare\.com") {
        $publicUrl = $Matches[0]
        break
    }
}

if (-not $publicUrl) {
    $tail = Get-Content $stdoutLog, $stderrLog -Tail 20 -ErrorAction SilentlyContinue
    throw "O tunel nao iniciou. Verifique os logs em $stdoutLog e $stderrLog.`n$($tail -join "`n")"
}

Write-Host "Tunel ativo: $publicUrl/admin/"
Write-Host "Para fechar o acesso publico: powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\Stop-Tunnel.ps1"
Write-Host "O link temporario muda quando o tunel for iniciado novamente."
