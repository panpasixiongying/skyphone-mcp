param(
  [ValidateSet("antigravity", "claude", "cursor", "codex", "gemini", "all")]
  [string]$Agent = "all",
  [string]$InstallDir = "$env:USERPROFILE\.skyphone-mcp",
  [string]$AntigravityPluginDir = "$env:USERPROFILE\.gemini\config\plugins\skyphone-mcp",
  [string]$ConfigPath = ""
)

$ErrorActionPreference = "Stop"
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$srcBin = Join-Path $here "bin"
if (-not (Test-Path (Join-Path $srcBin "skyphone-mcp.exe"))) {
  throw "bin\skyphone-mcp.exe not found next to install.ps1"
}

function Copy-Binaries([string]$destBin) {
  New-Item -ItemType Directory -Force -Path $destBin | Out-Null
  foreach ($name in @("skyphone-mcp.exe", "skyphone-uia.exe")) {
    $s = Join-Path $srcBin $name
    $d = Join-Path $destBin $name
    $old = "$d.old"
    if (Test-Path $old) { Remove-Item -Force $old -ErrorAction SilentlyContinue }
    if (Test-Path $d) {
      try { Copy-Item -Force $s $d } catch { Move-Item -Force $d $old; Copy-Item -Force $s $d }
    } else {
      Copy-Item -Force $s $d
    }
  }
}

$targets = if ($Agent -eq "all") { @("antigravity", "claude", "cursor", "codex", "gemini") } else { @($Agent) }

# Copy shared standalone binary for non-Antigravity agents.
$standaloneBin = Join-Path $InstallDir "bin"
$standaloneExe = Join-Path $standaloneBin "skyphone-mcp.exe"
if (($targets | Where-Object { $_ -ne "antigravity" }).Count -gt 0) {
  Copy-Binaries $standaloneBin
  Write-Host "Copied standalone binaries to $standaloneBin"
}

foreach ($t in $targets) {
  if ($t -eq "antigravity") {
    $agBin = Join-Path $AntigravityPluginDir "bin"
    New-Item -ItemType Directory -Force -Path $AntigravityPluginDir | Out-Null
    foreach ($item in @("plugin.json", "README.md", "assets", "rules", "skills")) {
      $p = Join-Path $here $item
      if (Test-Path $p) { Copy-Item -Recurse -Force $p $AntigravityPluginDir }
    }
    Copy-Binaries $agBin
    $agExe = Join-Path $agBin "skyphone-mcp.exe"
    $cfgObj = @{ mcpServers = @{ skyphone_mcp = @{ command = $agExe; args = @("serve") } } } | ConvertTo-Json -Depth 4
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText((Join-Path $AntigravityPluginDir "mcp_config.json"), $cfgObj + "`n", $utf8NoBom)
    Write-Host "Installed Antigravity plugin -> $AntigravityPluginDir"
  } else {
    $argsList = @("install", "--agent", $t)
    if ($ConfigPath -ne "" -and $Agent -ne "all") { $argsList += @("--path", $ConfigPath) }
    & $standaloneExe @argsList
    if ($LASTEXITCODE -ne 0) { throw "Failed to register agent $t" }
  }
}

Write-Host "`nDone! Run health check:"
$checkExe = if (Test-Path $standaloneExe) { $standaloneExe } else { Join-Path $AntigravityPluginDir "bin\skyphone-mcp.exe" }
Write-Host "  `"$checkExe`" doctor"
