param(
  [Parameter(Mandatory = $true)][string]$PythonPath,
  [Parameter(Mandatory = $true)][string]$RequirementsPath
)

$ErrorActionPreference = "Stop"

function Test-LocalPort {
  param([int]$Port)
  try {
    $client = New-Object System.Net.Sockets.TcpClient
    $task = $client.ConnectAsync("127.0.0.1", $Port)
    if (!$task.Wait(500)) {
      $client.Close()
      return $false
    }
    $ok = $client.Connected
    $client.Close()
    return $ok
  } catch {
    return $false
  }
}

function Invoke-PipInstall {
  param([string[]]$ExtraArgs)
  & $PythonPath -m pip install --disable-pip-version-check --retries 3 --timeout 60 @ExtraArgs
  if ($LASTEXITCODE -ne 0) {
    throw "pip install failed (exit=$LASTEXITCODE)"
  }
}

$mirrorUrl = if ([string]::IsNullOrWhiteSpace($env:PIP_INDEX_URL)) {
  "https://mirrors.aliyun.com/pypi/simple/"
} else {
  $env:PIP_INDEX_URL
}

$proxyUrl = $env:PIP_PROXY
if ([string]::IsNullOrWhiteSpace($proxyUrl) -and (Test-LocalPort -Port 7890)) {
  $proxyUrl = "http://127.0.0.1:7890"
}

$commonMirrorArgs = @(
  "-i", $mirrorUrl,
  "--trusted-host", "mirrors.aliyun.com",
  "--trusted-host", "pypi.tuna.tsinghua.edu.cn",
  "--trusted-host", "pypi.mirrors.ustc.edu.cn"
)

if (![string]::IsNullOrWhiteSpace($proxyUrl)) {
  Write-Host "Installing Python dependencies through proxy: $proxyUrl"
  try {
    Invoke-PipInstall -ExtraArgs @("--proxy", $proxyUrl, "pip<25.1")
    Invoke-PipInstall -ExtraArgs @("--proxy", $proxyUrl, "-r", $RequirementsPath)
    exit 0
  } catch {
    Write-Warning "Proxy install failed, fallback to mirror: $($_.Exception.Message)"
  }
}

Write-Host "Installing Python dependencies from mirror: $mirrorUrl"
$env:NO_PROXY = "*"
$env:no_proxy = "*"
Invoke-PipInstall -ExtraArgs ($commonMirrorArgs + @("pip<25.1"))
Invoke-PipInstall -ExtraArgs ($commonMirrorArgs + @("-r", $RequirementsPath))
