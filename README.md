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
  <strong>Your agent saves drafts in a separate history. You review the diff and squash them into one commit.</strong><br>
  HasuGit (<code>hgit</code>) works with Git in projects you enable. No daemon, telemetry or external Go dependencies.
</p>

<p align="center">
  <a href="#quickstart">Install</a> ·
  <a href="#repeated-edits">Example</a> ·
  <a href="#controlled-ab-benchmark">Benchmarks</a> ·
  <a href="docs/architecture.md">Design</a>
</p>

## What's new in v0.3.0

- **Spot exceptions.** [Repeated edits](#repeated-edits) appear once with every affected path. Different edits get their own entries.
- **Inspect selected files.** [Large diffs](#finding-changes-in-large-diffs) show where edits start and how to get full patches in one command.
- **Track rereads.** [`hgit doctor`](#tracking-follow-up-reads) shows how often a compact review led to a full read.

## Quickstart

Install Git first. Choose a ready-to-run program below or [install with Go](#install-with-go). Windows and WSL use separate executables.

### Download a ready-to-run program

Choose the file for your system from [GitHub Releases](https://github.com/MaxDeffron/hasugit/releases/tag/v0.3.0). Each download is the program itself. You can run it without installing Go.

| System | Download |
| --- | --- |
| Windows on Intel or AMD | [hgit-windows-amd64.exe](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-windows-amd64.exe) |
| Linux or WSL on Intel or AMD | [hgit-linux-amd64](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-linux-amd64) |
| Linux or WSL on ARM64 | [hgit-linux-arm64](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-linux-arm64) |
| macOS on Apple silicon | [hgit-darwin-arm64](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-darwin-arm64) |
| macOS on Intel | [hgit-darwin-amd64](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/hgit-darwin-amd64) |

<details>
<summary>Verify a download before running it</summary>

The five programs and `checksums.txt` for v0.3.0 have a [GitHub build attestation](https://docs.github.com/en/actions/concepts/security/artifact-attestations). Use an authenticated [GitHub CLI](https://cli.github.com/manual/gh_attestation_verify) to check the repository, workflow and tag. Replace the filename with the file you downloaded.

```sh
gh attestation verify hgit-windows-amd64.exe --repo MaxDeffron/hasugit --signer-workflow MaxDeffron/hasugit/.github/workflows/release.yml --source-ref refs/tags/v0.3.0
```

You can also compare the file's SHA-256 digest with [checksums.txt](https://github.com/MaxDeffron/hasugit/releases/download/v0.3.0/checksums.txt). Use `Get-FileHash` in PowerShell, `sha256sum` on Linux or `shasum -a 256` on macOS. The attestation verifies the build's origin. Windows publisher signing and Apple notarization are separate.

</details>

Move the download to a dedicated directory such as `~/Tools/HasuGit`. Rename the file to `hgit.exe` on Windows or `hgit` on Linux and macOS. Open a terminal in that directory. These commands enable the shim for this shell session.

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

The shim is a copy of HasuGit called `git`. It forwards commands to your installed Git and looks for a project that has opted in. [Choose a project](#choose-a-project) in the same terminal.

### Install with Go

With Go 1.22+ and the Go binary directory on your PATH, run the following commands.

```bash
go install github.com/MaxDeffron/hasugit/cmd/hgit@v0.3.0
hgit shim install
```

Run the PATH command printed by `hgit shim install`. Use `hgit shim env` to print it again.

<details>
<summary>Install from a checkout and activate the shim in future shells</summary>

From the HasuGit source directory, use the installer for your system. The scripts build from source when Go is available. They can also use the local outputs described in [Building from source](#building-from-source--contributing).

**Windows PowerShell**

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
```

**Linux, WSL or macOS**

```bash
bash ./scripts/install.sh
```

Open a new terminal after installation. The Windows installer updates the current user's PowerShell profile. The Unix installer updates the shell startup file.

</details>

### Choose a project

Start at the root of a Git worktree. Choose one setup command.

| Goal | Command | Where commits go |
| --- | --- | --- |
| Keep agent checkpoints separate | `hgit init` | Local shadow history in `.hasu-git/` |
| Shorten output only | `hgit init --mode compress-only` | Your existing Git branch |

**Shadow mode shares your working files.** Edits and rollbacks change files on disk. Give independent writers separate Git worktrees. The shim blocks `git push` by default in shadow mode.

Run `hgit status` to check the active mode, then start your agent from this terminal. Use `git --raw diff` to see the full patch in the active repository. Use `git --real diff` to see what your real branch sees. [Compare all three modes](#operating-modes).

> **Upgrading?** Update both `hgit` and the shim. Check that `hgit version` reports `0.3.0`. On v0.2.2 and earlier, avoid `git stash --all` and `git stash -a` because they can remove local history and configuration. [See the v0.2.3 safety fixes](#changes-in-v023).

### Review and promote

After the agent has committed its work in shadow mode, check the shadow history and the changes that real Git sees.

```bash
git status
git log -5
git --real status
hgit promote
hgit promote --squash --dry-run
```

When the preview matches the changes you want on your real branch, create the commit.

```bash
hgit promote --squash -m "feat: add csv"
```

By default, the shadow working tree must be clean and the proposed commit must match the shadow HEAD tree. An uncommitted draft blocks promotion. Review the shadow commits too, since any draft already committed there can be promoted. For an intentional squash of **everything real Git would stage with `git add -A`**, review `hgit promote` and use `--include-worktree` with both the dry run and the final command. Staged changes in either repository block promotion even with this flag.

Use `git --real status` to inspect real Git directly. Use `hgit stats` for local estimates or `hgit off` to disable the shim in this directory.

---

## How It Works

```text
agent / shell runs:  git <args>
                          │
                          ▼
             HasuGit shim (first in PATH)
                          │
       walks upward for .hasugit.json (stops at any nested .git)
                          │
        ┌─────────────────┴─────────────────┐
        │ not found / enabled:false /       │ active .hasugit.json
        │ git --real / HASUGIT_OFF=1        │
        ▼                                   ▼
   real system git                 mode == "shadow"?
   (execve on Unix;                ├─ yes: inject --git-dir=<root>/.hasu-git
    no capture)                    │       --work-tree=<root>, block `push`
                                   └─ no : run against real .git
                                            │
                                   machine flag / non-zero exit / diff --cc?
                                   ├─ yes: pass stdout & stderr byte-identical
                                   └─ no : compress status/diff/show/log/commit
                                           + append local stats to .hasu-git/metrics.jsonl
```

- **Per-directory opt-in:** Uninitialized folders never see modified output or altered git routing.
- **No `.gitignore` churn:** `hgit init` writes `.hasugit.json` and `.hasu-git/` into the real repository's `info/exclude` (including git worktrees where `.git` is a `gitdir:` file), so `git --real status` stays clean without modifying tracked `.gitignore`.
- **Works with or without `.git`:** If `.git` exists, `shadow` mode seeds `.hasu-git/` from it (skip with `--no-seed`). If `.git` does not exist yet, `hgit init` still initializes a working shadow repo in a brand-new folder.

---

## Operating Modes

| Mode | Git repo used | Output compression | `git push` blocked | `checkpoint` / `rollback` / `promote --squash` | Local metrics |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `shadow` *(default)* | `.hasu-git/` | Yes | Yes (override with `--allow-push`) | Yes | Yes |
| `compress-only` | Real `.git` | Yes | No | No | Yes |
| `passthrough-log` | Real `.git` | No (byte-identical) | No | No | Yes (baseline logging) |

Switch modes in an initialized directory at any time with `hgit mode <mode>`.

---

## Before & After

### `git status`

**Raw `git status`:**
```text
On branch main
Changes not staged for commit:
  (use "git add <file>..." to update what will be committed)
  (use "git restore <file>..." to discard changes in working directory)
        modified:   src/cli.js
        modified:   src/filter.js
        modified:   package-lock.json

Untracked files:
  (use "git add <file>..." to include in what will be committed)
        test/export.test.js

no changes added to commit (use "git add" and/or "git commit -a")
```

**HasuGit `git status`:**
```text
branch: main
modified(3): M src/cli.js, M src/filter.js, M package-lock.json
untracked(1): test/export.test.js
```

### `git diff`

**Raw `git diff`** emits 4-line `diff --git` / `index` / `---` / `+++` headers per file, 3 lines of context (`-U3`) around every hunk, and thousands of lines of `package-lock.json` churn.

**HasuGit `git diff` (default `"diff_format": "compact"`):**
```text
=== M src/filter.js (+4/-1) ===
@@ -12,4 +12,7 @@ export function filterTasks(tasks, opts) {
   return tasks.filter((t) => {
-    if (opts.status && t.status !== opts.status) return false;
+    if (opts.status && t.status !== opts.status) return false;
+    if (opts.tag && !t.tags.includes(opts.tag)) return false;
+    if (opts.priority && t.priority !== opts.priority) return false;
+    if (opts.overdue && (!t.dueDate || t.status === "done" || t.dueDate >= opts.overdue)) return false;
     return true;
[hasugit: omitted 1 noisy file(s): package-lock.json (+1420/-1180) — run 'git --raw diff -- package-lock.json' to inspect]
```

For a complete export, use `git diff --binary`. For text patches, use `git diff --patch`. These requests and `"diff_format": "unified"` pass Git output through unchanged, including lockfiles, full context and large files. Use `git --raw diff HEAD^ HEAD -- path` to inspect a specific change in the active repository.

### Repeated edits

HasuGit groups three or more consecutive modified files when their complete compact hunks match. For example, a rollout that changes three labels and one timeout might look like this.

```text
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

The group shares the displayed hunks. The files can differ outside the displayed context. HasuGit compares coordinates, context, whitespace and line endings before applying line limits. A different edit ends the group. The path list and shared hunks must fit in full. File mode changes, renames, copies, symlinks, submodules and binary changes stay separate.

Use `git diff -- eu.ini` to see the original Git patch for one member. To keep individual compact headers throughout a project, set `"group_repeated_edits": false` in `.hasugit.json`. Existing projects inherit grouping when upgraded to v0.3.0.

### Finding changes in large diffs

When a broad diff reaches its line limit, HasuGit lists the remaining files. For a modified file, `@-30` means the first edit deletes line 30 in the old file. `@+10` means it adds line 10 in the new file. A hunk count tells you when there are several sections to inspect.

```text
[hasugit: summary only for 2 files — read selected paths together, e.g. 'git --raw diff --cached -- src/menu.go src/view.go']
  M src/menu.go (+2/-2) @-30
  M src/view.go (+12/-8) @+10 [3 hunks]
```

Keep the original revisions and options when requesting details. For example, `git --raw diff --cached -- src/menu.go src/view.go` retrieves both staged patches in one call. Use `git --raw diff --cached` to review everything staged.

Compact `git log` and `git show HEAD` also display the author's name in brackets. The author field omits email addresses. Use `git log --format='%h %an <%ae> %s'` for exact attribution.

### Tracking follow-up reads

`hgit doctor` reads this project's local metrics and suggests where you might reduce repeated reads. `hgit stats --json` includes the same counts under `efficiency`. For example, a compact diff followed by `git --raw diff` on the same changes counts as a broad reread. A request for `git diff -- src/menu.go` counts as a targeted read. These counts can overlap.

The shim records command arguments (up to 160 characters), sizes, estimates and read fingerprints in `.hasu-git/metrics.jsonl`. Arguments may include sensitive paths or commit messages. Keep the log private. `hgit stats --reset` clears it. [See how matches and estimates work](docs/architecture.md#local-measurements).

---

## CLI Reference

<details>
<summary>Show commands, bypass options and environment variables</summary>

| Command | Description |
| :--- | :--- |
| `hgit init [--mode <m>] [--diff-format compact\|unified] [--no-seed] [--allow-push]` | Initialize HasuGit in the current directory (`shadow`, `compress-only`, or `passthrough-log`). |
| `hgit on` / `hgit off` | Enable or disable HasuGit in the current project. |
| `hgit mode <m>` | Switch between `shadow`, `compress-only`, and `passthrough-log`. |
| `hgit status` | Show active state, mode, resolved real `git` path, and cumulative local savings. |
| `hgit checkpoint [msg]` / `hgit cp [msg]` | Snapshot current working tree into `.hasu-git/` (`shadow` mode only). |
| `hgit rollback [ref]` | Reset working tree to a shadow ref (default `HEAD`). Always saves a safety backup ref `refs/hasugit/backups/<ts>` first (`shadow` mode only). |
| `hgit promote` | Preview working-tree changes against real `.git` (`status --short` + `diff --stat`) and print the squash command. |
| `hgit promote --squash -m "<msg>" [--dry-run] [--include-worktree]` | Commit the clean shadow tree to real Git, then archive the old shadow HEAD and sync to the new commit. `--include-worktree` also includes unstaged changes and non-ignored untracked files. |
| `hgit stats [--json] [--reset]` | Display or reset local metrics from `.hasu-git/metrics.jsonl`. |
| `hgit doctor [--json]` | Report repeated reads, full rereads and calls that increased estimated tokens. Read-only. |
| `hgit shim install [--dir <path>]` | Copy the `hgit` binary into `<path>` as `git` (`git.exe` on Windows). |
| `hgit shim env [--dir <path>]` | Print shell commands to prepend the shim directory to `PATH`. |
| `hgit version` / `hgit help` | Print version or usage summary. |

### Bypass & Environment Variables

- `git --real <args...>` — bypass both the shadow repo and compression for a single invocation (runs real system `git`).
- `git --raw <args...>` — keep active repo routing (including `.hasu-git/` in shadow mode) while disabling output compression.
- `HASUGIT_OFF=1` — disable the shim for the current command or shell.
- `HASUGIT_REAL_GIT=/path/to/git` — override automatic real `git` discovery.

</details>

---

## Configuration Reference (`.hasugit.json`)

<details>
<summary>Show the default configuration and field descriptions</summary>

HasuGit generates the following `.hasugit.json` with `hgit init`.

```json
{
  "enabled": true,
  "mode": "shadow",
  "diff_format": "compact",
  "group_repeated_edits": true,
  "context_lines": 1,
  "max_diff_lines": 180,
  "max_file_lines": 90,
  "max_log_entries": 15,
  "block_remote_push": true,
  "ignore_patterns": [
    "package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml", "yarn.lock",
    "bun.lockb", "Cargo.lock", "go.sum", "poetry.lock", "uv.lock",
    "Pipfile.lock", "composer.lock", "Gemfile.lock",
    "*.min.js", "*.min.css", "*.min.json", "*.map", "*.snap",
    "*.generated.*", "*.pb.go",
    "dist/*", "build/*", "vendor/*", "node_modules/*"
  ]
}
```

| Field | Default | Meaning |
| :--- | :--- | :--- |
| `enabled` | `true` | Master per-directory switch (`hgit on` / `hgit off`). |
| `mode` | `"shadow"` | `"shadow"`, `"compress-only"`, or `"passthrough-log"`. |
| `diff_format` | `"compact"` | `"compact"` (review summaries) or `"unified"` (original Git diff and show output). |
| `group_repeated_edits` | `true` | Show matching compact hunks once for consecutive files in broad `diff` and `show` reviews. |
| `context_lines` | `1` | Diff context lines when `-U<N>` / `--unified=N` / `-W` is not explicitly passed. |
| `max_diff_lines` | `180` | Compact review line budget (`0` = unlimited). Additional files have summaries with a shared example for retrieving a full patch. |
| `max_file_lines` | `90` | Per-file line cap inside multi-file diffs (`0` = unlimited). Ignored when a path is explicitly requested. |
| `max_log_entries` | `15` | Default cap on `git log` entries when `-n` / `--max-count` is not explicitly passed (`0` = unlimited). |
| `block_remote_push` | `true` | Reject `git push` while in `shadow` mode (bypass with `git --real push`). |
| `ignore_patterns` | *(see above)* | Glob/basename patterns omitted from broad diffs with line-count summaries. Never applied when the path is explicitly requested. |

</details>

---

## Comparison: HasuGit vs. RTK vs. ShadowGit + `shadowgit-mcp`

| Dimension | HasuGit (`hgit`) | RTK (`rtk-ai/rtk`) | ShadowGit + `shadowgit-mcp` (`blade47/shadowgit-mcp`) |
| :--- | :--- | :--- | :--- |
| **Primary focus** | Git shadow sandbox + transparent `git` output compression + squash promote | Token compression across 100+ developer CLIs (git, tests, linters, docker, cloud) | Automatic background snapshot app + visual AI session review + read-only MCP history |
| **How agents use it** | Transparent `PATH` shim (`git` works unchanged in any agent/shell, per-directory opt-in) | Agent-specific hooks (e.g., Claude Code `PreToolUse` rewrites `git status` to `rtk git status`) | MCP server (`stdio`) configured per AI client; read-only `git_command` tool against shadow snapshots |
| **Isolated shadow repo** | Yes (`.hasu-git/`, `checkpoint`, `rollback`, `promote --squash`) | No (runs against real repo) | Yes (continuous background snapshots managed by desktop app) |
| **CLI output compression** | Git only (`status`, `diff`, `show`, `log`, `commit`, exit-0 CRLF collapse) | Broadest coverage (100+ tools, `rtk gain` dashboard) | Not a CLI output compressor |
| **Runtime & daemon** | Single Go binary, stdlib-only, zero daemon | Single Rust binary (OSS CLI has no daemon; optional engine components) | Desktop background app (macOS/Windows/Linux) + Node.js MCP server |
| **License** | MIT | Apache-2.0 (core/OSS edition) / BUSL-1.1 (engine components) | Commercial desktop app (one-time license); `shadowgit-mcp` server is MIT |

**When to choose which:** If you want broad token savings across test runners, linters, `docker`, and package managers, RTK covers far more commands (and pairs cleanly with HasuGit if you exclude git rewrites in RTK). If you want continuous GUI snapshots, visual architecture rules, and MCP session queries, ShadowGit Desktop + `shadowgit-mcp` is built for that. HasuGit is for developers who want a zero-daemon, MIT-licensed, agent-agnostic `git` shim that isolates noisy agent commits and squashes them cleanly into real `.git`.

---

## Controlled A/B Benchmark

We measured Git output with the `o200k_base` tokenizer during v0.3.0 development. Each experiment answers a different question. The results exclude prompts, model reasoning, tool wrappers and billing effects.

Across [25 public pull requests](benchmarks/reviewbench/README.md), the median reduction in Git output tokens was **72.5%** for the first diff. Across [three of those PRs](benchmarks/reviewbench/README.md#three-more-reviews), reviewers used **9.3% fewer** Git output tokens in total after follow-up reads. On FastImage, both reviewers read the entire patch again and used **26.1% more** than with Git.

| Experiment | What we measured | Result |
| --- | --- | --- |
| [25 public PRs](benchmarks/reviewbench/README.md) | First diff against Git | Median reduction of 72.5%. All 735 paths appeared, including 576 with summaries only. All 125 checks of explicit output matched Git byte for byte. |
| [JavaScript, Java and Ruby](benchmarks/reviewbench/README.md#three-more-reviews) | Git output including follow-ups across three PRs | 40,656 tokens in 13 calls versus 44,839 in 7 calls for Git. All 18 reviewers answered six questions correctly. |
| [Pika](benchmarks/reviewbench/README.md#pika-review) | Follow-up reads at two reasoning settings on one PR | 4.2% more tokens than Git at Low and 37.6% fewer at High. All 12 reviewers answered six questions correctly. |
| [Parcel](benchmarks/parcel/README.md) | Finding 20 planted defects across 100 files | All four reviewers found all 20. Output fell by 81.1% at Low and 9.5% at High versus v0.2.3. |

The public PRs contained no runs of identical compact edits. Parcel had five such groups. With one or two trials per condition, these results cover the examples above. Running the [replay script](benchmarks/reviewbench/measure.py) measures the cost of recorded reads. A new blind review is needed to measure which reads an agent chooses.

<details>
<summary>Earlier experiments with v0.2.2 and older builds</summary>

In a [100-file code review pilot](benchmarks/parcel/README.md) on v0.2.2, all four reviewers found 20 of 20 planted defects. After follow-up reads, total Git output ranged from 5.6% less to 24% more than the corresponding plain-output run.

### Same Git commands, with and without compression

In one local Python task on commit `4369fc4`, the agent ran 11 Git commands. We compared the output it received with the full output for the same operations and counted tokens with `o200k_base`. These figures cover Git output only.

| Measurement | Raw | Delivered | Reduction |
| :--- | ---: | ---: | ---: |
| All 11 Git commands | 2,494 | 1,806 | 27.6% |
| Of those, `git log -4` | 251 | 70 | 72.1% |
| Of those, `git diff` | 881 | 724 | 17.8% |
| Of those, `git status --short --branch` (one call) | 7 | 7 | 0% |

A separate agent using ordinary Git ran nine commands and received 1,973 Git tokens. The agents chose different commands and wrote different code. The difference between those runs cannot establish how much compression saves across a full session.

### Earlier Node.js experiment

We ran a single controlled A/B experiment (**n = 1 per arm**, so treat these numbers as indicative rather than a universal guarantee) on a 3-phase software engineering task in a Node.js CLI repository (`taskledger`): feature implementation, lockfile/minified-fixture refresh, and a multi-commit `git diff` self-review. Both arms received identical prompts and acceptance criteria; the control arm ran `passthrough-log` (unmodified git output) and the treatment arm ran `shadow` mode.

| Metric | Result |
| :--- | :--- |
| **Internal `git` output token reduction** (all git calls) | **74.2%** |
| **Lockfile / minified-fixture churn scenario** | **89.4%** |
| **Correctness & tests** | **8/8** unit tests + all acceptance checks passed in both arms |

The original report also listed 48.9% for total tokens delivered. The published data lacks the raw totals needed to determine whether that was the share delivered or the reduction. We exclude it from the savings estimates.

</details>

---

## Changes in v0.2.3

- **Stash** — The enabled shim blocks `git stash --all` and `git stash -a`, even with `--raw`. Use `git stash push -u` to include untracked files while keeping ignored files in place. Before a stash resets working files, the shim checks that Git ignores HasuGit's metadata and that the index contains none of it.
- **Checkpoints** — If a checkpoint would replace a staged version with different working files, it stops. Commit that version first or intentionally unstage it. A failed checkpoint leaves the original shadow index intact.
- **Rollback and promotion** — Rollback stops before replacing a nested Git repository or removing staged HasuGit metadata. Backups exclude independent untracked repositories. Promotion reserves both indexes so a second writer gets a lock error instead of losing staged work during synchronization. Working files remain shared.
- **Initialization** — If the initial snapshot fails, fix the reported issue and retry `hgit init`. The failed attempt leaves the previous mode and metrics in place.
- **Review output** — Mixed staged and unresolved diffs, `git diff .` and `git status --show-stash` retain Git's output. Rename recovery commands include both paths, and compact logs retain merge parents.

## Safety Guarantees (What Is Never Altered)

- **Non-zero exit codes:** Whenever real `git` fails (exit code != 0), `stdout`, `stderr`, and exit status pass through byte-for-byte unchanged. CRLF warning collapsing runs **only** on exit `0`.
- **Machine-readable & file-output flags:** `--porcelain`, `-z`, `--raw`, `--stat`, `--numstat`, `--shortstat`, `--name-only`, `--name-status`, `--format` / `--pretty`, `--output=`, and similar plumbing/formatting flags pass through byte-identical.
- **Patch and object output** — `-p`, `-u`, `--patch`, `--binary`, `--full-index`, explicit context flags and `git show <ref>:<path>` preserve Git output. Compact `show` handles HEAD and its ancestors. Other object expressions pass through intact.
- **Explicitly requested paths:** `git diff -- <file>` and `git diff <file>` (including from subdirectories or with `-C <dir>`) are never filtered by `ignore_patterns` and never truncated by line budgets.
- **Merge-conflict diffs:** Combined conflict diffs (`diff --cc`) pass through raw.
- **Project roots** — `hgit init` rejects ordinary subdirectories of another project. Nested Git repositories and worktrees retain their own boundaries. The shim follows directory symlinks when resolving `-C`.
- **Rollback** — `hgit rollback` stops if it cannot create a backup or if a target path collides with ignored local files. Inspect a saved file with `git --raw show <backup-ref>:path`. When the staged tree differed from HEAD, `git --raw show <backup-ref>^2:path` reads the staged version.
- **Promotion** — A rejected hook leaves the original real index intact. If a hook changes the committed tree, the real commit already exists. HasuGit returns an error and skips shadow sync. Inspect `git --real show HEAD` before proceeding. Successful sync archives the previous shadow HEAD under `refs/hasugit/pre-promote/` and a displaced sibling branch under `refs/hasugit/pre-promote-branch/`.
- **Cleanup** — In enabled projects the shim blocks direct destructive `git clean -x`, `-X` and negated exclude patterns. Dry runs remain available. Direct system Git, `--real`, disabled shims, aliases and external tools can still delete local history.
- **Local excludes** — New shadow repositories inherit the real repository’s `info/exclude` at creation. Later changes to these files are independent. Review both before saving local drafts.
- **Repository selection:** An invalid configuration or missing shadow repository stops ordinary shadow commands. Inspect the project before reinitializing. Management commands such as `rollback` and `promote` reject inherited repository overrides including `GIT_INDEX_FILE` and `GIT_DIR`.
- **Unix passthrough** — On Linux and macOS, passthrough invocations replace the shim process via `execve`, preserving TTY behavior, exit codes, and signals identically to calling real `git` directly.

---

## Honest Tradeoffs & Limitations

- **Token estimates** — `hgit stats` uses a dependency-free lexical estimate. The size and even the direction of the measured savings can change with a model-specific tokenizer. The report compares the same Git calls before and after compression. An agent using plain Git may choose different calls.
- **Interactive output** — Use `git --raw <command>` to inspect full Git output while retaining shadow routing. Use `git --real <command>` only when you intend to access the real repository.
- **Buffered output for compressed subcommands:** Compressed subcommands (`status`, `diff`, `show`, `log`, `commit`) buffer output in memory before writing, so streaming and interactive pagers only apply on passthrough commands and inactive folders.
- **Shared working tree in `shadow` mode:** `.hasu-git/` isolates Git metadata and history, not a second copy of your files on disk. `hgit rollback` (or `git reset --hard`) modifies files in your working tree — only `hgit rollback` creates a HasuGit backup first. Ignored, untracked files are outside the snapshot.
- **Windows `PATH` ordering:** Windows composes effective `PATH` as `Machine PATH + User PATH`, and Git for Windows installs into Machine `PATH`. Placing a shim in User `PATH` will never shadow `git.exe`. `scripts/install.ps1` solves this without admin rights by prepending the shim in your PowerShell `CurrentUserAllHosts` profile (`profile.ps1`). New PowerShell tabs pick it up automatically, but `cmd.exe`, Git Bash, and tools invoked with `powershell -NoProfile` do not load `profile.ps1` (either launch your agent from a PowerShell tab so it inherits `PATH`, or prepend `%LOCALAPPDATA%\HasuGit\shim` manually).
- **WSL boundary:** The Windows `git.exe` shim does not apply inside WSL, and the Linux shim does not apply in Windows PowerShell/`cmd.exe`. Install both if you work across both sides.

---

## Uninstall

For a standalone download, close any terminals using the temporary PATH and remove the downloaded program and the shim it installed. For a Go install, remove `hgit` and its `shim/git` copy from your Go binary directory. Keep your system Git installation.

If you used an installer script, run the matching command from the source directory.

**Windows (PowerShell):**
```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1 -Uninstall
```

**Linux / WSL / macOS:**
```bash
bash ./scripts/install.sh --uninstall
```

The installer scripts remove the installed `hgit` binary, the `git` shim, the User `PATH` entry (Windows), and the `# >>> hasugit >>>` profile/rc blocks. Per-project `.hasugit.json` and `.hasu-git/` directories are intentionally left untouched so no shadow history is silently deleted; remove them manually in any project you are done with.

---

## FAQ

<details>
<summary>Why Go?</summary>

- **Startup** — The shim starts a compiled executable for each call. The [benchmark](benchmarks/reviewbench/README.md#reproduce) reports local wall times, including startup.
- **Trivial cross-compilation:** `CGO_ENABLED=0` produces static binaries for Windows, Linux (`amd64`/`arm64`), and macOS (`amd64`/`arm64`) from a single machine with no cross-linkers or SDK setup.
- **Stdlib-only auditability:** `go.mod` has zero external dependencies. A `git` shim sits in front of every repo you touch; keeping the whole codebase small, plain Go stdlib makes it quick to audit from top to bottom.

</details>

---

## Building from Source & Contributing

Requires Go 1.22+.

```bash
go test -count=1 ./...
go vet ./...

# Single-host build:
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o hgit ./cmd/hgit
```

On Windows, `scripts/build.ps1` cross-compiles all release targets in one step:

- `bin/hgit.exe` and `bin/shim/git.exe`
- `dist/linux-amd64/hgit` and `dist/linux-arm64/hgit`
- `dist/darwin-arm64/hgit` and `dist/darwin-amd64/hgit`

Contributions are welcome. Please keep the binary standard-library-only, maintain zero network calls and zero telemetry, and include unit + real-`git` integration tests for new flags or edge cases.

---

## License

MIT License — see [LICENSE](LICENSE).

---

<details>
<summary>Meet Hasu (mascot concept sheet)</summary>
<p align="center">
  <img src="assets/hasu-concept.jpg" alt="Hasu mascot concept sheet" width="760">
</p>
</details>
