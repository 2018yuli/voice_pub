param(
  [string]$OutputRoot = (Join-Path $PSScriptRoot "..\dist"),
  [string]$PackageName = "voice-windows-python",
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
$stageDir = Join-Path $OutputRoot $PackageName
$archivePath = Join-Path $OutputRoot "$PackageName.zip"

New-Item -ItemType Directory -Force -Path $OutputRoot | Out-Null
Remove-Item -LiteralPath $stageDir -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path $stageDir | Out-Null

Invoke-RobocopyCopy -Source (Join-Path $projectRoot "voice_app") -Destination (Join-Path $stageDir "voice_app")
Invoke-RobocopyCopy -Source (Join-Path $projectRoot "web") -Destination (Join-Path $stageDir "web")
Invoke-RobocopyCopy -Source (Join-Path $projectRoot "models") -Destination (Join-Path $stageDir "models")
Invoke-RobocopyCopy -Source (Join-Path $projectRoot "data") -Destination (Join-Path $stageDir "data")
New-Item -ItemType Directory -Force -Path (Join-Path $stageDir "scripts") | Out-Null
Copy-Item -LiteralPath (Join-Path $projectRoot "scripts\install-python-deps.ps1") -Destination (Join-Path $stageDir "scripts\install-python-deps.ps1") -Force
Copy-Item -LiteralPath (Join-Path $projectRoot "requirements.txt") -Destination (Join-Path $stageDir "requirements.txt") -Force
Copy-Item -LiteralPath (Join-Path $projectRoot "README.md") -Destination (Join-Path $stageDir "README.md") -Force

@'
$ErrorActionPreference = "Stop"
$scriptRoot = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $scriptRoot
$venvDir = Join-Path $scriptRoot ".venv"
if (!(Test-Path $venvDir)) {
  if (Get-Command py -ErrorAction SilentlyContinue) {
    & py -3.8 -m venv $venvDir
  } else {
    & python -m venv $venvDir
  }
}
$python = Join-Path $venvDir "Scripts\python.exe"
& (Join-Path $scriptRoot "scripts\install-python-deps.ps1") `
  -PythonPath $python `
  -RequirementsPath (Join-Path $scriptRoot "requirements.txt")
$env:VOICE_MODELS_DIR = Join-Path $scriptRoot "models"
$env:VOICE_DATA_DIR = Join-Path $scriptRoot "data"
& $python -m voice_app
'@ | Set-Content -LiteralPath (Join-Path $stageDir "start.ps1") -Encoding UTF8

if (!$SkipArchive) {
  Remove-Item -LiteralPath $archivePath -Force -ErrorAction SilentlyContinue
  tar -a -cf $archivePath -C $OutputRoot $PackageName
}

Write-Host "Windows package ready: $stageDir"
if (!$SkipArchive) {
  Write-Host "Windows archive ready: $archivePath"
}
