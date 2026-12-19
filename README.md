<p align="center">
  <img src="assets/social-preview.png" alt="HasuGit — Shadow Git sandbox and token-saving git shim for AI coding agents" width="100%">
</p>

<p align="center">
  <a href="https://github.com/MaxDeffron/hasugit/actions/workflows/ci.yml"><img src="https://github.com/MaxDeffron/hasugit/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.22+">
  <img src="https://img.shields.io/badge/Dependencies-0%20(stdlib%20only)-2ea44f" alt="Zero Dependencies">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-f48fb1" alt="MIT License"></a>
</p>

# HasuGit (`hgit`)

HasuGit lets a coding agent make local checkpoint commits while you review the final changes for your real branch. It also shortens Git output in projects where you enable it. One Go binary, no daemon or telemetry. MIT licensed.

For example, a plain `git status` with three edits and one new file becomes:

```text
branch: main
modified(3): M src/cli.js, M src/filter.js, M package-lock.json
untracked(1): test/export.test.js
```

[Compare the full output](#before--after) · [Choose a mode](#operating-modes) · [See measured savings](#controlled-ab-benchmark) · [Read the design notes](docs/architecture.md)

**Shadow mode shares your working files.** Commits go into `.hasu-git/` and the shim blocks `git push` by default. Edits and rollbacks change files on disk. Use a separate Git worktree when you need a separate copy of those files. For shorter output with your existing Git history, use `hgit init --mode compress-only`.

---

## 30-Second Quickstart

> **Upgrade to [v0.2.3](https://github.com/MaxDeffron/hasugit/releases/tag/v0.2.3)** to protect shadow history and staged changes. Update both `hgit` and the `git` shim. Check that `hgit version` reports `0.2.3` and that your shell uses the updated shim. [Read the release notes](#changes-in-v023).
>
> **Until you upgrade, avoid `git stash --all` and `git stash -a` in HasuGit projects.** On v0.2.2 Git can remove the shadow history and configuration, and later commands may go to real Git. Keep independent backups of important work.

The [release workflow](.github/workflows/release.yml) publishes binaries and `checksums.txt` to [GitHub Releases](https://github.com/MaxDeffron/hasugit/releases). The `bin/` and `dist/` paths below are local build outputs. The repository tracks source code and build scripts.

### Install via Go (any OS, Go 1.22+)

```bash
go install github.com/MaxDeffron/hasugit/cmd/hgit@v0.2.3
hgit shim install
hgit shim env
```

Run the PATH command printed by `hgit shim env` in your shell. Then enter the root of a Git worktree or a standalone project, run `hgit init` and check `git status`.

### Windows (PowerShell, no admin required)

```powershell
# From the repository root, build with Go or use a local bin\hgit.exe.
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
# (If Windows ExecutionPolicy is Restricted/AllSigned, opt in with -AllowLocalScripts so profile.ps1 can load)

# Open a NEW PowerShell tab, cd into a project, and opt in
hgit init
git status
```

### Linux / WSL / macOS

```bash
# From the repository root, build with Go or use a local dist/<os>-<arch>/hgit.
bash ./scripts/install.sh

# Open a NEW terminal tab (or source ~/.bashrc / ~/.zshrc), cd into a project, and opt in
hgit init
git status
```

### Review and promote

After the agent has committed its work in shadow mode, review both the shadow status and the changes that real Git sees.

```bash
git status
hgit promote
hgit promote --squash --dry-run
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
    zero overhead)                 │       --work-tree=<root>, block `push`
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

### Repeated edits in v0.3.0-dev

The development build groups three or more consecutive modified files when their complete compact hunks match. For example, a rollout that changes three labels and one timeout might look like this.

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

Use `git diff -- eu.ini` to see the original Git patch for one member. To keep individual compact headers throughout a project, set `"group_repeated_edits": false` in `.hasugit.json`. Existing projects inherit grouping when using the development build. The published v0.2.3 binary still prints individual headers.

### Finding changes in v0.3.0-dev

When a broad diff reaches its line limit, HasuGit lists the remaining files. For a modified file, `@-30` means the first edit deletes line 30 in the old file. `@+10` means it adds line 10 in the new file. A hunk count tells you when there are several sections to inspect.

```text
[hasugit: summary only for 2 files — read selected paths together, e.g. 'git --raw diff --cached -- src/menu.go src/view.go']
  M src/menu.go (+2/-2) @-30
  M src/view.go (+12/-8) @+10 [3 hunks]
```

Keep the original revisions and options when requesting details. For example, `git --raw diff --cached -- src/menu.go src/view.go` retrieves both staged patches in one call. Use `git --raw diff --cached` to review everything staged.

Compact `git log` and `git show HEAD` also display the author's name in brackets. The author field omits email addresses. Use `git log --format='%h %an <%ae> %s'` for exact attribution.

### Tracking follow-up reads in v0.3.0-dev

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
| `hgit doctor [--json]` | Report repeated reads, full rereads and calls that increased estimated tokens. Read-only, available in v0.3.0-dev. |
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

The development build generates the following `.hasugit.json` with `hgit init`.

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
| `group_repeated_edits` | `true` | Show matching compact hunks once for consecutive files in broad `diff` and `show` reviews. Available in v0.3.0-dev. |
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

On [25 public PRs from ReviewBench](benchmarks/reviewbench/README.md), the median reduction in first-diff tokens was **72.5%** for v0.3.0-dev against Git. All 735 path names appeared in the output, including 576 files with summaries only. All 125 checks of explicit Git output matched byte for byte.

Follow-up reads changed the picture. Across [three additional PRs](benchmarks/reviewbench/README.md#three-more-reviews), v0.3.0-dev delivered **9.3% fewer** Git output tokens than Git, with 13 calls versus 7. Both FastImage reviewers requested the full diff again, spending **26.1% more** than Git on that PR. All 18 reviewers answered six questions correctly. Each condition had one run per PR.

In a separate [Pika exercise](benchmarks/reviewbench/README.md#pika-review), all 12 reviewers answered six questions correctly. Across two trials per condition, v0.3.0-dev delivered **4.2% more** Git output tokens than Git at Low effort and **37.6% fewer** at High. These exercises measure guided code reading and exclude model reasoning and other session costs.

On the [Parcel review benchmark](benchmarks/parcel/README.md), v0.3.0-dev showed all 98 unfiltered files without truncation in 141 lines. Two filtered files needed one targeted read. All four fresh Sol reviews across v0.2.3 and v0.3.0-dev identified the 20 planted defects. Including follow-up calls, Git output fell by 81.1% for Low and 9.5% for High against v0.2.3. Each condition had one run on the same synthetic change.

In a [100-file code review pilot](benchmarks/parcel/README.md) on v0.2.2, all four reviewers found 20 of 20 planted defects. The first compact diff used 70% fewer tokens. After follow-up reads, total Git output ranged from 5.6% less to 24% more than the corresponding plain-output run. Each condition had one run.

### Same Git commands, with and without compression

In one local Python task on commit `4369fc4`, the agent ran 11 Git commands. We compared the output it received with the full output for the same operations and counted tokens with `o200k_base`. These figures cover Git output only.

| Measurement | Raw | Delivered | Reduction |
| :--- | ---: | ---: | ---: |
| All 11 Git commands | 2,494 | 1,806 | 27.6% |
| Of those, `git log -4` | 251 | 70 | 72.1% |
| Of those, `git diff` | 881 | 724 | 17.8% |
| Of those, `git status --short --branch` (one call) | 7 | 7 | 0% |

A separate agent using ordinary Git ran nine commands and received 1,973 Git tokens. The agents chose different commands and wrote different code. The difference between those runs cannot establish how much compression saves across a full session.

<details>
<summary>Earlier Node.js experiment</summary>

We ran a single controlled A/B experiment (**n = 1 per arm**, so treat these numbers as indicative rather than a universal guarantee) on a 3-phase software engineering task in a Node.js CLI repository (`taskledger`): feature implementation, lockfile/minified-fixture refresh, and a multi-commit `git diff` self-review. Both arms received identical prompts and acceptance criteria; the control arm ran `passthrough-log` (unmodified git output) and the treatment arm ran `shadow` mode.

| Metric | Result |
| :--- | :--- |
| **Internal `git` output token reduction** (all git calls) | **74.2%** |
| **Lockfile / minified-fixture churn scenario** | **89.4%** |
| **Correctness & tests** | **8/8** unit tests + all acceptance checks passed in both arms |

The original report also listed 48.9% for total tokens delivered. The published data lacks the raw totals needed to determine whether that was the share delivered or the reduction. We exclude it from the savings estimates.

</details>

---

## In development for v0.3.0

- Compact review groups consecutive repeated edits and lists every member path. Filtered summaries keep mode changes, both sides of renames and binary markers.
- Large diff summaries show the first edit, flag multiple hunks and give a command for reading selected files together. Compact log and show headers preserve author names.
- `hgit doctor` and `hgit stats` track targeted reads, repeated output and full rereads after compact reviews.
- Hunk lines retain carriage returns. Quoted paths containing spaces keep their correct names, and Git's original diff is used for paths that cannot be printed safely.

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
- **Zero-overhead Unix passthrough:** On Linux and macOS, passthrough invocations replace the shim process via `execve`, preserving TTY behavior, exit codes, and signals identically to calling real `git` directly.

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

**Windows (PowerShell):**
```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1 -Uninstall
```

**Linux / WSL / macOS:**
```bash
bash ./scripts/install.sh --uninstall
```

Uninstall removes the installed `hgit` binary, the `git` shim, the User `PATH` entry (Windows), and the `# >>> hasugit >>>` profile/rc blocks. Per-project `.hasugit.json` and `.hasu-git/` directories are intentionally left untouched so no shadow history is silently deleted; remove them manually in any project you are done with.

---

## FAQ

<details>
<summary>Why Go?</summary>

- **Negligible overhead:** The shim adds ~1–3 ms of startup latency, which is noise next to `git`'s own process startup and filesystem I/O (and on Unix, passthrough calls `execve` immediately).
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
