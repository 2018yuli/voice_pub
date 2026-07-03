param(
  [string]$OutputRoot = (Join-Path $PSScriptRoot "..\dist"),
  [string]$PackageName = "voice-windows-amd64",
  [switch]$SkipArchive
)

$ErrorActionPreference = "Stop"

function Invoke-RobocopyCopy {
  param(
    [Parameter(Mandatory = $true)][string]$Source,
    [Parameter(Mandatory = $true)][string]$Destination
  )

  if (!(Test-Path $Source)) {
    throw "Source not found: $Source"
  }

  New-Item -ItemType Directory -Force -Path $Destination | Out-Null
  robocopy $Source $Destination /E /NFL /NDL /NJH /NJS /NP | Out-Null
  if ($LASTEXITCODE -gt 7) {
    throw "robocopy failed: $Source -> $Destination (exit=$LASTEXITCODE)"
  }
}

$projectRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$modelsDir = Join-Path $projectRoot "models"
$dataDir = Join-Path $projectRoot "data"
$runtimeDir = Join-Path $modelsDir "runtime\windows\x86_64-pc-windows-gnu"
$stageDir = Join-Path $OutputRoot $PackageName
$archivePath = Join-Path $OutputRoot "$PackageName.zip"

New-Item -ItemType Directory -Force -Path $OutputRoot | Out-Null
Remove-Item -LiteralPath $stageDir -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path $stageDir | Out-Null

$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "1"

$gcc = Get-Command gcc -ErrorAction SilentlyContinue
if ($gcc) {
  $gccBin = Split-Path -Parent $gcc.Source
  if ($gccBin) {
    $env:PATH = "$gccBin;$env:PATH"
  }
}

Push-Location $projectRoot
try {
  go build -buildvcs=false -tags sherpa -o (Join-Path $stageDir "voice.exe") .\main.go .\memory.go
} finally {
  Pop-Location
}

Invoke-RobocopyCopy -Source $modelsDir -Destination (Join-Path $stageDir "models")
Invoke-RobocopyCopy -Source $dataDir -Destination (Join-Path $stageDir "data")
Copy-Item -LiteralPath (Join-Path $projectRoot "README.md") -Destination (Join-Path $stageDir "README.md") -Force

if (Test-Path $runtimeDir) {
  Get-ChildItem -Path $runtimeDir -Filter *.dll | ForEach-Object {
    Copy-Item -LiteralPath $_.FullName -Destination $stageDir -Force
  }
}

@'
$ErrorActionPreference = "Stop"
$scriptRoot = Split-Path -Parent $MyInvocation.MyCommand.Path
$env:VOICE_MODELS_DIR = Join-Path $scriptRoot "models"
$env:VOICE_DATA_DIR = Join-Path $scriptRoot "data"
$env:PATH = "$scriptRoot;$env:PATH"
& (Join-Path $scriptRoot "voice.exe")
'@ | Set-Content -LiteralPath (Join-Path $stageDir "start.ps1") -Encoding UTF8

if (!$SkipArchive) {
  Remove-Item -LiteralPath $archivePath -Force -ErrorAction SilentlyContinue
  tar -a -cf $archivePath -C $OutputRoot $PackageName
}

Write-Host "Windows package ready: $stageDir"
if (!$SkipArchive) {
  Write-Host "Windows archive ready: $archivePath"
}
