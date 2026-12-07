# Build instructions

Tested Go toolchain: 1.27.4.
Windows desktop: .NET Framework 4.8, x64.

Build from the respective module directory:

    go build -mod=readonly -trimpath -buildvcs=false ./cmd/aurumd

    go build -mod=readonly -trimpath -buildvcs=false ./cmd/aurum-identity

For chat and relay:

    go build -mod=readonly -trimpath -buildvcs=false .

Go release builds use CGO_ENABLED=0 and GOARCH=amd64 with the appropriate GOOS.

Desktop:

    dotnet build AurumDesktop.csproj -c Release

Directory tests:

    python -m unittest -v test_auto_publish

Explorer requires the AURUM_EXPLORER_RPC environment variable pointing to a trusted RPC endpoint.

Preserve go.mod, go.sum and local module replacements.
Fresh environments require dependency downloads.
Rebuilt desktop engine binaries must have their verified SHA256 pins reconciled before packaging. Never bypass integrity checks.

## Third-party library rebuilding

Users may rebuild against modified LGPL libraries using a separate source workspace and Go module replacements. Preserve the applicable license conditions and update verified integrity pins when packaging.

The current build was validated using a populated local dependency cache. Independent reproducibility is not claimed.
