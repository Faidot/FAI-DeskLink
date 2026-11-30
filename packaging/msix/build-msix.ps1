<#
  Builds the Microsoft Store package of FAI DeskLink (Windows, PowerShell 5.1 or 7).
  Needs: Go (version in go.mod) and the Windows 10/11 SDK (makeappx.exe). GitHub Actions'
  windows-latest has both (.github/workflows/build-store.yml).

  Output in dist-store\ (not committed):
    FAI-DeskLink-<version>.msixbundle   upload this to Partner Center (x64 + arm64)
    FAI-DeskLink-<version>-x64.msix     single-architecture packages
    layout-x64\                         unpacked app, for a quick local test (README.md)

  The package is not signed: the Microsoft Store signs it when it is published.
#>
param([string]$OutDir = "dist-store")
$ErrorActionPreference = "Stop"
$root = (Resolve-Path "$PSScriptRoot\..\..").Path
Set-Location $root

# ---- version (features.go: var appVersion = "2.6.6") -> Store needs 4 parts with the last one 0
$m = Select-String -Path features.go -Pattern 'var appVersion = "(\d+)\.(\d+)\.(\d+)"'
if (-not $m) { throw "appVersion not found in features.go" }
$g = $m.Matches[0].Groups
$ver = "$($g[1].Value).$($g[2].Value).$($g[3].Value)"
$pkgVer = "$ver.0"

# ---- identity (Partner Center > Product identity)
$id = Get-Content "$PSScriptRoot\identity.json" -Raw | ConvertFrom-Json
$test = -not ($id.name -and $id.publisher -and $id.publisherDisplayName)
if ($test) {
  Write-Warning "packaging/msix/identity.json is not filled in: building a TEST package. The Store will reject it."
  $id.name = "FAI.DeskLink.Test"; $id.publisher = "CN=FAI-DeskLink-Test"; $id.publisherDisplayName = "FAI"
}
if ($id.publisher -notmatch '^CN=') { throw "identity.json publisher must start with CN= (copy 'Package/Identity/Publisher' exactly)" }
$display = if ($id.displayName) { $id.displayName } else { "FAI DeskLink" }

# ---- makeappx from the newest Windows SDK
$kits = Join-Path ${env:ProgramFiles(x86)} "Windows Kits\10\bin"
$makeappx = Get-ChildItem $kits -Recurse -Filter makeappx.exe -ErrorAction SilentlyContinue |
  Where-Object { $_.FullName -match '\\x64\\makeappx\.exe$' } | Sort-Object FullName -Descending | Select-Object -First 1
if (-not $makeappx) { throw "makeappx.exe not found: install the Windows 10/11 SDK" }
Write-Host "makeappx: $($makeappx.FullName)"

function Escape-Xml([string]$s) { [System.Security.SecurityElement]::Escape($s) }

$out = Join-Path $root $OutDir
if (Test-Path $out) { Remove-Item $out -Recurse -Force }
$bundleDir = Join-Path $out "bundle"
New-Item -ItemType Directory -Force $bundleDir | Out-Null
$suffix = if ($test) { "-TEST" } else { "" }
$env:CGO_ENABLED = "0"; $env:GOOS = "windows"

foreach ($a in @(@{go="amd64"; msix="x64"}, @{go="arm64"; msix="arm64"})) {
  $layout = Join-Path $out "layout-$($a.msix)"
  New-Item -ItemType Directory -Force "$layout\Assets" | Out-Null
  $env:GOARCH = $a.go
  go build -tags store -trimpath -ldflags "-H windowsgui" -o "$layout\KMShare.exe" .
  if ($LASTEXITCODE) { throw "go build ($($a.go)) failed" }
  go build -trimpath -ldflags "-H windowsgui -s -w" -o "$layout\DeskLinkStart.exe" ./cmd/storestart
  if ($LASTEXITCODE) { throw "go build storestart ($($a.go)) failed" }
  Copy-Item "$PSScriptRoot\Assets\*.png" "$layout\Assets\"
  $xml = (Get-Content "$PSScriptRoot\AppxManifest.xml.in" -Raw).
    Replace("@NAME@", (Escape-Xml $id.name)).Replace("@PUBLISHER@", (Escape-Xml $id.publisher)).
    Replace("@PUBLISHER_DISPLAY@", (Escape-Xml $id.publisherDisplayName)).Replace("@DISPLAY_NAME@", (Escape-Xml $display)).
    Replace("@VERSION@", $pkgVer).Replace("@ARCH@", $a.msix)
  [xml]$xml | Out-Null   # fail here, not in makeappx, if the XML is broken
  [IO.File]::WriteAllText("$layout\AppxManifest.xml", $xml, (New-Object Text.UTF8Encoding $false))
  $msix = Join-Path $out "FAI-DeskLink-$ver-$($a.msix)$suffix.msix"
  & $makeappx.FullName pack /o /h SHA256 /d $layout /p $msix
  if ($LASTEXITCODE) { throw "makeappx pack ($($a.msix)) failed" }
  Copy-Item $msix $bundleDir
}
$bundle = Join-Path $out "FAI-DeskLink-$ver$suffix.msixbundle"
& $makeappx.FullName bundle /o /bv $pkgVer /d $bundleDir /p $bundle
if ($LASTEXITCODE) { throw "makeappx bundle failed" }
Remove-Item $bundleDir -Recurse -Force
Get-ChildItem $out -File | Format-Table Name, @{n="MB"; e={[math]::Round($_.Length / 1MB, 1)}}
Write-Host "Upload $bundle to Partner Center > Packages."
