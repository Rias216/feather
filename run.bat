@echo off
setlocal EnableExtensions

rem  feather — double-click to run.
rem
rem  With no arguments this builds if it needs to and opens the window. Run it
rem  from a console with arguments to do anything else:
rem
rem      run.bat --tui                  stay in this console
rem      run.bat claude codex           two agents, side by side
rem      run.bat --tui -l grid claude codex gemini aider
rem
rem  Panes start in whichever directory you ran this from, so keep it on your
rem  PATH and call it from the project you are working on.

rem  Remember where the caller was; agents should start there, not here.
set "PROJECT=%CD%"
set "HERE=%~dp0"
set "EXE=%HERE%bin\feather.exe"

cd /d "%HERE%" || goto :fail

where go >nul 2>&1
if errorlevel 1 (
  rem  No toolchain. That is fine if it has already been built once.
  if exist "%EXE%" goto :launch
  echo.
  echo   feather needs Go to build the first time.
  echo   Install it from https://go.dev/dl/ and run this again.
  echo.
  pause
  exit /b 1
)

rem  Go's build cache makes this near-instant when nothing has changed, so
rem  there is no staleness check to get wrong.
rem  Release flags, measured 2026-10-15 on this repo (saves ~6.3MB, ~26%%,
rem  23.6MB -> 17.3MB): -s strips the symbol table,
rem  -w strips DWARF, -trimpath drops local paths for reproducible builds.
rem  Warm rebuild stays ~3s, so everyday double-click builds pay no speed
rem  cost. Plain `go build ./...` remains the path when you need symbols
rem  (Delve, `go tool nm`). Falls back to a plain build if the flagged
rem  build fails (e.g. an old toolchain).
echo   Building feather...
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%HERE%scripts\build-native.ps1"
if errorlevel 1 exit /b 1
rem  Production mode also disables the WebView SDK's development menus.
go build -tags production -trimpath -ldflags="-s -w" -o "bin\feather.exe" ./cmd/feather
if errorlevel 1 (
  echo   Stripped build failed, retrying with a plain build...
  go build -tags production -o "bin\feather.exe" ./cmd/feather
)
if errorlevel 1 (
  echo.
  echo   Build failed. The errors are above.
  echo.
  pause
  exit /b 1
)

:launch
cd /d "%PROJECT%" || goto :fail

if "%~1"=="" (
  rem  Double-clicked: open the window and let this console close behind it.
  start "" "%EXE%" --gui
  exit /b 0
)

rem  Called with arguments: run here, in this console, and keep the exit code.
rem  Window mode (--gui) detaches itself from the calling console and
rem  returns at once, like the double-click above; set FEATHER_DETACHED=1 to
rem  keep it attached instead.
"%EXE%" %*
exit /b %ERRORLEVEL%

:fail
echo   Could not enter the feather directory.
pause
exit /b 1
