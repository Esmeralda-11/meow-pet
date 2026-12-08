$ErrorActionPreference = "Stop"
$Port = if ($env:MEOW_PET_PORT) { $env:MEOW_PET_PORT } else { "17920" }
$Root = Split-Path -Parent $PSScriptRoot
$Bridge = Join-Path $PSScriptRoot "bridge.mjs"
$HealthUrl = "http://127.0.0.1:$Port/health"

function Test-BridgeReady {
  try {
    $res = Invoke-RestMethod -Uri $HealthUrl -TimeoutSec 1
    return [bool]$res.ok
  } catch { return $false }
}

if (-not (Test-BridgeReady)) {
  Start-Process -FilePath "node" -ArgumentList "`"$Bridge`"" -WorkingDirectory $Root -WindowStyle Hidden
  for ($i = 0; $i -lt 30; $i++) {
    Start-Sleep -Milliseconds 150
    if (Test-BridgeReady) { break }
  }
} else {
  try {
    Invoke-RestMethod -Uri "http://127.0.0.1:$Port/api/settings" -Method Post -ContentType "application/json" -Body '{"petHidden":false}' -TimeoutSec 1 | Out-Null
  } catch {}
}

$PlayerUrl = "http://127.0.0.1:$Port/player"
$EdgePaths = @(
  "$env:ProgramFiles(x86)\Microsoft\Edge\Application\msedge.exe",
  "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe"
)
$Edge = $EdgePaths | Where-Object { Test-Path $_ } | Select-Object -First 1
if ($Edge) {
  Start-Process -FilePath $Edge -ArgumentList "--app=$PlayerUrl --window-size=320,320"
} else {
  Start-Process $PlayerUrl
}
