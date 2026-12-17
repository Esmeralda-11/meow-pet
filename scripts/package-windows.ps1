# 构建完全自包含的 Windows 免安装单文件版 MeowPet.exe 与绿色发布包（统一 Go 原生引擎 + 多分辨率 PE 图标 + Per-Monitor DPI v2 清单）
param(
  [string]$OutDir = "",
  [string]$Arch = ""
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = (Resolve-Path (Join-Path $ScriptDir "..")).Path

if ([string]::IsNullOrWhiteSpace($OutDir)) {
  $OutDir = Join-Path $RepoRoot "dist\windows"
} elseif (-not [System.IO.Path]::IsPathRooted($OutDir)) {
  $OutDir = Join-Path $RepoRoot $OutDir
}

$RawArch = if (-not [string]::IsNullOrWhiteSpace($Arch)) {
  $Arch.Trim()
} elseif (-not [string]::IsNullOrWhiteSpace($env:MEOW_WIN_ARCH)) {
  $env:MEOW_WIN_ARCH.Trim()
} else {
  "amd64"
}
$GoArch = switch ($RawArch.ToLowerInvariant()) {
  "x64"    { "amd64" }
  "x86_64" { "amd64" }
  default  { $RawArch.ToLowerInvariant() }
}
$ZipArchLabel = if ($GoArch -eq "amd64") { "x64" } else { $GoArch }

$RawVersion = if ([string]::IsNullOrWhiteSpace($env:MEOW_APP_VERSION)) { "2.0.0" } else { $env:MEOW_APP_VERSION.Trim() }
$AppVersion = $RawVersion -replace '^[vV]', ''
if ([string]::IsNullOrWhiteSpace($AppVersion)) {
  $AppVersion = "2.0.0"
}
if ($AppVersion -notmatch '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$') {
  throw "[MeowPet] 错误：非法版本号 MEOW_APP_VERSION=$RawVersion（须形如 2.0.0 或 2.1.0-beta.1）"
}

Write-Host "[MeowPet] 1/5 准备嵌入式模板、极简工坊、紧裁切图标与 Windows 清单 (v$AppVersion)..."
$env:MEOW_APP_VERSION = $AppVersion
& node (Join-Path $RepoRoot "scripts\prepare-desktop-embed.mjs")
if ($LASTEXITCODE -ne 0) {
  throw "[MeowPet] prepare-desktop-embed.mjs 执行失败 (exit=$LASTEXITCODE)"
}

Write-Host "[MeowPet] 2/5 生成多分辨率 Windows 图标 (256/64/48/32/16)..."
try {
  Add-Type -AssemblyName System.Drawing -ErrorAction SilentlyContinue
} catch {
  # PowerShell 7 下按需继续加载 System.Drawing.Common
}
if (-not ("System.Drawing.Bitmap" -as [type])) {
  Add-Type -AssemblyName System.Drawing.Common -ErrorAction Stop
}

$WinresDir = Join-Path $RepoRoot "desktop\winres"
$IconSrcPath = Join-Path $WinresDir "app-icon-src.png"
if (-not (Test-Path -LiteralPath $IconSrcPath)) {
  throw "[MeowPet] 未找到紧裁切源图标: $IconSrcPath"
}

$SrcImg = [System.Drawing.Image]::FromFile($IconSrcPath)
try {
  foreach ($Sz in @(256, 64, 48, 32, 16)) {
    $Bmp = New-Object System.Drawing.Bitmap($Sz, $Sz)
    try {
      $Gfx = [System.Drawing.Graphics]::FromImage($Bmp)
      try {
        $Gfx.CompositingQuality = [System.Drawing.Drawing2D.CompositingQuality]::HighQuality
        $Gfx.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
        $Gfx.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
        $Gfx.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
        $Gfx.DrawImage($SrcImg, 0, 0, $Sz, $Sz)
      } finally {
        $Gfx.Dispose()
      }
      $IconOutPath = Join-Path $WinresDir "icon-$Sz.png"
      $Bmp.Save($IconOutPath, [System.Drawing.Imaging.ImageFormat]::Png)
    } finally {
      $Bmp.Dispose()
    }
  }
} finally {
  $SrcImg.Dispose()
}

Write-Host "[MeowPet] 3/5 使用 go-winres 生成 PE 资源对象 (.syso：多尺寸图标 + Per-Monitor DPI v2 清单)..."
$GoBinDir = (& go env GOPATH).Trim()
if (-not [string]::IsNullOrWhiteSpace($GoBinDir)) {
  $GoBinPath = Join-Path $GoBinDir "bin"
  if ((Test-Path -LiteralPath $GoBinPath) -and (($env:PATH -split ';') -notcontains $GoBinPath)) {
    $env:PATH = "$GoBinPath;$env:PATH"
  }
}
if (-not (Get-Command go-winres -ErrorAction SilentlyContinue)) {
  & go install github.com/tc-hib/go-winres@v0.3.3
  if ($LASTEXITCODE -ne 0) {
    throw "[MeowPet] 安装 go-winres 失败 (exit=$LASTEXITCODE)"
  }
  $GoBinDir = (& go env GOPATH).Trim()
  if (-not [string]::IsNullOrWhiteSpace($GoBinDir)) {
    $GoBinPath = Join-Path $GoBinDir "bin"
    if (($env:PATH -split ';') -notcontains $GoBinPath) {
      $env:PATH = "$GoBinPath;$env:PATH"
    }
  }
}

$DesktopDir = Join-Path $RepoRoot "desktop"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$OutDir = (Resolve-Path -LiteralPath $OutDir).Path
$ExePath = Join-Path $OutDir "MeowPet.exe"

Push-Location $DesktopDir
try {
  Get-ChildItem -Path $DesktopDir -Filter "rsrc_windows_*.syso" -ErrorAction SilentlyContinue | Remove-Item -Force
  & go-winres make --in winres/winres.json --arch $GoArch
  if ($LASTEXITCODE -ne 0) {
    throw "[MeowPet] go-winres 生成 .syso 失败 (exit=$LASTEXITCODE)"
  }
  $SysoFiles = @(Get-ChildItem -Path $DesktopDir -Filter "rsrc_windows_*.syso" -ErrorAction SilentlyContinue)
  if ($SysoFiles.Count -eq 0) {
    throw "[MeowPet] 未检测到生成的 rsrc_windows_*.syso 资源文件"
  }

  Write-Host "[MeowPet] 4/5 编译 Windows 原生单文件可执行程序 ($GoArch, v$AppVersion)..."
  $env:CGO_ENABLED = "0"
  $env:GOOS = "windows"
  $env:GOARCH = $GoArch
  $GoLdflags = "-H=windowsgui -s -w -X main.AppVersion=$AppVersion"
  & go build -trimpath -ldflags="$GoLdflags" -o $ExePath .
  if ($LASTEXITCODE -ne 0) {
    throw "[MeowPet] go build 编译失败 (exit=$LASTEXITCODE)"
  }
} finally {
  Pop-Location
}

if (-not (Test-Path -LiteralPath $ExePath)) {
  throw "[MeowPet] 编译后未找到可执行文件: $ExePath"
}

Write-Host "[MeowPet] 5/5 组装绿色发布目录并打包校验压缩包..."
$StagePkgDir = Join-Path $RepoRoot "dist\windows-pkg\MeowPet"
& node (Join-Path $RepoRoot "scripts\stage-windows-package.mjs") $ExePath $StagePkgDir
if ($LASTEXITCODE -ne 0) {
  throw "[MeowPet] stage-windows-package.mjs 组装失败 (exit=$LASTEXITCODE)"
}

$ZipName = "MeowPet-Windows-$ZipArchLabel.zip"
$ZipPath = Join-Path $OutDir $ZipName
if (Test-Path -LiteralPath $ZipPath) {
  Remove-Item -LiteralPath $ZipPath -Force
}
Compress-Archive -Path $StagePkgDir -DestinationPath $ZipPath -Force

$ZipItem = Get-Item -LiteralPath $ZipPath
if ($ZipItem.Length -lt 2000000) {
  throw "[MeowPet] Windows 压缩包体积异常偏小: $($ZipItem.Length) bytes"
}

Add-Type -AssemblyName System.IO.Compression.FileSystem
$Archive = [System.IO.Compression.ZipFile]::OpenRead($ZipItem.FullName)
try {
  $EntryNames = @($Archive.Entries | ForEach-Object { $_.FullName -replace '\\', '/' })
} finally {
  $Archive.Dispose()
}
if (-not ($EntryNames -contains "MeowPet/MeowPet.exe")) {
  throw "[MeowPet] 压缩包缺少 MeowPet/MeowPet.exe"
}
if (-not ($EntryNames -contains "MeowPet/README-CN.txt")) {
  throw "[MeowPet] 压缩包缺少 MeowPet/README-CN.txt"
}

Write-Host "[MeowPet] Windows 打包与自检完成:"
Get-Item -LiteralPath $ExePath, $ZipPath | Select-Object Name, Length, FullName
