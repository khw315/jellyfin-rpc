# Zero-dependency Windows bootstrapper for Jellyfin-RPC.
# Usage: irm https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/install.ps1 | iex
$ErrorActionPreference = "Stop"

$InstallDir = Join-Path $env:LOCALAPPDATA "jellyfin-rpc"
$BinPath    = Join-Path $InstallDir "jellyfin-rpc.exe"
$Url        = "https://github.com/khw315/jellyfin-rpc/releases/latest/download/jellyfin-rpc.exe"

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

# Stop existing service if updating via bootstrapper
$WinSW = Join-Path $InstallDir "winsw.exe"
if (Test-Path $WinSW) { & $WinSW stop 2>$null | Out-Null }

Write-Host "Downloading $Url -> $BinPath"
Invoke-WebRequest -Uri $Url -OutFile $BinPath

& $BinPath install @args
