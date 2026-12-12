# AURUM Android - Public Alpha v0.1.1 candidate

Network: aurum-testnet-2
Application ID: org.aurum.mobile.testnet2
Architecture: ARM64
Minimum Android API: 26

## Build

Use the versions recorded in TOOLCHAIN.txt.
Install the matching Android SDK, NDK, JDK and Go tools.

Install gomobile and gobind at the pinned version:

    go install golang.org/x/mobile/cmd/gomobile@v0.0.0-20261117202452-47699113848a
    go install golang.org/x/mobile/cmd/gobind@v0.0.0-20261117202452-47699113848a

Configure ANDROID_HOME and ANDROID_NDK_HOME.

From the android directory in PowerShell:

    $flags = (Get-Content network-public-alpha.json -Raw | ConvertFrom-Json).go_linker_flags -join " "
    New-Item -ItemType Directory -Force app/libs | Out-Null
    Push-Location engine
    go test -short -count=1 ./...
    gomobile bind -target=android/arm64 -androidapi=26 -ldflags $flags -o ../app/libs/aurum.aar ./mobile
    Pop-Location
    .\\gradlew.bat :app:assembleRelease

Sign the resulting APK with your own Android release key.
The official AURUM release signing key is not distributed.

## Limitations

Experimental testnet software, not for real funds.
The mobile wallet relies on the configured HTTPS API.
It is not an independently validating full node.
The chat uses the configured circuit relay and directory.
Android reconnection may take time after an app restart.
One external SDK fixture test was skipped during the build.
Independent third-party testing remains incomplete.

See third-party-licenses for dependency attribution.
