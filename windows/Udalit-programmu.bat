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

echo Будет удалена служба Qoldau. ДАННЫЕ (база, документы, копии) НЕ удаляются, они останутся в %DST%\data
set /p OK="Удалить службу? Напишите Y и нажмите Enter: "
if /I not "%OK%"=="Y" ( echo Отменено. & goto end )
sc stop QoldauApp >nul 2>&1
timeout /t 5 /nobreak >nul
sc delete QoldauApp
netsh advfirewall firewall delete rule name="Qoldau" >nul 2>&1
del "%PUBLIC%\Desktop\Qoldau.url" >nul 2>&1
echo Служба удалена.
:end
pause
