#!/usr/bin/env pwsh
<#
build.ps1 - 当前项目（project_manager）构建 / 清理脚本（Windows / PowerShell 版本）

与 build.sh 功能对齐：
  build      编译当前项目，生成可执行产物到 output/<mode>/bin/pm.exe
  rebuild    先清理再编译
  clean      清除当前项目生成的产物（可执行文件 + build 目录）
  clean-all  清空整个产物目录 output/ 与 build/
  test       运行单元测试
  run        编译后运行 pm（多余参数透传给 pm）
  thirdparty 只编译并打包 third_party/ 下的内置第三方包
#>
[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [string]$Command = "build",

    [Alias("r")]
    [switch]$Release,

    [string]$Output = "",

    [switch]$Online,

    [switch]$NoThirdparty,

    [Alias("h")]
    [switch]$Help,

    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$ExtraArgs
)

$ErrorActionPreference = "Stop"

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$GoDir = Join-Path $ScriptDir "go"
$BinName = "pm"
$Mode = if ($Release) { "release" } else { "debug" }

if (-not $Output) {
    $Output = Join-Path $ScriptDir "output"
} elseif (-not [System.IO.Path]::IsPathRooted($Output)) {
    $Output = Join-Path $ScriptDir $Output
}
$Output = $Output.TrimEnd('\', '/')
if (-not $Output -or $Output -eq [System.IO.Path]::GetPathRoot($Output)) {
    Write-Host "[FAIL] 非法的产物目录: '$Output'" -ForegroundColor Red
    exit 2
}

$BinDir = Join-Path (Join-Path $Output $Mode) "bin"
$BinPath = Join-Path $BinDir "$BinName.exe"
$BuildDir = Join-Path $ScriptDir "build"
$ThirdPartyDir = Join-Path $ScriptDir "third_party"
$BuiltinDir = Join-Path (Join-Path $GoDir "core") "builtin"

function Write-Info([string]$msg) { Write-Host "[INFO] $msg" -ForegroundColor Cyan }
function Write-Ok([string]$msg) { Write-Host "[ OK ] $msg" -ForegroundColor Green }
function Write-WarnMsg([string]$msg) { Write-Host "[WARN] $msg" -ForegroundColor Yellow }
function Write-Err([string]$msg) { Write-Host "[FAIL] $msg" -ForegroundColor Red }

function Show-Usage {
    Write-Host @"
project_manager 构建脚本（PowerShell）

用法:
  .\build.ps1 [command] [-Release] [-Online] [-NoThirdparty] [-Output DIR] [extra...]

命令:
  build        构建当前项目（默认）
  rebuild      先清理再构建
  clean        清除当前项目生成的产物
  clean-all    清空整个 output/ 与 build/ 目录
  thirdparty   只编译并打包 third_party/ 下的内置第三方包
  test         运行单元测试
  run          构建后运行 pm，额外参数透传给 pm
  help         显示本帮助

选项:
  -Release / -r       release 模式（-s -w 剥离符号）；默认 debug
  -Online             允许联网拉取 Go 依赖（默认离线 GOPROXY=off）
  -NoThirdparty       构建时跳过内置第三方包
  -Output DIR         指定产物根目录（默认 ./output）

产物路径:
  <output>/<mode>/bin/pm.exe
"@
}

function Require-Go {
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
        Write-Err "未找到 go 命令，请先安装 Go 工具链"
        exit 1
    }
    if (-not (Test-Path (Join-Path $GoDir "go.mod"))) {
        Write-Err "未找到 $GoDir\go.mod（请把本脚本放在仓库根目录）"
        exit 1
    }
}

function Set-GoEnv {
    Require-Go
    if ($Online) {
        Write-Info "联网模式：使用 Go 默认代理"
    } else {
        $env:GOPROXY = "off"
        Write-Info "GOPROXY=off（离线构建；如需联网请加 -Online）"
    }
}

function Invoke-Go {
    param([string[]]$GoArgs)
    Push-Location $GoDir
    try {
        & go @GoArgs
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    } finally {
        Pop-Location
    }
}

function Invoke-Thirdparty {
    Set-GoEnv
    if (-not (Test-Path $ThirdPartyDir)) {
        Write-WarnMsg "未找到 $ThirdPartyDir，跳过内置包"
        return
    }
    $specs = @(Get-ChildItem -Path $ThirdPartyDir -Directory -ErrorAction SilentlyContinue |
        Where-Object { Test-Path (Join-Path $_.FullName "pkg.json") })
    if ($specs.Count -eq 0) {
        Write-Info "third_party\ 下没有包，跳过内置包"
        return
    }
    Write-Info "构建内置第三方包: $($specs.Count) 个"
    Invoke-Go -GoArgs @("run", "./cmd/pkgtool", "-third-party", $ThirdPartyDir, "-out", $BuiltinDir)
}

function Invoke-Build {
    Set-GoEnv
    if ($NoThirdparty) {
        Write-Info "已跳过内置第三方包（-NoThirdparty）"
    } else {
        Invoke-Thirdparty
    }
    Write-Info "构建模式: $Mode"
    Write-Info "源码目录: $GoDir"
    Write-Info "产物路径: $BinPath"
    New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
    $goArgs = @("build", "-o", $BinPath)
    if ($Mode -eq "release") { $goArgs += @("-ldflags", "-s -w") }
    $goArgs += "./cmd"
    Invoke-Go -GoArgs $goArgs
    Write-Ok "构建完成: $BinPath"
}

function Clear-ThirdpartyArtifacts {
    foreach ($p in @(
        (Join-Path $BuiltinDir "index.json"),
        (Join-Path $BuiltinDir "packages"),
        (Join-Path $BuiltinDir "sources"),
        (Join-Path $BuiltinDir ".stamps")
    )) {
        if (Test-Path $p) {
            Remove-Item -Recurse -Force $p
            Write-Info "已删除内置包产物 $p"
        }
    }
    if (Test-Path $ThirdPartyDir) {
        Get-ChildItem -Path $ThirdPartyDir -Directory -Recurse -ErrorAction SilentlyContinue |
            Where-Object { $_.Name -eq "build" } |
            ForEach-Object {
                Remove-Item -Recurse -Force $_.FullName
                Write-Info "已删除第三方构建目录 $($_.FullName)"
            }
    }
}

function Invoke-Clean {
    $removed = $false
    foreach ($m in @("debug", "release")) {
        $bin = Join-Path (Join-Path (Join-Path $Output $m) "bin") "$BinName.exe"
        if (Test-Path $bin) {
            Remove-Item -Force $bin
            Write-Info "已删除产物 $bin"
            $removed = $true
        }
    }
    if (Test-Path $BuildDir) {
        Remove-Item -Recurse -Force $BuildDir
        Write-Info "已删除构建目录 $BuildDir"
        $removed = $true
    }
    Clear-ThirdpartyArtifacts
    if ($removed) { Write-Ok "清理完成" } else { Write-WarnMsg "没有找到需要清理的产物" }
}

function Invoke-CleanAll {
    if (Test-Path $Output) {
        Remove-Item -Recurse -Force $Output
        Write-Ok "已清空产物目录 $Output"
    } else {
        Write-WarnMsg "$Output 不存在，跳过"
    }
    if (Test-Path $BuildDir) {
        Remove-Item -Recurse -Force $BuildDir
        Write-Ok "已删除构建目录 $BuildDir"
    } else {
        Write-WarnMsg "$BuildDir 不存在，跳过"
    }
}

function Invoke-Test {
    Set-GoEnv
    Write-Info "运行测试: go test ./... -count=1"
    Invoke-Go -GoArgs @("test", "./...", "-count=1")
    Write-Ok "测试通过"
}

function Invoke-Run {
    Invoke-Build
    Write-Info ("执行: $BinName " + ($ExtraArgs -join " "))
    if ($ExtraArgs -and $ExtraArgs.Count -gt 0) {
        & $BinPath @ExtraArgs
    } else {
        & $BinPath
    }
}

if ($Help) { $Command = "help" }

switch ($Command.ToLower()) {
    "build"      { Invoke-Build }
    "rebuild"    { Invoke-Clean; Invoke-Build }
    "clean"      { Invoke-Clean }
    "clean-all"  { Invoke-CleanAll }
    "test"       { Invoke-Test }
    "thirdparty" { Invoke-Thirdparty }
    "run"        { Invoke-Run }
    "help"       { Show-Usage }
    default {
        Write-Err "未知命令: $Command"
        Show-Usage
        exit 2
    }
}
