@echo off
rem Windows wrapper for scripts/test.sh (same pattern as release.bat):
rem   scripts\test.bat                            -> all default packages
rem   scripts\test.bat -p ./internal/sip/        -> single package
rem   scripts\test.bat -p ./internal/sip/ -- -run TestDialUsesDomainAndDeclaredIP -v
rem
rem Why the wrapper exists: test binaries must live at a FIXED path
rem (repo\.testbin\<pkg>.test.exe). Run "go test" directly on Windows and every
rem run links into a brand-new %TEMP%\go-build*\b001\ directory, which Windows
rem Firewall treats as a new program and prompts for again.
setlocal

rem Go writes UTF-8; the default console code page (936) renders it as mojibake.
chcp 65001 >nul

set "BASH="
if exist "%ProgramFiles%\Git\bin\bash.exe" set "BASH=%ProgramFiles%\Git\bin\bash.exe"
if not defined BASH if exist "%ProgramFiles(x86)%\Git\bin\bash.exe" set "BASH=%ProgramFiles(x86)%\Git\bin\bash.exe"
if not defined BASH if exist "%LOCALAPPDATA%\Programs\Git\bin\bash.exe" set "BASH=%LOCALAPPDATA%\Programs\Git\bin\bash.exe"
if not defined BASH for %%b in (bash.exe) do if not defined BASH set "BASH=%%~$PATH:b"
if not defined BASH goto :nobash

set "SCRIPT=%~dp0test.sh"
set "SCRIPT=%SCRIPT:\=/%"
"%BASH%" -lc "exec '%SCRIPT%' %*"
if errorlevel 1 goto :err
exit /b 0

:nobash
echo bash.exe not found. Install Git for Windows (bundles git-bash) or put bash.exe on PATH.
exit /b 1

:err
echo Tests failed.
exit /b 1