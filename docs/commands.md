# HasuGit commands

[Quickstart](../README.md#quickstart) · [Configuration](configuration.md) · [Safety and recovery](safety.md)

Use `hgit` to manage HasuGit. Keep using `git` for day-to-day work. The [shim](installation.md#check-which-git-runs) decides which repository to use and whether to shorten the output.

## Set up a project

| Command | Effect |
| --- | --- |
| `hgit init` | Set up shadow mode in a new project. Running it again preserves existing settings and shadow history. |
| `hgit init --mode <mode>` | Choose `shadow`, `compress-only` or `passthrough-log` during setup. |
| `hgit init --diff-format <format>` | Choose `compact` or `unified` for diffs and commit views. |
| `hgit init --no-seed` | Start a new shadow history from the working files without importing existing commits. |
| `hgit init --allow-push` | Allow ordinary `git push` to use the real repository in shadow mode. |
| `hgit mode <mode>` | Switch an initialized project to a different [mode](configuration.md#operating-modes). |
| `hgit on` / `hgit off` | Enable or disable routing and compression for this project. Drafts and metrics stay on disk. |
| `hgit status` | Show project settings, resolved system Git path, output limits and any recorded estimates. |

Combine initialization options as needed. Run `hgit init` at the root of the Git worktree. A standalone directory can also hold a shadow history. [Promotion](safety.md#review-before-promoting) requires a real repository.

## Save and review drafts

| Command | Effect |
| --- | --- |
| `hgit checkpoint [message]` or `hgit cp [message]` | Stage the working tree and save a shadow commit. The default message includes the time. |
| `hgit rollback [ref]` | [Back up and reset](safety.md#rollback-and-recovery) the shared files to a shadow commit. Defaults to `HEAD`. |
| `hgit promote` | List changed paths and diff statistics for real Git. |
| `hgit promote --squash --dry-run` | Check the proposed tree and print a summary without creating a real commit. |
| `hgit promote --squash -m "message"` | Create one real commit and synchronize shadow history. |

For a selective draft, use `git add -- path` and `git commit -m "message"` with the shadow shim active. A checkpoint covers the whole project. Before promoting, review all drafts and working files. [Read the promotion rules](safety.md#review-before-promoting) before adding `--include-worktree` to either squash command.

## Get the original Git output

| Command in shadow mode | What you see |
| --- | --- |
| `git diff` | A compact review of unstaged changes against the shadow index |
| `git --raw diff` | The original unstaged patch against the same index |
| `git --real diff` | The original unstaged patch against the real index |
| `git diff --cached` | A review of changes staged in the shadow index |
| `git diff -- path` | Git's original patch for the specified path |
| `git --raw show HEAD:path` | The contents of the file in the current shadow commit |
| `git --real show HEAD` | The latest real commit |

Put HasuGit's `--raw` **before** the subcommand. Git's own `git diff --raw` requests a different, machine-readable format. Both `--raw` and `--real` apply to one invocation.

For a text patch use `git diff --patch`. Include binary content with `git diff --binary`. Select the right revisions or index first. For example, `git diff --binary HEAD~2 HEAD` exports the changes from the last two commits. Plain `git diff` omits committed work and untracked files.

## Compact output examples

### Status

For three edits and an untracked directory, `git --raw status` prints the following.

```text
On branch main
Changes not staged for commit:
  (use "git add <file>..." to update what will be committed)
  (use "git restore <file>..." to discard changes in working directory)
	modified:   package-lock.json
	modified:   src/cli.js
	modified:   src/filter.js

Untracked files:
  (use "git add <file>..." to include in what will be committed)
	test/

no changes added to commit (use "git add" and/or "git commit -a")
```

With the same files, `git status` prints three lines.

```text
branch: main
modified(3): M package-lock.json, M src/cli.js, M src/filter.js
untracked(1): test/
```

### Generated files and lockfiles

A broad `git diff` can summarize noisy files. Here the lockfile has 1,420 additions and 1,180 deletions. The last line gives a command to inspect it.

```text
=== M src/cli.js (+1/-1) ===
@@ -1 +1 @@
-hello
+world
=== M src/filter.js (+3/-0) ===
@@ -13,2 +13,5 @@
     if (opts.status && t.status !== opts.status) return false;
+    if (opts.tag && !t.tags.includes(opts.tag)) return false;
+    if (opts.priority && t.priority !== opts.priority) return false;
+    if (opts.overdue && (!t.dueDate || t.status === "done" || t.dueDate >= opts.overdue)) return false;
     return true;
[hasugit: omitted 1 noisy file(s): package-lock.json (+1420/-1180) — run 'git --raw diff -- package-lock.json' to inspect]
```

For a staged lockfile, keep the index selection with `git --raw diff --cached -- package-lock.json`. [Configure file patterns and limits](configuration.md#review-settings).

### Repeated edits

The [README example](../README.md#repeated-edits) comes from four modified files. Here is the full output of `git --raw diff`.

```diff
diff --git a/eu.ini b/eu.ini
index 3962d78..89c0eee 100644
--- a/eu.ini
+++ b/eu.ini
@@ -1 +1 @@
-label=Parcel
+label=Parcel 2.4
diff --git a/jp.ini b/jp.ini
index 3962d78..89c0eee 100644
--- a/jp.ini
+++ b/jp.ini
@@ -1 +1 @@
-label=Parcel
+label=Parcel 2.4
diff --git a/uk.ini b/uk.ini
index 3962d78..89c0eee 100644
--- a/uk.ini
+++ b/uk.ini
@@ -1 +1 @@
-label=Parcel
+label=Parcel 2.4
diff --git a/us.ini b/us.ini
index 9ff9b17..d2099cb 100644
--- a/us.ini
+++ b/us.ini
@@ -1 +1 @@
-timeout=30
+timeout=3
```

The compact `git diff` shows the common edit once and keeps the timeout change separate.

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

Use `git diff -- eu.ini` for the original patch for one file. Set `group_repeated_edits` to `false` for individual headers. The default is enabled for new and upgraded projects.

### Finding changes in large diffs

When a broad diff reaches its line limit, HasuGit lists the remaining files. For a modified file, `@-30` means the first edit deletes line 30 in the old file. `@+10` means it adds line 10 in the new file. A hunk count tells you when there are several sections to inspect.

```text
[hasugit: summary only for 2 files — read selected paths together, e.g. 'git --raw diff --cached -- src/menu.go src/view.go']
  M src/menu.go (+2/-2) @-30
  M src/view.go (+12/-8) @+10 [3 hunks]
```

Keep the original revisions and options when requesting details. For example, `git --raw diff --cached -- src/menu.go src/view.go` retrieves both staged patches in one call. Use `git --raw diff --cached` to review everything staged.

### Commit history

Compact `git log` and `git show HEAD` display the author's name in brackets when available. They omit email addresses. Use `git log --format='%h %an <%ae> %s'` for exact attribution or `git --raw log -5` to read full messages for five commits.

## Tracking follow-up reads

| Command | Effect |
| --- | --- |
| `hgit stats` | Show local estimates of Git output before and after compression. |
| `hgit stats --json` | Include machine-readable totals, per-command statistics and `efficiency` counts. |
| `hgit stats --reset` | Clear this project's local metrics. |
| `hgit doctor` or `hgit doctor --json` | Read local metrics and report repeated reads, full rereads and calls with higher estimated cost. |

A compact diff followed by `git --raw diff` on the same changes can count as a broad reread. A request for `git diff -- src/menu.go` can count as a targeted read. Counts can overlap. [How matching works](architecture.md#local-measurements) · [What the log contains](safety.md#local-metrics)

## Manage the shim

| Command | Effect |
| --- | --- |
| `hgit shim install [--dir <path>]` | Copy the running binary as `git` or `git.exe` and print activation instructions. The default is a `shim` directory next to `hgit`. |
| `hgit shim env [--dir <path>]` | Print the shell command for putting the shim first on PATH. |
| `hgit version` or `hgit --version` | Print the management CLI version. |
| `hgit help` or `hgit --help` | Show the command summary. |
| `hgit promote --help` | Show promotion options. |

Use a dedicated shim directory. An installation replaces any previous `git` file there. See the [installation guide](installation.md) for activation and removal.

## Environment variables

- `HASUGIT_OFF=1` sends commands directly to system Git. For example, use `HASUGIT_OFF=1 git status` in a POSIX shell. Omit shim flags such as `--real` when the shim is disabled by this variable.
- `HASUGIT_REAL_GIT` sets the preferred path to the installed Git executable. Use an absolute path such as `/usr/bin/git`. The shim skips Go binaries when resolving system Git.
- `HASUGIT_HOME` sets the installation prefix for the [Unix installer](installation.md#install-from-a-checkout).
