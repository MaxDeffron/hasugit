$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $dirs = @(
        "bin",
        "bin\shim",
        "dist\linux-amd64",
        "dist\linux-arm64",
        "dist\darwin-arm64",
        "dist\darwin-amd64"
    )
    New-Item -ItemType Directory -Force -Path $dirs | Out-Null

    Write-Host "Building Windows hgit.exe..."
    $env:CGO_ENABLED = "0"
    go build -trimpath -ldflags="-s -w" -o "bin\hgit.exe" ".\cmd\hgit"

    Write-Host "Installing Windows transparent git shim..."
    & ".\bin\hgit.exe" shim install --dir "bin\shim" | Out-Null

    $targets = @(
        @{ OS = "linux";  Arch = "amd64"; Out = "dist\linux-amd64\hgit" },
        @{ OS = "linux";  Arch = "arm64"; Out = "dist\linux-arm64\hgit" },
        @{ OS = "darwin"; Arch = "arm64"; Out = "dist\darwin-arm64\hgit" },
        @{ OS = "darwin"; Arch = "amd64"; Out = "dist\darwin-amd64\hgit" }
    )
    foreach ($t in $targets) {
        Write-Host ("Cross-compiling {0}/{1} -> {2}..." -f $t.OS, $t.Arch, $t.Out)
        $env:GOOS = $t.OS
        $env:GOARCH = $t.Arch
        $env:CGO_ENABLED = "0"
        go build -trimpath -ldflags="-s -w" -o $t.Out ".\cmd\hgit"
    }
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue

    Write-Host "`nBuild succeeded! Artifacts:"
    Get-ChildItem `
        "bin\hgit.exe",
        "bin\shim\git.exe",
        "dist\linux-amd64\hgit",
        "dist\linux-arm64\hgit",
        "dist\darwin-arm64\hgit",
        "dist\darwin-amd64\hgit" | Select-Object FullName, Length | Format-Table -AutoSize
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}
