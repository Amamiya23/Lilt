param(
    [string]$Out = "build/mobile-dev",
    [string]$Platform = "android/arm64",
    [string]$Serial = "",
    [string]$ReleaseCredentials = "",
    [switch]$UseDebugKey,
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

function Read-SigningCredentials([string]$CredPath) {
    $map = @{}
    foreach ($line in Get-Content $CredPath) {
        if ($line -match '^\s*([^:=]+?)\s*[:=]\s*(.+?)\s*$') {
            $map[$Matches[1].Trim()] = $Matches[2].Trim()
        }
    }
    return $map
}

if (-not $SkipResign) {
    $defaultReleaseCreds = Join-Path $env:USERPROFILE ".android\lilt-release-credentials.txt"
    $defaultReleaseKs = Join-Path $env:USERPROFILE ".android\lilt-release.jks"
    $credFile = if ($ReleaseCredentials) { $ReleaseCredentials } else { $defaultReleaseCreds }

    if (-not $UseDebugKey -and (Test-Path $credFile)) {
        $creds = Read-SigningCredentials $credFile
        $keystore = if ($creds.ContainsKey("Keystore")) { $creds["Keystore"] } else { $defaultReleaseKs }
        $alias = $creds["Alias"]
        $storePass = $creds["StorePassword"]
        $keyPass = if ($creds.ContainsKey("KeyPassword")) { $creds["KeyPassword"] } else { $storePass }
        if (-not (Test-Path $keystore)) {
            throw "Release keystore not found at $keystore (referenced by $credFile)."
        }
        if (-not $alias -or -not $storePass) {
            throw "Release credentials file $credFile is missing Alias or StorePassword."
        }
        $apksigner = Resolve-ApkSigner
        if (-not $apksigner) {
            throw "Found $keystore but could not locate apksigner.bat in Android SDK build-tools."
        }
        Write-Host "Re-signing $($apk.FullName) with release keystore $keystore (alias: $alias)"
        $env:LILT_KS_PASS = $storePass
        $env:LILT_KEY_PASS = $keyPass
        try {
            & $apksigner sign --ks $keystore --ks-key-alias $alias --ks-pass env:LILT_KS_PASS --key-pass env:LILT_KEY_PASS $apk.FullName
            if ($LASTEXITCODE -ne 0) {
                exit $LASTEXITCODE
            }
        } finally {
            Remove-Item Env:\LILT_KS_PASS -ErrorAction SilentlyContinue
            Remove-Item Env:\LILT_KEY_PASS -ErrorAction SilentlyContinue
        }
    } else {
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
            Write-Warning "Local keystore not found; keeping build signature."
        }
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
