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

sc stop QoldauApp
echo Программа остановлена. Сотрудники не смогут ей пользоваться, пока вы не запустите Zapustit.bat
pause
