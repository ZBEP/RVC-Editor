@echo off
setlocal
cd /d "%~dp0"
if not exist "RVCEditor.exe" (
    call build.bat
    if errorlevel 1 (
        pause
        exit /b 1
    )
)
start "" "%~dp0RVCEditor.exe" %*
