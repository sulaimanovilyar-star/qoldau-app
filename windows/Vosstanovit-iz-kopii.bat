@echo off
chcp 65001 >nul
net session >nul 2>&1
if errorlevel 1 (
  echo Нужны права администратора. Нажмите «Да» в появившемся окне.
  powershell -NoProfile -ExecutionPolicy Bypass -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
  exit /b
)
cd /d "%~dp0"
set "DST=C:\Qoldau"

echo ВОССТАНОВЛЕНИЕ ИЗ РЕЗЕРВНОЙ КОПИИ
echo Программа будет остановлена на время восстановления.
echo.
sc stop QoldauApp >nul 2>&1
timeout /t 5 /nobreak >nul
"%DST%\qoldau.exe" restore
echo.
echo Запускаю программу...
sc start QoldauApp >nul 2>&1
pause
