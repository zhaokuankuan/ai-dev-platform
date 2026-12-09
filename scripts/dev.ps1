Write-Host 'Starting AI自动化开发平台 (Backend :8080 + Frontend :5173)...' -ForegroundColor Cyan
Start-Process powershell -ArgumentList '-NoExit', '-Command', 'Set-Location D:\dp\server; go run ./cmd/server'
Start-Process powershell -ArgumentList '-NoExit', '-Command', 'Set-Location D:\dp\web; pnpm.cmd run dev'
Write-Host 'Launched in two terminal windows. Frontend: http://localhost:5173 (Admin: admin / admin123)' -ForegroundColor Green
