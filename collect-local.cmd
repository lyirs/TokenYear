@echo off
setlocal
if exist "%~dp0dist\TokenYear.exe" (
  start "" "%~dp0dist\TokenYear.exe"
  exit /b
)
echo Download the TokenYear Windows release and double-click TokenYear.exe.
echo You can also open index.html to import files without scanning local apps.
pause
endlocal
