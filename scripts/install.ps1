<#
.SYNOPSIS
    Installs (or uninstalls) HasuGit (hgit) and its transparent git shim for the current user.

.DESCRIPTION
    - Builds hgit.exe from source when Go is available, otherwise uses the prebuilt bin\hgit.exe.
    - Installs hgit.exe to  %LOCALAPPDATA%\HasuGit\bin   (added to the *User* PATH).
    - Installs the shim to  %LOCALAPPDATA%\HasuGit\shim  (via `hgit shim install --dir ...`).
    - Adds an idempotent, clearly marked block to your PowerShell profile (CurrentUserAllHosts,
      for both Windows PowerShell 5.1 and PowerShell 7+) that prepends the shim dir to $env:PATH
      in every new PowerShell window/tab.

    Why the profile and not the User PATH for the shim?
    Windows builds the effective PATH as  Machine PATH + User PATH. Git for Windows lives in the
    Machine PATH, so a shim placed in the User PATH would always lose to the real git.exe.
    Prepending in the profile is the only per-user, no-admin way to win that ordering.

    No admin rights required. No network access. Nothing outside %LOCALAPPDATA%\HasuGit,
    HKCU\Environment\Path and your profile.ps1 files is touched.

.PARAMETER Uninstall
    Removes the installed binaries, the User PATH entry and the profile blocks.

.PARAMETER NoProfile
    Do not modify any PowerShell profile. You must then put the shim dir in front of PATH yourself.

.PARAMETER AllowLocalScripts
    Explicitly opt in to running `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned` when the
    persistent PowerShell policy is Restricted or AllSigned (required for profile.ps1 to load).

.PARAMETER ForceProfile
    Write profile.ps1 even if the persistent ExecutionPolicy would block unsigned profiles.

.PARAMETER InstallRoot
    Install location. Defaults to %LOCALAPPDATA%\HasuGit.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1 -AllowLocalScripts
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1 -Uninstall
#>
[CmdletBinding()]
param(
    [switch]$Uninstall,
    [switch]$NoProfile,
    [switch]$AllowLocalScripts,
    [switch]$ForceProfile,
    [string]$InstallRoot = (Join-Path $env:LOCALAPPDATA 'HasuGit')
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

$RepoRoot   = Split-Path -Parent $PSScriptRoot
$BinDir     = Join-Path $InstallRoot 'bin'
$ShimDir    = Join-Path $InstallRoot 'shim'
$HgitExe    = Join-Path $BinDir 'hgit.exe'
$ShimExe    = Join-Path $ShimDir 'git.exe'
$BlockStart = '# >>> hasugit >>>'
$BlockEnd   = '# <<< hasugit <<<'

function Write-Step([string]$msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Write-Note([string]$msg) { Write-Host "    $msg" }
function Write-Warn2([string]$msg) { Write-Host "WARNING: $msg" -ForegroundColor Yellow }

function Normalize-PathEntry([string]$p) {
    if ([string]::IsNullOrWhiteSpace($p)) { return '' }
    return ([Environment]::ExpandEnvironmentVariables($p.Trim().Trim('"'))).TrimEnd('\').ToLowerInvariant()
}

# --- Profile handling ------------------------------------------------------------------------

function Get-ProfileTargets {
    # CurrentUserAllHosts for the running edition, plus the other edition so that both
    # Windows PowerShell 5.1 and PowerShell 7+ tabs get the shim.
    $docs = [Environment]::GetFolderPath('MyDocuments')
    $targets = @()
    if ($PROFILE -and ($PROFILE | Get-Member -Name CurrentUserAllHosts -ErrorAction SilentlyContinue)) {
        $targets += $PROFILE.CurrentUserAllHosts
    }
    if ($docs) {
        $targets += (Join-Path $docs 'WindowsPowerShell\profile.ps1')
        $targets += (Join-Path $docs 'PowerShell\profile.ps1')
    }
    $seen = @{}
    $out = @()
    foreach ($t in $targets) {
        $k = $t.ToLowerInvariant()
        if (-not $seen.ContainsKey($k)) { $seen[$k] = $true; $out += $t }
    }
    return $out
}

function Remove-HasuBlock([string]$text) {
    if ([string]::IsNullOrEmpty($text)) { return $text }
    $pattern = '(?ms)^[ \t]*' + [regex]::Escape($BlockStart) + '.*?' + [regex]::Escape($BlockEnd) + '[ \t]*(\r?\n)?'
    return [regex]::Replace($text, $pattern, '')
}

function Write-TextFile([string]$path, [string]$text) {
    # UTF-8 with BOM: safest for Windows PowerShell 5.1 when the profile contains non-ASCII paths.
    $enc = New-Object System.Text.UTF8Encoding($true)
    [System.IO.File]::WriteAllText($path, $text, $enc)
}

function Install-ProfileBlock([string]$profilePath) {
    $escapedShim = $ShimDir.Replace("'", "''")
    $block = @(
        $BlockStart
        '# Managed by HasuGit scripts/install.ps1. Remove with: install.ps1 -Uninstall'
        '# Prepends the HasuGit git shim so it wins over Git for Windows (Machine PATH).'
        "`$__hasugitShim = '$escapedShim'"
        "if (Test-Path -LiteralPath (Join-Path `$__hasugitShim 'git.exe')) {"
        "    `$__parts = @(`$env:PATH -split ';' | Where-Object { `$_ })"
        "    if (`$__parts.Count -eq 0 -or `$__parts[0].TrimEnd('\') -ne `$__hasugitShim.TrimEnd('\')) {"
        "        `$__parts = @(`$__parts | Where-Object { `$_.TrimEnd('\') -ne `$__hasugitShim.TrimEnd('\') })"
        "        `$env:PATH = (@(`$__hasugitShim) + `$__parts) -join ';'"
        "    }"
        '}'
        'Remove-Variable __hasugitShim, __parts -ErrorAction SilentlyContinue'
        $BlockEnd
    ) -join "`r`n"

    $dir = Split-Path -Parent $profilePath
    if (-not (Test-Path -LiteralPath $dir)) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }

    $existing = ''
    if (Test-Path -LiteralPath $profilePath) {
        $existing = [System.IO.File]::ReadAllText($profilePath)
    }
    $clean = Remove-HasuBlock $existing
    if ($clean.Length -gt 0 -and -not $clean.EndsWith("`n")) { $clean += "`r`n" }
    Write-TextFile $profilePath ($clean + $block + "`r`n")
    Write-Note "profile updated: $profilePath"
}

function Uninstall-ProfileBlock([string]$profilePath) {
    if (-not (Test-Path -LiteralPath $profilePath)) { return }
    $existing = [System.IO.File]::ReadAllText($profilePath)
    $clean = Remove-HasuBlock $existing
    if ($clean -ne $existing) {
        if ([string]::IsNullOrWhiteSpace($clean)) {
            Remove-Item -LiteralPath $profilePath -Force
            Write-Note "removed empty profile: $profilePath"
        } else {
            Write-TextFile $profilePath $clean
            Write-Note "profile block removed: $profilePath"
        }
    }
}

function Get-PersistentExecutionPolicy {
    # Inspect persistent scopes in PowerShell precedence order, deliberately ignoring Process
    # (which is typically 'Bypass' because this installer is invoked with -ExecutionPolicy Bypass).
    $map = @{}
    foreach ($entry in (Get-ExecutionPolicy -List)) {
        $map[$entry.Scope.ToString()] = $entry.ExecutionPolicy.ToString()
    }
    foreach ($scope in @('MachinePolicy', 'UserPolicy', 'CurrentUser', 'LocalMachine')) {
        if ($map.ContainsKey($scope) -and $map[$scope] -ne 'Undefined') {
            return @{ Policy = $map[$scope]; Scope = $scope; LockedByGPO = ($scope -eq 'MachinePolicy' -or $scope -eq 'UserPolicy') }
        }
    }
    # Windows PowerShell 5.1 defaults to Restricted when all scopes are Undefined.
    return @{ Policy = 'Restricted'; Scope = 'Default'; LockedByGPO = $false }
}

# --- User PATH handling (raw registry value, preserves %VAR% references) ---------------------

function Get-RawUserPath {
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment')
    if ($null -eq $key) { return '' }
    try {
        return [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    } finally { $key.Close() }
}

function Set-RawUserPath([string]$value) {
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
    try {
        $key.SetValue('Path', $value, [Microsoft.Win32.RegistryValueKind]::ExpandString)
    } finally { $key.Close() }
    Send-EnvironmentChanged
}

function Send-EnvironmentChanged {
    # Tell Explorer (and thus newly started terminals) that the environment changed.
    try {
        if (-not ('HasuGit.NativeEnv' -as [type])) {
            Add-Type -Namespace HasuGit -Name NativeEnv -MemberDefinition @'
[DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
public static extern System.IntPtr SendMessageTimeout(System.IntPtr hWnd, uint Msg, System.UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out System.UIntPtr lpdwResult);
'@
        }
        $result = [UIntPtr]::Zero
        [void][HasuGit.NativeEnv]::SendMessageTimeout([IntPtr]0xffff, 0x001A, [UIntPtr]::Zero, 'Environment', 0x0002, 5000, [ref]$result)
    } catch {
        Write-Note "(could not broadcast WM_SETTINGCHANGE; sign out/in if new windows miss the PATH change)"
    }
}

function Add-UserPathEntry([string]$dir) {
    $raw = Get-RawUserPath
    $entries = @($raw -split ';' | Where-Object { $_ -ne '' })
    $target = Normalize-PathEntry $dir
    foreach ($e in $entries) {
        if ((Normalize-PathEntry $e) -eq $target) { Write-Note "User PATH already contains $dir"; return }
    }
    $entries += $dir
    Set-RawUserPath ($entries -join ';')
    Write-Note "added to User PATH: $dir"
}

function Remove-UserPathEntry([string]$dir) {
    $raw = Get-RawUserPath
    $target = Normalize-PathEntry $dir
    $entries = @($raw -split ';' | Where-Object { $_ -ne '' })
    $kept = @($entries | Where-Object { (Normalize-PathEntry $_) -ne $target })
    if ($kept.Count -ne $entries.Count) {
        Set-RawUserPath ($kept -join ';')
        Write-Note "removed from User PATH: $dir"
    }
}

function Remove-SessionPathEntry([string]$dir) {
    $target = Normalize-PathEntry $dir
    $env:PATH = (@($env:PATH -split ';' | Where-Object { $_ -ne '' -and (Normalize-PathEntry $_) -ne $target })) -join ';'
}

function Add-SessionPathEntryFront([string]$dir) {
    Remove-SessionPathEntry $dir
    $env:PATH = $dir + ';' + $env:PATH
}

# --- File helpers ----------------------------------------------------------------------------

function Copy-ReplacingLocked([string]$src, [string]$dst) {
    # A running hgit.exe/git.exe cannot be overwritten on Windows, but it can be renamed.
    if (Test-Path -LiteralPath $dst) {
        try {
            Remove-Item -LiteralPath $dst -Force
        } catch {
            $old = "$dst.old-$([DateTime]::UtcNow.ToString('yyyyMMddHHmmss'))"
            Rename-Item -LiteralPath $dst -NewName (Split-Path -Leaf $old) -Force
            Write-Note "existing $(Split-Path -Leaf $dst) was in use; renamed to $(Split-Path -Leaf $old)"
        }
    }
    Copy-Item -LiteralPath $src -Destination $dst -Force
}

function Remove-StaleOldFiles([string]$dir) {
    if (Test-Path -LiteralPath $dir) {
        Get-ChildItem -LiteralPath $dir -Filter '*.old-*' -ErrorAction SilentlyContinue |
            ForEach-Object { try { Remove-Item -LiteralPath $_.FullName -Force } catch { } }
    }
}

function Invoke-Native([string]$exe, [string[]]$argv) {
    # Run a native command, echo its output to the host (not the pipeline) and return the exit code.
    # Windows PowerShell 5.1 can turn native stderr into terminating errors under 'Stop'; avoid that.
    $prev = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        & $exe @argv 2>&1 | ForEach-Object { Write-Host "    $_" }
        return $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prev
    }
}

function Get-SourceBinary {
    $go = Get-Command go -ErrorAction SilentlyContinue
    if ($go -and (Test-Path -LiteralPath (Join-Path $RepoRoot 'cmd\hgit'))) {
        Write-Step "Building hgit.exe from source with $($go.Source)"
        $outDir = Join-Path ([IO.Path]::GetTempPath()) ("hasugit-build-" + [Guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Force -Path $outDir | Out-Null
        $out = Join-Path $outDir 'hgit.exe'
        $saved = @{}
        foreach ($n in 'GOOS', 'GOARCH', 'CGO_ENABLED') { $saved[$n] = [Environment]::GetEnvironmentVariable($n, 'Process') }
        Push-Location $RepoRoot
        try {
            $env:GOOS = 'windows'
            $env:CGO_ENABLED = '0'
            Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
            $code = Invoke-Native $go.Source @('build', '-trimpath', '-ldflags', '-s -w', '-o', $out, './cmd/hgit')
            if ($code -ne 0) { throw "go build failed (exit $code)" }
        } finally {
            Pop-Location
            foreach ($n in $saved.Keys) { [Environment]::SetEnvironmentVariable($n, $saved[$n], 'Process') }
        }
        return $out
    }
    $prebuilt = Join-Path $RepoRoot 'bin\hgit.exe'
    if (Test-Path -LiteralPath $prebuilt) {
        Write-Step "Go not found; using prebuilt $prebuilt"
        return $prebuilt
    }
    throw "Neither 'go' (https://go.dev/dl/) nor a prebuilt bin\hgit.exe was found. Install Go or run scripts\build.ps1 on a machine that has it."
}

# --- Uninstall -------------------------------------------------------------------------------

if ($Uninstall) {
    Write-Step "Uninstalling HasuGit from $InstallRoot"
    foreach ($p in (Get-ProfileTargets)) { Uninstall-ProfileBlock $p }
    Remove-UserPathEntry $BinDir
    Remove-SessionPathEntry $BinDir
    Remove-SessionPathEntry $ShimDir

    foreach ($f in @($HgitExe, $ShimExe)) {
        if (Test-Path -LiteralPath $f) {
            try { Remove-Item -LiteralPath $f -Force; Write-Note "deleted $f" }
            catch { Write-Warn2 "could not delete $f (in use?). Close programs using it and delete it manually." }
        }
    }
    Remove-StaleOldFiles $BinDir
    Remove-StaleOldFiles $ShimDir
    # Only remove directories if they are empty: never delete anything we did not create.
    foreach ($d in @($ShimDir, $BinDir, $InstallRoot)) {
        if ((Test-Path -LiteralPath $d) -and -not (Get-ChildItem -LiteralPath $d -Force | Select-Object -First 1)) {
            Remove-Item -LiteralPath $d -Force
        }
    }
    Write-Host ""
    Write-Host "HasuGit uninstalled. Per-project files (.hasugit.json, .hasu-git/) were left untouched;"
    Write-Host "delete them manually in any project where you no longer want them."
    Write-Host "Open a new terminal tab for PATH changes to take effect."
    return
}

# --- Install ---------------------------------------------------------------------------------

Write-Step "Installing HasuGit to $InstallRoot"
New-Item -ItemType Directory -Force -Path $BinDir, $ShimDir | Out-Null

$src = Get-SourceBinary
Copy-ReplacingLocked $src $HgitExe
Write-Note "installed $HgitExe"
if ($src -like (Join-Path ([IO.Path]::GetTempPath()) 'hasugit-build-*')) {
    Remove-Item -LiteralPath (Split-Path -Parent $src) -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Step "Installing git shim to $ShimDir"
if (Test-Path -LiteralPath $ShimExe) {
    # Free the target first in case an old shim is running.
    Copy-ReplacingLocked $HgitExe $ShimExe
}
$shimCode = Invoke-Native $HgitExe @('shim', 'install', '--dir', $ShimDir)
if ($shimCode -ne 0 -or -not (Test-Path -LiteralPath $ShimExe)) {
    Write-Warn2 "'hgit shim install' did not produce $ShimExe; copying the binary directly."
    Copy-ReplacingLocked $HgitExe $ShimExe
}
Remove-StaleOldFiles $BinDir
Remove-StaleOldFiles $ShimDir

Write-Step "Adding $BinDir to the User PATH (for the hgit command)"
Add-UserPathEntry $BinDir

if ($NoProfile) {
    Write-Step "Skipping PowerShell profile (-NoProfile)"
    Write-Note "To activate the shim, put this first in PATH yourself:"
    Write-Note "  `$env:PATH = '$ShimDir;' + `$env:PATH"
} else {
    $ep = Get-PersistentExecutionPolicy
    $blocksUnsigned = ($ep.Policy -eq 'Restricted' -or $ep.Policy -eq 'AllSigned')

    if ($blocksUnsigned -and $AllowLocalScripts -and -not $ep.LockedByGPO) {
        Write-Step "Setting CurrentUser ExecutionPolicy to RemoteSigned (-AllowLocalScripts)"
        Set-ExecutionPolicy -Scope CurrentUser -ExecutionPolicy RemoteSigned -Force
        $ep = Get-PersistentExecutionPolicy
        $blocksUnsigned = ($ep.Policy -eq 'Restricted' -or $ep.Policy -eq 'AllSigned')
    }

    if ($blocksUnsigned -and -not $ForceProfile) {
        Write-Step "Skipping PowerShell profile to avoid startup errors"
        Write-Warn2 "Persistent PowerShell execution policy is '$($ep.Policy)' (from $($ep.Scope))."
        Write-Note "Writing an unsigned profile.ps1 would print a SecurityError on every new PowerShell tab."
        if ($ep.LockedByGPO) {
            Write-Note "Policy is enforced by Group Policy ($($ep.Scope)). Activate the shim per-session or in your agent rules:"
            Write-Note "  `$env:PATH = '$ShimDir;' + `$env:PATH"
        } else {
            Write-Note "To enable automatic shim loading in PowerShell, run either:"
            Write-Note "  Set-ExecutionPolicy -Scope CurrentUser RemoteSigned"
            Write-Note "  powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1"
            Write-Note "Or in one step (explicit opt-in):"
            Write-Note "  powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1 -AllowLocalScripts"
        }
    } else {
        Write-Step "Adding shim block to PowerShell profile(s)"
        foreach ($p in (Get-ProfileTargets)) { Install-ProfileBlock $p }
    }
}

# Activate for the current session too.
Add-SessionPathEntryFront $BinDir
Add-SessionPathEntryFront $ShimDir

# Verify what `git` resolves to here.
$resolved = (Get-Command git -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1)
Write-Host ""
Write-Host "HasuGit installed." -ForegroundColor Green
Write-Note "hgit : $HgitExe"
Write-Note "shim : $ShimExe"
if ($resolved) { Write-Note "git in this session resolves to: $($resolved.Source)" }
Write-Host ""
Write-Host "Next steps:"
Write-Note "1. Open a NEW PowerShell tab (existing tabs keep their old PATH)."
Write-Note "2. cd into a project and run:  hgit init      (shadow mode by default)"
Write-Note "3. Use git as usual. Folders without .hasugit.json pass straight through to real git."
Write-Host ""
Write-Host "Notes:"
Write-Note "- cmd.exe, Git Bash and tools launched with 'powershell -NoProfile' do not read profile.ps1."
Write-Note "  For Git Bash add to ~/.bashrc:  export PATH=`"`$(cygpath -u `"`$LOCALAPPDATA`")/HasuGit/shim:`$PATH`""
Write-Note "  Or start your agent from a PowerShell tab so it inherits the shim-first PATH."
Write-Note "- The Windows shim does not apply inside WSL. Run scripts/install.sh inside WSL for that."
Write-Note "- Uninstall: powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1 -Uninstall"
