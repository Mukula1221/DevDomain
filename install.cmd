@echo off
rem Double-click to install DevDomain. The real work is in scripts\devdomain.ps1.
call "%~dp0devdomain.cmd" install
if errorlevel 1 pause
