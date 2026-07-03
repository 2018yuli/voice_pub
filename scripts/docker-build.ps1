param(
  [string]$ImageTag = "voice:latest",
  [string]$ContextRoot = (Join-Path $PSScriptRoot "..\.docker-build"),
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
$workspaceRoot = Split-Path -Parent $projectRoot
$voiceContext = Join-Path $ContextRoot "voice"
$ruleContext = Join-Path $ContextRoot "rule"

Remove-Item -LiteralPath $ContextRoot -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path $voiceContext, $ruleContext | Out-Null

Invoke-RobocopyMirror -Source $projectRoot -Destination $voiceContext -ExcludeDirs @(
  ".runtime",
  ".docker-build",
  "dist",
  ".idea"
)
Invoke-RobocopyMirror -Source (Join-Path $workspaceRoot "rule\rulego-components-voice") -Destination (Join-Path $ruleContext "rulego-components-voice")
Invoke-RobocopyMirror -Source (Join-Path $workspaceRoot "rule\rulego") -Destination (Join-Path $ruleContext "rulego")
Invoke-RobocopyMirror -Source (Join-Path $workspaceRoot "rule\rulego-components-sy") -Destination (Join-Path $ruleContext "rulego-components-sy")

$dockerArgs = @(
  "build",
  "-f", (Join-Path $voiceContext "Dockerfile"),
  "-t", $ImageTag
)
if ($NoCache) {
  $dockerArgs += "--no-cache"
}
$dockerArgs += $ContextRoot

& docker @dockerArgs
if ($LASTEXITCODE -ne 0) {
  throw "docker build failed (exit=$LASTEXITCODE)"
}

if (!$KeepContext) {
  Remove-Item -LiteralPath $ContextRoot -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "Docker image ready: $ImageTag"
