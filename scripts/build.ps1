$ErrorActionPreference = 'Stop'
Write-Host '==> Building frontend (web/dist)...' -ForegroundColor Cyan
Set-Location D:\dp\web
node .\node_modules\typescript\bin\tsc -b
if ($LASTEXITCODE -ne 0) { throw 'Frontend typecheck failed' }
node .\node_modules\vite\bin\vite.js build
if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed' }

Write-Host '==> Building Go server (server/aidev-server.exe)...' -ForegroundColor Cyan
Set-Location D:\dp\server
go build -o aidev-server.exe ./cmd/server
if ($LASTEXITCODE -ne 0) { throw 'Server build failed' }

Write-Host '==> Building Go Agent (agent/aidev-agent.exe)...' -ForegroundColor Cyan
Set-Location D:\dp\agent
go build -o aidev-agent.exe ./cmd/agent
if ($LASTEXITCODE -ne 0) { throw 'Agent build failed' }

Write-Host '==> Build complete! Server: D:\dp\server\aidev-server.exe | Agent: D:\dp\agent\aidev-agent.exe' -ForegroundColor Green
