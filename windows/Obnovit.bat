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

echo Обновление программы Qoldau
if not exist "qoldau.exe" ( echo ОШИБКА: рядом нет нового qoldau.exe & goto end )
if /I "%~dp0"=="%DST%\" ( echo Запускайте этот файл из папки с НОВОЙ версией, а не из %DST%. & goto end )
if not exist "%DST%\qoldau.exe" ( echo Программа ещё не установлена. Запустите 1-Ustanovit.bat & goto end )
echo Останавливаю программу...
sc stop QoldauApp >nul 2>&1
timeout /t 5 /nobreak >nul
for /f %%i in ('powershell -NoProfile -Command "Get-Date -Format yyyy-MM-dd_HH-mm"') do set TS=%%i
echo Сохраняю копию базы перед обновлением в %DST%\data\before-update-%TS% ...
mkdir "%DST%\data\before-update-%TS%" >nul 2>&1
copy /Y "%DST%\data\qoldau.db*" "%DST%\data\before-update-%TS%\" >nul
copy /Y "%DST%\qoldau.exe" "%DST%\qoldau.old.exe" >nul
copy /Y "qoldau.exe" "%DST%\qoldau.exe" >nul
if errorlevel 1 ( echo ОШИБКА копирования, возвращаю старую версию & copy /Y "%DST%\qoldau.old.exe" "%DST%\qoldau.exe" >nul )
copy /Y "*.bat" "%DST%\" >nul
copy /Y "INSTRUKCIYA.html" "%DST%\" >nul
sc start QoldauApp >nul 2>&1
timeout /t 4 /nobreak >nul
sc query QoldauApp | find "RUNNING" >nul
if errorlevel 1 (
  echo Новая версия не запустилась, возвращаю старую...
  copy /Y "%DST%\qoldau.old.exe" "%DST%\qoldau.exe" >nul
  sc start QoldauApp >nul 2>&1
  echo Старая версия снова работает. Пришлите файл %DST%\data\log.txt
  goto end
)
echo ГОТОВО! Работает версия:
"%DST%\qoldau.exe" version
:end
pause
