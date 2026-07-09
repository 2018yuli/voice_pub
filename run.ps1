$ErrorActionPreference = "Stop"

$projectRoot = $PSScriptRoot
Set-Location $projectRoot
$venvDir = Join-Path $projectRoot ".venv"
$python = Get-Command py -ErrorAction SilentlyContinue

if (!(Test-Path $venvDir)) {
  if ($python) {
    & py -3.8 -m venv $venvDir
  } else {
    & python -m venv $venvDir
  }
}

$venvPython = Join-Path $venvDir "Scripts\python.exe"
& (Join-Path $projectRoot "scripts\install-python-deps.ps1") `
  -PythonPath $venvPython `
  -RequirementsPath (Join-Path $projectRoot "requirements.txt")

if ([string]::IsNullOrWhiteSpace($env:VOICE_MODELS_DIR)) {
  $env:VOICE_MODELS_DIR = Join-Path $projectRoot "models"
}
if ([string]::IsNullOrWhiteSpace($env:VOICE_DATA_DIR)) {
  $env:VOICE_DATA_DIR = Join-Path $projectRoot "data"
}

& $venvPython -m voice_app
