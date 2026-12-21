param(
  [switch]$Install,
  [switch]$Package,
  [string]$Version = "0.2.0",
  [string]$PluginDir = "$env:USERPROFILE\.gemini\config\plugins\skyphone-mcp"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$dist = Join-Path $root "dist"
New-Item -ItemType Directory -Force -Path $dist | Out-Null

Write-Host "[1/4] Compiling skyphone-mcp.exe (Go, CGO_ENABLED=0)..."
$env:CGO_ENABLED = "0"
Push-Location $root
try {
  go build -trimpath -ldflags "-s -w" -o (Join-Path $dist "skyphone-mcp.exe") ./cmd/skyphone-mcp
  if ($LASTEXITCODE -ne 0) { throw "go build failed ($LASTEXITCODE)" }
} finally {
  Pop-Location
}

Write-Host "[2/4] Compiling skyphone-uia.exe (Windows .NET UI Automation helper)..."
$csc = "C:\Windows\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
$wpf = "C:\Windows\Microsoft.NET\Framework64\v4.0.30319\WPF"
if (-not (Test-Path $csc)) { throw "csc.exe not found at $csc" }
& $csc /nologo /target:exe /optimize+ /platform:x64 `
  "/out:$(Join-Path $dist 'skyphone-uia.exe')" `
  "/r:$wpf\UIAutomationClient.dll" `
  "/r:$wpf\UIAutomationTypes.dll" `
  "/r:$wpf\WindowsBase.dll" `
  (Join-Path $root "tools\uia_helper.cs")
if ($LASTEXITCODE -ne 0) { throw "csc UIA helper compile failed ($LASTEXITCODE)" }

Write-Host "[3/4] Running Go unit tests..."
Push-Location $root
try {
  go test -v ./...
  if ($LASTEXITCODE -ne 0) { throw "go test failed ($LASTEXITCODE)" }
} finally {
  Pop-Location
}

if ($Install) {
  Write-Host "[4/4] Installing Antigravity plugin to $PluginDir..."
  $binDir = Join-Path $PluginDir "bin"
  New-Item -ItemType Directory -Force -Path $binDir | Out-Null
  Copy-Item -Recurse -Force (Join-Path $root "plugin\*") $PluginDir
  foreach ($name in @("skyphone-mcp.exe", "skyphone-uia.exe")) {
    $src = Join-Path $dist $name
    $dst = Join-Path $binDir $name
    $old = "$dst.old"
    if (Test-Path $old) { Remove-Item -Force $old -ErrorAction SilentlyContinue }
    if (Test-Path $dst) {
      try {
        Copy-Item -Force $src $dst
      } catch {
        Move-Item -Force $dst $old
        Copy-Item -Force $src $dst
      }
    } else {
      Copy-Item -Force $src $dst
    }
  }

  $exeJson = (Join-Path $binDir "skyphone-mcp.exe")
  $mcpCfg = @{
    mcpServers = @{
      skyphone_mcp = @{
        command = $exeJson
        args = @("serve")
      }
    }
  } | ConvertTo-Json -Depth 4
  $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
  [System.IO.File]::WriteAllText((Join-Path $PluginDir "mcp_config.json"), $mcpCfg + "`n", $utf8NoBom)
  Write-Host "Plugin installed successfully at $PluginDir"
} else {
  Write-Host "[4/4] Skipping install (pass -Install to install into Antigravity)."
}

if ($Package) {
  Write-Host "[5/5] Packaging distributable zip bundle..."
  $stage = Join-Path $dist "skyphone-mcp-windows-x64-v$Version"
  $zip = "$stage.zip"
  if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
  if (Test-Path $zip) { Remove-Item -Force $zip }
  New-Item -ItemType Directory -Force -Path (Join-Path $stage "bin") | Out-Null
  Copy-Item -Recurse -Force (Join-Path $root "plugin\*") $stage
  Copy-Item -Force (Join-Path $dist "skyphone-mcp.exe") (Join-Path $stage "bin\skyphone-mcp.exe")
  Copy-Item -Force (Join-Path $dist "skyphone-uia.exe") (Join-Path $stage "bin\skyphone-uia.exe")
  Compress-Archive -Path "$stage\*" -DestinationPath $zip -CompressionLevel Optimal
  $hash = (Get-FileHash -Path $zip -Algorithm SHA256).Hash.ToLowerInvariant()
  "$hash  $(Split-Path -Leaf $zip)" | Set-Content -Path "$zip.sha256" -Encoding ASCII
  Remove-Item -Recurse -Force $stage
  Write-Host "Packaged: $zip"
  Write-Host "SHA-256:  $hash"
}

Get-ChildItem $dist | Select-Object Name, Length | Format-Table -AutoSize
