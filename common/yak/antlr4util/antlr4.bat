@echo off
REM Unified ANTLR 4 Go codegen entrypoint for yaklang (Windows).
REM Automatically verifies @parser::adaptivePredict bindings and refreshes
REM common/yak/antlr4util/seeddfa/assets/<lang>.dfa.zst when regenerating any
REM seeded grammar (C, C++, C#, Go, Java, Kotlin, Rust).
REM Set YAK_SKIP_SEED_DFA=1 to skip Seed DFA regeneration during local edits.
setlocal
set "SCRIPT_DIR=%~dp0"
for %%I in ("%SCRIPT_DIR%..\..\..") do set "REPO_ROOT=%%~fI"
set "THIRDPARTY_DIR=%SCRIPT_DIR%..\antlr4thirdparty"
set "TEMPLATES_DIR=%THIRDPARTY_DIR%\templates"
set "JAR=%THIRDPARTY_DIR%\antlr-4.13.2-complete.jar"

if not exist "%JAR%" (
  echo antlr4: missing jar: %JAR% 1>&2
  exit /b 1
)

java -cp "%TEMPLATES_DIR%;%JAR%" org.antlr.v4.Tool %*
if errorlevel 1 exit /b %ERRORLEVEL%

setlocal EnableDelayedExpansion
set "GO_OUTPUT=."
set "PREV_ARG="
set "VERIFY_PREDICTION=0"
set "SEED_LANGS="

for %%A in (%*) do (
  if "!PREV_ARG!"=="-o" set "GO_OUTPUT=%%~A"
  if /I "%%~xA"==".g4" (
    if exist "%%~A" (
      findstr /R /C:"@parser::adaptivePredict" "%%~A" >nul 2>&1
      if not errorlevel 1 set "VERIFY_PREDICTION=1"
    )
    set "G4_NAME=%%~nxA"
    if /I "!G4_NAME!"=="CLexer.g4" call :add_lang c
    if /I "!G4_NAME!"=="CParser.g4" call :add_lang c
    if /I "!G4_NAME!"=="CPPLexer.g4" call :add_lang cpp
    if /I "!G4_NAME!"=="CPPParser.g4" call :add_lang cpp
    if /I "!G4_NAME!"=="CSharpLexer.g4" call :add_lang csharp
    if /I "!G4_NAME!"=="CSharpParser.g4" call :add_lang csharp
    if /I "!G4_NAME!"=="GoLexer.g4" call :add_lang golang
    if /I "!G4_NAME!"=="GoParser.g4" call :add_lang golang
    if /I "!G4_NAME!"=="JavaLexer.g4" call :add_lang java
    if /I "!G4_NAME!"=="JavaParser.g4" call :add_lang java
    if /I "!G4_NAME!"=="KotlinLexer.g4" call :add_lang kotlin
    if /I "!G4_NAME!"=="KotlinParser.g4" call :add_lang kotlin
    if /I "!G4_NAME!"=="RustLexer.g4" call :add_lang rust
    if /I "!G4_NAME!"=="RustParser.g4" call :add_lang rust
  )
  set "PREV_ARG=%%~A"
)

if "!VERIFY_PREDICTION!"=="1" (
  pushd "!GO_OUTPUT!" || exit /b 1
  go test -count=1 -run "^TestFastPredictionBinding$" .
  set "TEST_ERR=!ERRORLEVEL!"
  popd
  if not "!TEST_ERR!"=="0" exit /b !TEST_ERR!
)

if defined SEED_LANGS if not "%YAK_SKIP_SEED_DFA%"=="1" (
  echo antlr4: refreshing embedded Seed DFA assets for: !SEED_LANGS! ^(set YAK_SKIP_SEED_DFA=1 to skip^)
  pushd "%REPO_ROOT%" || exit /b 1
  go test -count=1 -run "^TestGenerateSeedDFA$" ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang="!SEED_LANGS!"
  set "SEED_ERR=!ERRORLEVEL!"
  popd
  if not "!SEED_ERR!"=="0" exit /b !SEED_ERR!
)

exit /b 0

:add_lang
echo ,!SEED_LANGS!, | findstr /I /C:",%~1," >nul 2>&1
if errorlevel 1 (
  if defined SEED_LANGS (
    set "SEED_LANGS=!SEED_LANGS!,%~1"
  ) else (
    set "SEED_LANGS=%~1"
  )
)
goto :eof
