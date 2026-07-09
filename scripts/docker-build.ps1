param(
  [string]$ImageTag = "voice:latest",
  [string]$ContextRoot = (Join-Path $PSScriptRoot "..\.docker-build"),
  [string]$PipIndexUrl = "https://mirrors.aliyun.com/pypi/simple/",
  [switch]$NoCache,
  [switch]$KeepContext
)

$ErrorActionPreference = "Stop"

function Invoke-RobocopyMirror {
  param(
    [Parameter(Mandatory = $true)][string]$Source,
    [Parameter(Mandatory = $true)][string]$Destination,
    [string[]]$ExcludeDirs = @()
  )

  if (!(Test-Path $Source)) {
    throw "Source not found: $Source"
  }

  New-Item -ItemType Directory -Force -Path $Destination | Out-Null
  $args = @($Source, $Destination, "/E", "/NFL", "/NDL", "/NJH", "/NJS", "/NP")
  if ($ExcludeDirs.Count -gt 0) {
    $args += "/XD"
    $args += $ExcludeDirs
  }
  robocopy @args | Out-Null
  if ($LASTEXITCODE -gt 7) {
    throw "robocopy failed: $Source -> $Destination (exit=$LASTEXITCODE)"
  }
}

$projectRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$voiceContext = Join-Path $ContextRoot "voice"

Remove-Item -LiteralPath $ContextRoot -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path $voiceContext | Out-Null

Invoke-RobocopyMirror -Source $projectRoot -Destination $voiceContext -ExcludeDirs @(
  ".venv",
  ".runtime",
  ".docker-build",
  "dist",
  ".idea",
  "__pycache__"
)

$dockerArgs = @(
  "build",
  "-f", (Join-Path $voiceContext "Dockerfile"),
  "--build-arg", "PIP_INDEX_URL=$PipIndexUrl",
  "-t", $ImageTag,
  $voiceContext
)
if ($NoCache) {
  $dockerArgs += "--no-cache"
}

& docker @dockerArgs
if ($LASTEXITCODE -ne 0) {
  throw "docker build failed (exit=$LASTEXITCODE)"
}

if (!$KeepContext) {
  Remove-Item -LiteralPath $ContextRoot -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "Docker image ready: $ImageTag"
