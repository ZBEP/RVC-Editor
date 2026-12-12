@echo off
setlocal
cd /d "%~dp0"
where go.exe >nul 2>nul
if errorlevel 1 (
    echo Go 1.24 or newer is required to build RVC Editor.
    exit /b 1
)
if not exist "temp" mkdir "temp"
set "CGO_ENABLED=0"
go build -trimpath -ldflags="-H windowsgui -s -w" -o temp/RVCEditor-build.exe .
if errorlevel 1 exit /b 1
go run ./internal/appicon
exit /b %errorlevel%
