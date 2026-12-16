param(
    [string]$Out = "build/mobile-dev",
    [string]$Platform = "android/arm64",
    [string]$Serial = "",
    [switch]$DebugBuild,
    [switch]$BuildOnly,
    [switch]$SkipBuild,
    [switch]$SkipResign
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

function Resolve-Jdk17Plus {
    $candidates = @(
        "C:\Program Files\Android\Android Studio\jbr",
        "$env:LOCALAPPDATA\Programs\Android Studio\jbr"
    )
    if ($env:JAVA_HOME) {
        $candidates += $env:JAVA_HOME
    }
    $candidates += @(
        Get-Item "$env:USERPROFILE\.jdks\*" -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName }
    )
    $candidates += @(
        Get-Item "C:\Program Files\Java\jdk-*" -ErrorAction SilentlyContinue | Sort-Object Name -Descending | ForEach-Object { $_.FullName }
    )

    foreach ($dir in ($candidates | Where-Object { $_ } | Select-Object -Unique)) {
        $java = Join-Path $dir "bin\java.exe"
        if (-not (Test-Path $java)) {
            continue
        }
        $verLine = (& $java -version 2>&1 | Select-Object -First 1) -as [string]
        if ($verLine -match '"(\d+)(?:\.(\d+))?') {
            $major = [int]$Matches[1]
            if ($major -ge 17) {
                return $dir
            }
        }
    }
    throw "No JDK 17+ found. Install Android Studio (JBR 21) or JDK 17+ and set JAVA_HOME."
}

function Resolve-ApkSigner {
    $sdkRoots = @($env:ANDROID_HOME, $env:ANDROID_SDK_ROOT, "$env:LOCALAPPDATA\Android\Sdk") |
        Where-Object { $_ -and (Test-Path $_) } | Select-Object -Unique
    foreach ($root in $sdkRoots) {
        $signer = Get-ChildItem (Join-Path $root "build-tools\*\apksigner.bat") -ErrorAction SilentlyContinue |
            Sort-Object FullName -Descending | Select-Object -First 1
        if ($signer) {
            return $signer.FullName
        }
    }
    return $null
}

function Resolve-AdbSerial([string]$Requested) {
    if ($Requested) {
        return $Requested
    }
    $lines = & adb devices 2>&1
    if ($LASTEXITCODE -ne 0) {
        throw "adb devices failed: $lines"
    }
    $online = @()
    foreach ($line in $lines) {
        if ($line -match '^(\S+)\s+device$') {
            $online += $Matches[1]
        }
    }
    if ($online.Count -eq 0) {
        throw "No online adb device found. Check 'adb devices'."
    }
    if ($online.Count -gt 1) {
        throw "Multiple online adb devices found ($($online -join ', ')). Pass -Serial <id>."
    }
    return $online[0]
}

$jdk = Resolve-Jdk17Plus
$env:JAVA_HOME = $jdk
$env:PATH = "$(Join-Path $jdk 'bin');$env:PATH"
Write-Host "Using JAVA_HOME: $jdk"

if (-not $SkipBuild) {
    $args = @("tool", "mygo", "build", "-platform", $Platform, "-o", $Out)
    if ($DebugBuild) {
        $args += "-debug"
    }
    Write-Host "Running: go $($args -join ' ')"
    & go @args
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
}

$apkDir = Join-Path $Out "android"
$apk = Get-ChildItem (Join-Path $apkDir "*.apk") -ErrorAction SilentlyContinue |
    Sort-Object LastWriteTime -Descending | Select-Object -First 1
if (-not $apk) {
    throw "No APK found under $apkDir"
}

if (-not $SkipResign) {
    $keystore = Join-Path $env:USERPROFILE ".android\debug.keystore"
    if (Test-Path $keystore) {
        $apksigner = Resolve-ApkSigner
        if (-not $apksigner) {
            throw "Found $keystore but could not locate apksigner.bat in Android SDK build-tools."
        }
        Write-Host "Re-signing $($apk.FullName) with $keystore"
        & $apksigner sign --ks $keystore --ks-pass pass:android --ks-key-alias androiddebugkey --key-pass pass:android $apk.FullName
        if ($LASTEXITCODE -ne 0) {
            exit $LASTEXITCODE
        }
    } else {
        Write-Warning "Local debug keystore not found at $keystore; keeping build signature."
    }
}

Write-Host "APK ready: $($apk.FullName)"
if ($BuildOnly) {
    exit 0
}

$target = Resolve-AdbSerial -Requested $Serial
Write-Host "Installing to $target ..."
& adb -s $target install -r $apk.FullName
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}
