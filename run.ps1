$ErrorActionPreference = "Stop"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "1"

$projectRoot = $PSScriptRoot
$modelsDir = Join-Path $projectRoot "models"
$windowsRuntimeDir = Join-Path $modelsDir "runtime\windows\x86_64-pc-windows-gnu"

$gcc = Get-Command gcc -ErrorAction SilentlyContinue
if ($gcc) {
  $gccBin = Split-Path -Parent $gcc.Source
  if ($gccBin) {
    $env:PATH = "$gccBin;$env:PATH"
  }
}

$goModCache = go env GOMODCACHE
$sherpaRuntimeDir = Join-Path $goModCache "github.com\k2-fsa\sherpa-onnx-go-windows@v1.13.3\lib\x86_64-pc-windows-gnu"
$runtimeSourceDir = $sherpaRuntimeDir
if (Test-Path $windowsRuntimeDir) {
  $runtimeSourceDir = $windowsRuntimeDir
}

$outDir = Join-Path $projectRoot ".runtime"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

$exePath = Join-Path $outDir "voice.exe"
go build -buildvcs=false -tags sherpa -o $exePath .\main.go .\memory.go

if (Test-Path $runtimeSourceDir) {
  $sherpaDll = Join-Path $outDir "sherpa-onnx-c-api.dll"
  $onnxDll = Join-Path $outDir "onnxruntime.dll"
  $cxxDll = Join-Path $outDir "sherpa-onnx-cxx-api.dll"
  if (!(Test-Path $sherpaDll)) {
    Copy-Item (Join-Path $runtimeSourceDir "sherpa-onnx-c-api.dll") $outDir
  }
  if (!(Test-Path $onnxDll)) {
    Copy-Item (Join-Path $runtimeSourceDir "onnxruntime.dll") $outDir
  }
  if ((Test-Path (Join-Path $runtimeSourceDir "sherpa-onnx-cxx-api.dll")) -and !(Test-Path $cxxDll)) {
    Copy-Item (Join-Path $runtimeSourceDir "sherpa-onnx-cxx-api.dll") $outDir
  }
}

if ([string]::IsNullOrWhiteSpace($env:VOICE_MODELS_DIR)) {
  $env:VOICE_MODELS_DIR = $modelsDir
}
if ([string]::IsNullOrWhiteSpace($env:VOICE_DATA_DIR)) {
  $env:VOICE_DATA_DIR = (Join-Path $projectRoot "data")
}

& $exePath
