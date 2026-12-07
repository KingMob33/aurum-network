# Build instructions

## Toolchain

Validated development environment:

- Go 1.27.4.
- .NET SDK 10.0.404.
- .NET Framework 4.8 targeting support.
- Windows x64.
- Python for directory tests.

Use a separate working copy of the source bundle.

Fresh environments require dependency downloads.
A fully offline clean-machine build is not claimed.

## Go components

PowerShell:

    $env:GOOS="windows"
    $env:GOARCH="amd64"
    $env:CGO_ENABLED="0"
    $env:GOTOOLCHAIN="local"
    $env:GOWORK="off"

From the blockchain directory:

    go build -mod=readonly -trimpath -buildvcs=false -o aurumd-testnet2-windows-amd64.exe ./cmd/aurumd

From the identity directory:

    go build -mod=readonly -trimpath -buildvcs=false -o AurumIdentity-v02.exe ./cmd/aurum-identity

From the chat directory:

    go build -mod=readonly -trimpath -buildvcs=false -o AurumChat-v080.exe .

For the relay, build from its corresponding module directory.

Preserve go.mod, go.sum and local module replacements.

## Rebuilding with modified libraries

The source distribution includes a DependencySources
directory and dependency-source-manifest.json.

The manifest identifies the exact versions, Go module
checksums and archive SHA256 hashes of the collected
LGPL and MPL dependency sources.

Extract a verified dependency archive into a separate
working directory containing its go.mod file.

For example, to rebuild against a modified Go-Ethereum
library, enter the affected Go module directory and use:

    go mod edit -replace=github.com/ethereum/go-ethereum=C:/rebuild/go-ethereum

Apply the desired modifications to that separate
library copy.

Rebuild the affected executable using the Go commands
above. Any required dependency changes must remain
consistent with the applicable license conditions.

Preserve upstream copyright and license notices.

## Desktop integrity pins

Rebuilt engines may have different SHA256 hashes.

Calculate their hashes with Get-FileHash.

Update the corresponding integrity constants in the
desktop source before rebuilding the desktop:

- AurumDesktop.cs: BinarySha and GenesisSha.
- ChatTab.cs: ChatSha, SignerSha and DirectoryCaSha.
- IdentityRenewal.cs: RenewalSignerSha.

Do not disable or bypass integrity verification.

The original genesis and directory CA are included in
the matching Windows distribution.

Preserve these network files when rebuilding for
the existing Testnet 2.

## Desktop build

From the desktop directory:

    dotnet build AurumDesktop.csproj -c Release

Package the compiled desktop executable, its configuration,
the required runtime DLLs, the verified Go executables,
genesis.json and directory-ca.crt.

Preserve the supplied third-party notices.

## Tests

From the chat directory, set these environment variables
to the absolute path of the rebuilt identity executable:

    $env:AURUM_TEST_HISTORICAL_SIGNER="C:/rebuild/AurumIdentity-v02.exe"
    $env:AURUM_ROTATION_TEST_SIGNER="C:/rebuild/AurumIdentity-v02.exe"

Then execute:

    go test -mod=readonly -count=1 -v .

Directory tests:

    python -m unittest -v test_auto_publish

The explorer requires AURUM_EXPLORER_RPC pointing
to a trusted RPC endpoint.

## Reproducibility

Internal builds used a populated dependency cache.

Independent byte-for-byte reproducibility is not claimed.

The release includes source code and rebuilding instructions
to support inspection and modification under applicable licenses.
