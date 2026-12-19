<p align="center">
  <a id="hasugit" href="assets/hasu-mascot.jpg">
    <picture>
      <source media="(max-width: 640px)" srcset="assets/readme-mobile.jpg">
      <img src="assets/readme-header.jpg" width="100%" alt="HasuGit (hgit) — Local checkpoints and compact Git diffs for coding agents">
    </picture>
  </a>
</p>

<p align="center">
  <a href="https://github.com/MaxDeffron/hasugit/actions/workflows/ci.yml"><img src="https://github.com/MaxDeffron/hasugit/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/MaxDeffron/hasugit/releases/latest"><img src="https://img.shields.io/github/v/release/MaxDeffron/hasugit?color=d65e93" alt="Latest release"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.22+"></a>
</p>

<p align="center">
  <strong>Let your coding agent save drafts locally. Review them and keep one commit on your branch.</strong><br>
  HasuGit (<code>hgit</code>) keeps drafts in a separate Git history and shortens diffs to save context tokens.
</p>

<p align="center">
  <a href="#quickstart">Install</a> ·
  <a href="#try-it-in-a-minute">Try it</a> ·
  <a href="#repeated-edits">Example</a> ·
  <a href="#controlled-ab-benchmark">Results</a> ·
  <a href="#documentation">Docs</a>
</p>

## Repeated edits

In this four-file example, [Git prints 28 lines](docs/commands.md#repeated-edits). HasuGit shows the repeated label change once, so you can spot the US timeout dropping from 30 to 3.

```diff
=== 3 modified files (+1/-1 each) [identical compact hunks] ===
  eu.ini, jp.ini, uk.ini
@@ -1 +1 @@
-label=Parcel
+label=Parcel 2.4
=== M us.ini (+1/-1) ===
@@ -1 +1 @@
-timeout=30
+timeout=3
```

Run `git diff -- us.ini` for the original patch or `git --raw diff` for all four.

## Quickstart

Install [Git](https://git-scm.com/) first. HasuGit ships as one executable with no daemon, telemetry or external Go dependencies. Agents keep using `git` through a small wrapper called a **shim**.

### Install for this terminal

[Choose and verify your v0.3.0 download](docs/installation.md#download-a-release) · [GitHub Releases](https://github.com/MaxDeffron/hasugit/releases/tag/v0.3.0) · [Install with Go](docs/installation.md#install-with-go)

Put the download in its own directory, such as `~/Tools/HasuGit`. Rename it to `hgit.exe` on Windows or `hgit` on Linux and macOS. Open a terminal in that directory.

**Windows PowerShell**

```powershell
.\hgit.exe version
.\hgit.exe shim install
$env:Path = "$PWD\shim;$PWD;$env:Path"
```

**Linux, WSL or macOS** · Use the Linux download inside WSL.

```bash
chmod +x ./hgit
./hgit version
./hgit shim install
export PATH="$PWD/shim:$PWD:$PATH"
```

### Try it in a minute

In the same terminal, enter a **new, empty directory outside any repository**. Git uses your [author identity](docs/installation.md#git-author-identity).

```sh
git init
git commit --allow-empty -m "Start demo"
hgit init
git rev-parse --absolute-git-dir
```

The path should end in **`.hasu-git`**. If it ends in `.git`, [check your PATH](docs/installation.md#check-which-git-runs) before continuing. `hgit status` reports the project settings even if your shell still runs system Git.

Create two drafts using the block for your shell.

**Windows PowerShell**

```powershell
Set-Content demo.txt "Hello"
hgit checkpoint "Start greeting"
Add-Content demo.txt "Hasu"
hgit checkpoint "Add name"
```

**Linux, WSL or macOS**

```bash
printf 'Hello\n' > demo.txt
hgit checkpoint "Start greeting"
printf 'Hasu\n' >> demo.txt
hgit checkpoint "Add name"
```

### Review and promote

```sh
git log --oneline -3
git --real log --oneline -3
git --raw diff HEAD~2 HEAD
hgit promote --squash --dry-run
```

The first log includes both drafts. The real branch still has only `Start demo`. The diff shows both lines of the new file. The dry run checks the proposed commit and lists `demo.txt` without showing its contents.

To put the two drafts on your branch as one commit, run the following commands.

```sh
hgit promote --squash -m "Add greeting"
git --real log --oneline -2
```

You should see `Add greeting` and `Start demo`. Nothing was pushed.

### Choose a project

At the root of your own Git worktree, choose one setup command. [Check which Git runs](docs/installation.md#check-which-git-runs), then start your agent from the same terminal so it inherits the shim.

| Goal | Run once | Where ordinary commits go |
| --- | --- | --- |
| Review drafts before promoting | `hgit init` | Local history in `.hasu-git/` |
| Shorten Git output only | `hgit init --mode compress-only` | Your real branch |

**Shadow mode shares your working files.** Use a separate worktree for each independent writer. The shim blocks `git push` by default in shadow mode. **`git pull` still updates the real repository.** [See the safety guide](docs/safety.md).

**Upgrading?** [Update both `hgit` and the shim](docs/installation.md#upgrade). On v0.2.2 and earlier, `git stash --all` and `git stash -a` can remove shadow history.

## Everyday commands

| Command | What it does |
| --- | --- |
| `hgit status` | Show the project's mode and settings. |
| `git --raw diff` | Show the full unstaged diff in the active repository. |
| `git --real status` | Check the real branch, index and working files. |
| `hgit checkpoint "draft"` | Save the current working files in shadow history. |
| `hgit promote` | List changes relative to the real repository. |
| `hgit doctor` | Find repeated reads in the local metrics. |
| `hgit off` / `hgit on` | Disable or re-enable the shim for this project. |

In an existing project, [review the full set of drafts](docs/safety.md#review-before-promoting) before promoting. A plain `git --real diff` skips untracked files. A checkpoint can include edits you made before the agent started.

## Controlled A/B benchmark

During v0.3.0 development we measured Git output tokens. The first diff and the entire review can tell different stories.

| Measurement | Compared with Git |
| --- | --- |
| First diff on [25 public PRs](benchmarks/reviewbench/README.md#opening-diff) | **72.5% fewer** tokens at the median |
| [Three guided reviews](benchmarks/reviewbench/README.md#three-more-reviews) including follow-ups | **9.3% fewer** tokens in total, with 13 calls versus 7 |
| FastImage, one of those three PRs | **26.1% more** tokens after reviewers reread the full patch |

These small experiments exclude prompts, reasoning and billing. [See the methods, limitations and other results](benchmarks/README.md).

## Documentation

- [Installation, upgrades and uninstall](docs/installation.md)
- [Commands and examples](docs/commands.md) · [Modes and configuration](docs/configuration.md)
- [Safety and recovery](docs/safety.md) · [How HasuGit works](docs/architecture.md)
- [Compare HasuGit, RTK and ShadowGit](docs/comparison.md) · [Changelog](CHANGELOG.md)

[MIT license](LICENSE) · [Build from source and contribute](docs/installation.md#build-from-source)

<details>
<summary>Meet Hasu</summary>
<p align="center">
  <img src="assets/hasu-concept.jpg" alt="Hasu mascot concept sheet" width="760">
</p>
</details>
