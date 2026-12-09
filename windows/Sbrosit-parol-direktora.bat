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

echo После сброса откройте программу в браузере на этом сервере: она попросит задать новый пароль директора.
set /p OK="Сбросить пароль директора? Напишите Y и нажмите Enter: "
if /I not "%OK%"=="Y" ( echo Отменено. & goto end )
"%DST%\qoldau.exe" reset-director
start "" http://localhost:8080
:end
pause
