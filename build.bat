@echo off
rem Builds ClearTestFlow.exe (the window; "ClearTestFlow.exe -mcp" is the MCP server for AI assistants).
cd /d "%~dp0"
set GO="C:\Program Files\Go\bin\go.exe"
pushd web
if not exist node_modules call npm install
call npm run build || (popd & exit /b 1)
popd
rem Embed the app icon and version info (winres\winres.json, assets\logo.ico) as rsrc_windows_amd64.syso.
%GO% run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64 || exit /b 1
%GO% build -trimpath -ldflags "-H windowsgui -s -w" -o ClearTestFlow.exe . || exit /b 1
echo Built %CD%\ClearTestFlow.exe
