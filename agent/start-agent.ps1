param(
    [string]$Enroll = "",
    [string]$Server = $(if ($env:AIDEV_SERVER) { $env:AIDEV_SERVER } else { "http://localhost:8080" }),
    [string]$Name = "$env:COMPUTERNAME"
)

$ErrorActionPreference = "Stop"
$exe = Join-Path $PSScriptRoot "aidev-agent.exe"
if (-not (Test-Path $exe)) {
    throw "未找到 $exe，请先在 agent 目录执行 go build -o aidev-agent.exe ./cmd/agent"
}

# 将目标服务端主机加入 NO_PROXY，避免本机代理干扰控制面 WebSocket 隧道
$noProxyHosts = @("localhost", "127.0.0.1", "::1")
try {
    $uri = [uri]$Server
    if ($uri.Host -and ($noProxyHosts -notcontains $uri.Host)) {
        $noProxyHosts += $uri.Host
    }
} catch {}
$env:NO_PROXY = ($noProxyHosts -join ",")

$argsList = @("-server", $Server, "-name", $Name)
if ($Enroll -ne "") {
    $argsList += @("-enroll", $Enroll)
}

Write-Host "==> Starting aidev-agent -> $Server (Node: $Name)" -ForegroundColor Cyan
& $exe @argsList
