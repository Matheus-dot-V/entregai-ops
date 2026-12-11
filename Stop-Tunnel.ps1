$ErrorActionPreference = "Stop"

$statePrefix = Join-Path $env:TEMP "entregai-tunnel"
$pidFile = "$statePrefix.pid"
$stopped = 0

$matchingProcesses = @(Get-CimInstance Win32_Process -Filter "Name = 'cloudflared.exe'" -ErrorAction SilentlyContinue |
    Where-Object { $_.CommandLine -like "*tunnel*--url*http://127.0.0.1:8080*" })

foreach ($process in $matchingProcesses) {
    Stop-Process -Id $process.ProcessId -Force -ErrorAction Stop
    $stopped++
}

Remove-Item $pidFile -Force -ErrorAction SilentlyContinue

if ($stopped -eq 0) {
    Write-Host "O tunel ja estava desligado."
}
else {
    Write-Host "Tunel desligado. O app continua rodando localmente em http://127.0.0.1:8080/admin/."
}
