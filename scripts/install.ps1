# 喵宠 (MeowPet) Windows PowerShell 一键安装脚本
$ErrorActionPreference = "Stop"

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = Resolve-Path (Join-Path $ScriptDir "..")

if (-not (Get-Command node -ErrorAction SilentlyContinue)) {
  Write-Error "[喵宠安装提示] 未检测到 Node.js 运行环境，请先安装 Node.js 18 或更高版本。"
  exit 1
}

$NodeMajor = [int](& node -p "process.versions.node.split('.')[0]")
if ($NodeMajor -lt 18) {
  Write-Error "[喵宠安装提示] 当前 Node.js 主版本为 $NodeMajor，请升级至 18 或更高版本。"
  exit 1
}

$InstallerPath = Join-Path $RepoRoot "cli\install.mjs"
if ($args.Count -eq 0) {
  & node $InstallerPath --client auto
} else {
  & node $InstallerPath @args
}

$MeowHomeDir = if ($env:MEOW_PET_HOME) { $env:MEOW_PET_HOME } else { Join-Path $HOME ".meow-pet" }
$LaunchScript = Join-Path $RepoRoot "windows\launch.ps1"
Write-Host ""
Write-Host "喵宠安装已完成："
Write-Host "  1. 私有猫包目录：$MeowHomeDir\packs\（内置示范模板「大黑」已就绪，已有私人猫包受保护）"
Write-Host "  2. 启动轻量桌宠：powershell -ExecutionPolicy Bypass -File `"$LaunchScript`""
Write-Host "  3. 按需浏览器工坊：启动后在浏览器打开本地工坊地址 /workshop"
