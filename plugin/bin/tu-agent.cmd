@echo off
rem tu-agent Windows launcher. Windows cannot execute the extensionless bash
rem shim next to this file, so the MCP server command
rem (${CLAUDE_PLUGIN_ROOT}/bin/tu-agent) resolves here instead. It locates Git
rem Bash and hands every argument to the shim, which stays the single place
rem that resolves, installs, and updates the real binary.
rem
rem Plain "bash" on PATH is not used: on machines with WSL it is the WSL
rem launcher, which cannot run a script addressed by a Windows path.
setlocal

set "TU_BASH="
if defined CLAUDE_CODE_GIT_BASH_PATH if exist "%CLAUDE_CODE_GIT_BASH_PATH%" set "TU_BASH=%CLAUDE_CODE_GIT_BASH_PATH%"
rem git.exe lives in <Git>\cmd; bash.exe in <Git>\bin.
if not defined TU_BASH for /f "delims=" %%G in ('where git 2^>nul') do if not defined TU_BASH if exist "%%~dpG..\bin\bash.exe" set "TU_BASH=%%~dpG..\bin\bash.exe"
if not defined TU_BASH if exist "%ProgramFiles%\Git\bin\bash.exe" set "TU_BASH=%ProgramFiles%\Git\bin\bash.exe"
if not defined TU_BASH if exist "%LocalAppData%\Programs\Git\bin\bash.exe" set "TU_BASH=%LocalAppData%\Programs\Git\bin\bash.exe"

if not defined TU_BASH (
  echo tu-agent: Git Bash not found. Install Git for Windows, or set CLAUDE_CODE_GIT_BASH_PATH to bash.exe. 1>&2
  exit /b 127
)

set "TU_SHIM=%~dp0tu-agent"
set "TU_SHIM=%TU_SHIM:\=/%"
"%TU_BASH%" "%TU_SHIM%" %*
exit /b %ERRORLEVEL%
