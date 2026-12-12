@echo off
setlocal
pushd "%~dp0" || exit /b 1
if not defined GAMETON_CONNECT_IP set "GAMETON_CONNECT_IP=31.172.67.185"
if not exist ".run\GameTon.exe" (
    echo GameTon.exe is missing from .run.
    if "%~1"=="" pause
    popd
    exit /b 1
)
".run\GameTon.exe" %*
set "GAME_EXIT=%errorlevel%"
popd
if not "%GAME_EXIT%"=="0" if "%~1"=="" pause
exit /b %GAME_EXIT%
