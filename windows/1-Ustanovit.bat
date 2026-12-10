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

echo.
echo ==============================================
echo    Установка программы Qoldau
echo ==============================================
echo.
if not exist "qoldau.exe" (
  echo ОШИБКА: рядом нет файла qoldau.exe. Сначала распакуйте архив целиком.
  goto end
)
if not exist "%DST%" mkdir "%DST%"
sc query QoldauApp >nul 2>&1
if not errorlevel 1 (
  echo Останавливаю старую версию...
  sc stop QoldauApp >nul 2>&1
  timeout /t 5 /nobreak >nul
)
if /I not "%~dp0"=="%DST%\" (
  echo Копирую программу в %DST% ...
  copy /Y "qoldau.exe" "%DST%\qoldau.exe" >nul
  if errorlevel 1 (
    echo ОШИБКА: не получилось скопировать qoldau.exe. Возможно, его заблокировал антивирус.
    goto end
  )
  copy /Y "*.bat" "%DST%\" >nul
  copy /Y "INSTRUKCIYA.html" "%DST%\" >nul
)
sc query QoldauApp >nul 2>&1
if errorlevel 1 (
  echo Регистрирую службу Windows, чтобы программа запускалась сама при включении сервера...
  sc create QoldauApp binPath= "\"%DST%\qoldau.exe\"" start= auto DisplayName= "Qoldau Study App" >nul
  if errorlevel 1 (
    echo ОШИБКА: не получилось создать службу.
    goto end
  )
  sc description QoldauApp "Programma otdela ispolneniya Qoldau Study" >nul
)
rem папку с данными (база, документы, ключ шифрования) видят только система и администраторы
if not exist "%DST%\data" mkdir "%DST%\data"
icacls "%DST%\data" /inheritance:r /grant:r *S-1-5-18:(OI)(CI)F *S-1-5-32-544:(OI)(CI)F >nul 2>&1
rem программа сама перезапускается после обновления или сбоя
sc failure QoldauApp reset= 86400 actions= restart/5000/restart/5000/restart/30000 >nul
sc failureflag QoldauApp 1 >nul
echo Открываю порт 8080 в брандмауэре Windows...
netsh advfirewall firewall delete rule name="Qoldau" >nul 2>&1
netsh advfirewall firewall add rule name="Qoldau" dir=in action=allow protocol=TCP localport=8080 profile=any >nul
echo Запускаю программу...
sc start QoldauApp >nul 2>&1
timeout /t 4 /nobreak >nul
sc query QoldauApp | find "RUNNING" >nul
if errorlevel 1 (
  echo ОШИБКА: служба не запустилась. Откройте файл %DST%\data\log.txt и пришлите его.
  goto end
)
echo.
echo ГОТОВО! Программа установлена и работает.
"%DST%\qoldau.exe" address
echo Этот адрес сотрудники вводят в браузере (Chrome) на своих компьютерах.
echo Сейчас откроется программа на этом сервере.
start "" http://localhost:8080
:end
echo.
pause
