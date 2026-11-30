@echo off
rem Builds kuku.exe from the source code in this folder.
rem You only need this if you don't already have kuku.exe.
setlocal
cd /d "%~dp0"

set "GO=go"
where go >nul 2>nul
if errorlevel 1 (
  if exist "%~dp0.tools\go\bin\go.exe" (
    set "GO=%~dp0.tools\go\bin\go.exe"
  ) else (
    echo Go is not installed.
    echo Download and install it from https://go.dev/dl/ , then double-click build.cmd again.
    pause
    exit /b 1
  )
)

echo Building kuku.exe ... (the first time can take a few minutes)
"%GO%" build -trimpath -ldflags "-s -w" -o kuku.exe .
if errorlevel 1 (
  echo.
  echo Build failed - see the messages above.
  pause
  exit /b 1
)
echo.
echo Done! kuku.exe is ready in %~dp0
pause
