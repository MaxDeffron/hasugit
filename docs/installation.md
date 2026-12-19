# Install HasuGit

[Quickstart](../README.md#quickstart) · [Check the shim](#check-which-git-runs) · [Upgrade](#upgrade) · [Uninstall](#uninstall)

HasuGit needs an existing Git installation. Run `git --version` in the terminal where you plan to start your agent. If you use both Windows and WSL, set up each environment separately.

| How you want to install | What you need | Scope |
| --- | --- | --- |
| [Download a release](#download-a-release) | Git | One terminal and its child processes |
| [Install with Go](#install-with-go) | Git and Go 1.22+ | One terminal after activating the shim |
| [Use the installer scripts](#install-from-a-checkout) | A source checkout and Go or local builds | Future supported shells when the startup file loads |

## Download a release

Choose a program from [v0.3.0](https://github.com/MaxDeffron/hasugit/releases/tag/v0.3.0). Each file is the executable itself. You can use it without installing Go.

| System | Download |
| --- | --- |
| Windows on Intel or AMD | [hgit-windows-amd64.exe](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-windows-amd64.exe) |
| Linux or WSL on Intel or AMD | [hgit-linux-amd64](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-linux-amd64) |
| Linux or WSL on ARM64 | [hgit-linux-arm64](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-linux-arm64) |
| macOS on Apple silicon | [hgit-darwin-arm64](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-darwin-arm64) |
| macOS on Intel | [hgit-darwin-amd64](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-darwin-amd64) |

### Verify a download

The five programs and `checksums.txt` for v0.3.0 have a [GitHub build attestation](https://docs.github.com/en/actions/concepts/security/artifact-attestations). Use an authenticated [GitHub CLI](https://cli.github.com/manual/gh_attestation_verify) to check the repository, workflow and tag. Replace the filename with the file you downloaded.

```sh
gh attestation verify hgit-windows-amd64.exe --repo MaxDeffron/hasugit --signer-workflow MaxDeffron/hasugit/.github/workflows/release.yml --source-ref refs/tags/v0.3.0
```

You can also compare the file's SHA-256 digest with [checksums.txt](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/checksums.txt). Use `Get-FileHash` in PowerShell, `sha256sum` on Linux or `shasum -a 256` on macOS. The attestation verifies the build's origin. Windows publisher signing and Apple notarization are separate.

### Activate the shim

Move the program into its own directory, such as `~/Tools/HasuGit`. Rename the file to `hgit.exe` on Windows or `hgit` on Linux and macOS. Open a terminal there.

**Windows PowerShell**

```powershell
.\hgit.exe version
.\hgit.exe shim install
$env:Path = "$PWD\shim;$PWD;$env:Path"
```

**Linux, WSL or macOS**

```bash
chmod +x ./hgit
./hgit version
./hgit shim install
export PATH="$PWD/shim:$PWD:$PATH"
```

The installer copies the program to `shim/git` or `shim\git.exe` next to the original. The name determines which entry point runs. `hgit` manages the project and `git` delegates commands to the system Git. The PATH change lasts for this shell and the processes you start from it.

Continue with [the demo](../README.md#try-it-in-a-minute) or [choose a project](../README.md#choose-a-project).

## Install with Go

With Go 1.22+ and the Go binary directory on your PATH, run the following commands.

```bash
go install github.com/MaxDeffron/hasugit/cmd/hgit@v0.3.0
hgit shim install
```

Run the PATH command printed by `hgit shim install`. Use `hgit shim env` to print it again.

The default installation puts the shim in a `shim` directory next to the installed `hgit`. If your shell cannot find `hgit`, check `go env GOBIN`. When that value is empty, look in the `bin` directory under `go env GOPATH`.

## Install from a checkout

Run the matching script from the root of a HasuGit source checkout. It builds from source if Go is available. Otherwise it looks for [local build outputs](#build-from-source). The scripts install for the current user.

**Windows PowerShell**

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
```

**Linux, WSL or macOS**

```bash
bash ./scripts/install.sh
```

**Windows.** The installer puts `hgit.exe` in `%LOCALAPPDATA%\HasuGit\bin` and adds that directory to the user PATH. It normally prepends the shim directory in the current user's PowerShell profiles for Windows PowerShell and PowerShell 7. Open a new PowerShell tab and [check command resolution](#check-which-git-runs).

With `-NoProfile` or a persistent execution policy of `Restricted` or `AllSigned`, the installer can skip profile changes. The `-ExecutionPolicy Bypass` shown above applies to the installer process. To activate the default installation in a single PowerShell session, run the following command.

```powershell
$env:Path = "$env:LOCALAPPDATA\HasuGit\shim;$env:LOCALAPPDATA\HasuGit\bin;$env:Path"
```

Git Bash, `cmd.exe` and a fresh PowerShell process launched with `-NoProfile` do not load the PowerShell profile. Start the agent from a terminal that already has the desired PATH or set PATH in the agent's own environment.

**Linux, WSL and macOS.** The default install prefix is `~/.local/share/hasugit`. Set `HASUGIT_HOME` to choose another directory. The installer adds a marked block to existing `~/.bashrc` and `~/.zshrc` files. It can also create `~/.zshrc` for zsh on macOS. Open a new terminal. If no startup file was updated, use the PATH command printed by the installer.

Use `bash ./scripts/install.sh --no-rc` to install the programs without editing startup files.

## Check which Git runs

Run the checks in the terminal that will launch the agent. If the agent opens its own shell, check there too.

| Shell | Check | Expected first result |
| --- | --- | --- |
| Windows PowerShell | `(Get-Command git).Source` | A path ending in `\shim\git.exe` |
| Bash or zsh | `command -v git` | A path ending in `/shim/git` |

These suffixes assume the default shim directory. A shell alias, an absolute Git path in an IDE, or a different PATH can bypass HasuGit.

After running `hgit init` at the root of a Git worktree, compare the following results.

```sh
hgit status
git rev-parse --absolute-git-dir
git --real rev-parse --absolute-git-dir
```

With shadow mode enabled, the first Git path ends in `.hasu-git`. The second points to the real Git directory, which can be under `.git/worktrees/` for a linked worktree. In `compress-only` and `passthrough-log`, both paths point to real Git.

If `hgit status` says `ON` but both commands use real Git in shadow mode, check the command path, the working directory and `HASUGIT_OFF`. If Git rejects `--real`, check that the shim is first on PATH. The `Real git` field in `hgit status` identifies the underlying executable.

## Git author identity

Git needs an author name and email to create real commits. If the [demo](../README.md#try-it-in-a-minute) stops at `Author identity unknown`, run the following commands **inside the demo repository after `git init`**. They configure only that repository.

```sh
git config --local user.name "Demo Reader"
git config --local user.email "reader@example.invalid"
```

Retry the failed commit before running `hgit init`. For real work, use the identity you want on the published commit.

## Upgrade

Update **both** the management executable and the installed shim. A previously installed shim is a separate copy and can keep running the old version.

- For a download, replace `hgit` or `hgit.exe` and repeat [activation](#activate-the-shim).
- For a Go installation, repeat [both install commands](#install-with-go).
- For a checkout, update the source and rerun the same installer. Keep the same installation prefix.
- If you originally passed `--dir` to `hgit shim install`, pass that directory again.

Check that `hgit version` prints `hasugit (hgit) 0.3.0` and [verify the active shim](#check-which-git-runs). Existing projects keep their local configuration and drafts. Missing configuration fields use the [current defaults](configuration.md#default-configuration).

On v0.2.2 and earlier, avoid `git stash --all` and `git stash -a`. They can remove local history and configuration. See the [release history](../CHANGELOG.md) for cleanup and patch export fixes.

## Uninstall

For a standalone installation, close the terminals that used the temporary PATH. Remove the downloaded `hgit` and its installed shim. For a Go installation, remove `hgit` and its `shim/git` copy from the Go binary directory. On Windows, both files end in `.exe`. Keep your system Git installation.

For a script installation, use the matching command from the source directory with the same installation prefix.

**Windows PowerShell**

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1 -Uninstall
```

**Linux, WSL or macOS**

```bash
bash ./scripts/install.sh --uninstall
```

The scripts remove the installed programs, managed startup blocks and the Windows user PATH entry where applicable. Open a new terminal and check the Git path. Both methods leave each project's `.hasugit.json` and `.hasu-git/` on disk. That directory can contain the only copy of your checkpoints and [rollback backups](safety.md#rollback-and-recovery). Save anything you need before removing it.

## Build from source

Use Go 1.22+ and Git in a HasuGit checkout. The following commands run the test suite and build a binary for the current system in a POSIX shell.

```bash
go test -count=1 ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o hgit ./cmd/hgit
```

On Windows, `.\scripts\build.ps1` builds all supported targets in one step.

- `bin/hgit.exe` and `bin/shim/git.exe`
- `dist/linux-amd64/hgit` and `dist/linux-arm64/hgit`
- `dist/darwin-arm64/hgit` and `dist/darwin-amd64/hgit`

### Contributing

HasuGit uses the Go standard library, which keeps the runtime dependency list short and lets one toolchain cross-compile the release builds. Keep the CLI free of telemetry and direct network calls. Include unit tests and integration tests against real Git for new flags or edge cases. [See the architecture](architecture.md) and [benchmark instructions](../benchmarks/README.md).
