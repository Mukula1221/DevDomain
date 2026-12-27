@echo off
rem DevDomain on Windows. The real work is in scripts\devdomain.ps1.
powershell -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\devdomain.ps1" %*
exit /b %ERRORLEVEL%
