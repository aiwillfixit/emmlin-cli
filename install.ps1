# Emmlin CLI installer for Windows (PowerShell)
# Usage: irm https://raw.githubusercontent.com/aiwillfixit/emmlin-cli/main/install.ps1 | iex
$ErrorActionPreference = "Stop"

$Repo = "aiwillfixit/emmlin-cli"
$InstallDir = Join-Path $env:LOCALAPPDATA "Programs\emmlin"

# Detect architecture
$RawArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant()
switch ($RawArch) {
  "x64"   { $Arch = "amd64" }
  "arm64" { $Arch = "arm64" }
  default { throw "Unsupported Windows architecture: $RawArch" }
}

Write-Host "Fetching latest release from $Repo..."
$Release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{
  "Accept" = "application/vnd.github+json"
  "User-Agent" = "emmlin-installer-ps1"
}
$Tag = $Release.tag_name
if (-not $Tag) {
  throw "Could not determine latest release tag from GitHub."
}
$Version = $Tag.TrimStart("v")
$ArchiveName = "emmlin_${Version}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Tag"

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("emmlin-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

try {
  $ZipPath = Join-Path $TmpDir $ArchiveName
  $SumsPath = Join-Path $TmpDir "SHA256SUMS"

  Write-Host "Downloading $ArchiveName ($Tag)..."
  Invoke-WebRequest -Uri "$BaseUrl/$ArchiveName" -OutFile $ZipPath -UseBasicParsing
  Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -OutFile $SumsPath -UseBasicParsing

  $ExpectedLine = Get-Content $SumsPath | Where-Object { $_ -match "\s$([Regex]::Escape($ArchiveName))$" } | Select-Object -First 1
  if (-not $ExpectedLine) {
    throw "Could not find checksum for $ArchiveName in SHA256SUMS."
  }
  $ExpectedHash = ($ExpectedLine -split "\s+")[0].Trim().ToUpperInvariant()
  $ActualHash = (Get-FileHash -Path $ZipPath -Algorithm SHA256).Hash.ToUpperInvariant()
  if ($ActualHash -ne $ExpectedHash) {
    throw "SHA256 mismatch for $ArchiveName! Expected $ExpectedHash, got $ActualHash"
  }
  Write-Host "SHA256 verified."

  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  $ExtractDir = Join-Path $TmpDir "extract"
  Expand-Archive -Path $ZipPath -DestinationPath $ExtractDir -Force

  $ExeSrc = Join-Path $ExtractDir "emmlin.exe"
  if (-not (Test-Path $ExeSrc)) {
    throw "emmlin.exe not found inside $ArchiveName."
  }
  Copy-Item -Path $ExeSrc -Destination (Join-Path $InstallDir "emmlin.exe") -Force

  # Add to User PATH if missing
  $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
  $PathEntries = if ($UserPath) { $UserPath.Split(";") | Where-Object { $_ -ne "" } } else { @() }
  if (-not ($PathEntries -contains $InstallDir)) {
    $NewPath = (@($PathEntries) + $InstallDir) -join ";"
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    $env:Path = "$env:Path;$InstallDir"
    Write-Host "Added $InstallDir to your User PATH."
  }

  Write-Host ""
  Write-Host "emmlin $Tag installed to $InstallDir\emmlin.exe"
  Write-Host ""
  Write-Host "Next steps (requires Scalable CLI v1.4.0+ 'scalable-cli.exe'):"
  Write-Host "  1. scalable-cli.exe login --local-read-only"
  Write-Host "  2. emmlin login"
  Write-Host "  3. emmlin sync"
  Write-Host "  4. emmlin autostart install          # or --live for browser 'Sync now'"
}
finally {
  if (Test-Path $TmpDir) {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
  }
}
