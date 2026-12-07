@echo off
setlocal
cd /d "%~dp0"
set CSC=%WINDIR%\Microsoft.NET\Framework64\v4.0.30319\csc.exe
if not exist "%CSC%" set CSC=%WINDIR%\Microsoft.NET\Framework\v4.0.30319\csc.exe
"%CSC%" /nologo /target:winexe /optimize+ /platform:anycpu /out:VectorDraw.exe ^
  /r:System.dll /r:System.Drawing.dll /r:System.Windows.Forms.dll VectorDraw.cs
if errorlevel 1 (echo. & echo BUILD FAILED & exit /b 1)
echo OK: VectorDraw.exe
