# Safety and recovery

[Quickstart](../README.md#quickstart) · [Command reference](commands.md) · [Architecture](architecture.md)

**Shadow mode separates Git history and indexes. Both repositories use the same files on disk.** A checkpoint can collect another person's edits. A rollback changes the files they see. Give each independent writer a separate Git worktree and keep independent backups of important work.

## Which repository changes?

These rules apply when the [shim is active](installation.md#check-which-git-runs) in shadow mode.

| Operation | Destination |
| --- | --- |
| Ordinary `git add`, `git commit`, `git log` and `git diff` | Shadow history and index in `.hasu-git/` |
| `git --raw <command>` | Same routing, original output |
| `git --real <command>` | System Git, bypassing HasuGit routing and protections |
| `git push` | Blocked by default. When allowed, pushes from the real repository. |
| `git pull`, `git fetch`, `git remote`, `git worktree` and `git submodule` | Real repository |
| `hgit promote --squash` | One commit on the current real branch followed by shadow synchronization |

**A pull can move the real branch and edit working files while the shadow branch stays in place.** Finish or set aside the current work before pulling. Check `git status` and `git --real status` afterwards. If the histories diverge, inspect each before checkpointing or promoting.

An agent that calls an absolute Git path, supplies its own Git directory or bypasses the shim can act directly on real Git. `hgit off` disables the shim for this project. Explicit management commands such as `hgit rollback` can still operate on existing shadow history. Use separate filesystem permissions if you need to restrict what a program can write.

## Before starting an agent

1. Inspect `git --real status`. Save any changes you want to keep separate from the agent's work.
2. At the root of a Git worktree, run `hgit init` for a new project. In an existing project, check `hgit status` and the [active Git directory](installation.md#check-which-git-runs).
3. Start the agent in the same terminal. If the agent creates its own shell, verify the Git directory there too.

Initialization adds local exclusions for `.hasu-git/` and `.hasugit.json` to the real repository's `info/exclude`. Linked worktrees share that file. HasuGit leaves the tracked `.gitignore` alone. New shadow repositories inherit the real exclusions once. Later edits to the two exclude files are independent. Review both before saving drafts.

`hgit checkpoint` uses the equivalent of `git add -A` in the shadow repository. It stops if staging would overwrite a different staged version. Commit that version first or intentionally unstage it. Use ordinary `git add -- path` and `git commit` through the shim to select files.

## Review before promoting

Check the full set of drafts. The two-commit range in the [quickstart](../README.md#review-and-promote) applies only to that demo.

```sh
git status
git --real status
git log -5
hgit promote
```

`hgit promote` shows paths and statistics. A new file can appear as `??` with no statistics. `git --real diff` skips untracked files, and a plain `git --raw diff` can be empty after a checkpoint.

For a clean shadow tree seeded from an existing real commit, compare the real branch tip with the shadow tip. Run these commands in Bash, zsh or PowerShell with the shim active.

```sh
git --real rev-parse HEAD
git --raw diff "$(git --real rev-parse HEAD)" HEAD
```

The diff includes new files committed in shadow history. For binary files, inspect the files themselves. If real Git has no commit or the shadow repository lacks the current real commit, stop and inspect the two histories separately. This can happen after a pull or with `--no-seed`. Inspect a specific shadow file with `git --raw show HEAD:path/to/file` and compare with `git --real show HEAD:path/to/file` when that path exists in real Git.

When the contents match your intentions, check the candidate tree.

```sh
hgit promote --squash --dry-run
```

The dry run checks what real Git would stage and reports a summary. It leaves the commit for a separate command. Keep other writers idle during review and promotion. When ready, supply your own commit message.

```sh
hgit promote --squash -m "Add CSV export"
git --real show HEAD
```

- **Staged changes.** Both indexes must be free of staged changes, even with `--include-worktree`. Check `git diff --cached` and `git --real diff --cached`.
- **Uncommitted work.** The default requires a clean shadow worktree and a candidate matching the shadow HEAD tree. Any draft already committed in that tree can be included.
- **Including other files.** Only use `--include-worktree` if you intend to commit **everything real Git would stage with `git add -A`**. This includes unstaged changes and non-ignored untracked files. Inspect those files, then add the flag to both the dry run and the final squash command.
- **Concurrent edits.** Promotion reserves both indexes. A competing writer can get a lock error. The locks do not prevent edits to working files.
- **Hooks.** A rejected commit hook leaves the original real index intact. A hook that changes the committed tree can leave a real commit in place while HasuGit reports an error and skips shadow sync. Inspect `git --real show HEAD` and `git --real status` before retrying.
- **After success.** The previous shadow HEAD is archived under `refs/hasugit/pre-promote/`. A displaced sibling branch is archived under `refs/hasugit/pre-promote-branch/`. Promotion does not push.

## Rollback and recovery

`hgit rollback` resets the shadow working tree to `HEAD`. Pass a shadow commit or ref to choose a different target. This can overwrite tracked files. The command saves a backup under `refs/hasugit/backups/` before resetting. An ordinary `git reset --hard` creates no HasuGit backup.

Rollback stops if the backup fails or the target would overwrite an ignored local file, replace a nested Git repository or remove staged HasuGit metadata. The backup excludes ignored untracked files and independent untracked repositories. Keep those files backed up separately.

To list saved refs while shadow routing is active, run the following command.

```sh
git --raw for-each-ref --format="%(refname)" refs/hasugit/
```

Use the exact ref printed by rollback or listed above. Replace `<backup-ref>` and `path/to/file` in these examples.

| What to inspect | Command |
| --- | --- |
| Saved working file | `git --raw show <backup-ref>:path/to/file` |
| Saved staged version, when the index differed from HEAD | `git --raw show <backup-ref>^2:path/to/file` |
| History before a promotion | `git --raw log -5 <pre-promote-ref>` |

## Cleanup and repository selection

- In enabled projects, the shim blocks destructive `git clean` calls with `-x`, `-X` or negated exclude patterns. Use a dry run and target specific build outputs.
- The shim blocks `git stash --all` and `git stash -a` even with `--raw`. Use `git stash push -u` to include untracked files while keeping ignored files in place. Before a stash resets files, the shim checks the metadata exclusions and index.
- Direct system Git, `--real`, disabled shims, aliases and external tools can delete local history. Avoid cleaning the metadata paths.
- Invalid configuration or a missing shadow repository stops ordinary shadow commands. Inspect the project before reinitializing. Nested repositories have their own boundaries. The shim resolves symlinks when following `git -C`.
- Management commands that work with fixed repository paths reject inherited `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`, `GIT_COMMON_DIR` and `GIT_OBJECT_DIRECTORY`. Check why an override is set before removing it.

## Output and exports

Compact reviews can summarize or omit hunks. Use explicit formats when another program consumes the output.

- **Patches.** `git diff --patch`, `git diff --binary`, `--full-index`, explicit context flags, and `git show <ref>:<path>` preserve Git's output. Use `--binary` for a patch containing binary changes. Specify the index or revisions you intend to export.
- **Paths.** `git diff -- path` preserves the full patch. Explicit file paths bypass ignore patterns and line budgets, including from subdirectories or with `-C`.
- **Machine output.** Formats such as `--porcelain`, `-z`, `--raw`, `--stat`, `--numstat`, `--shortstat`, `--name-only`, `--name-status`, `--format`, `--pretty` and `--output=` pass through. Combined conflict diffs (`diff --cc`) retain Git's output.
- **Errors.** A nonzero Git exit skips compression of stdout and stderr. HasuGit's own checks can reject a command before Git runs. Repeated CRLF warnings can be shortened on successful calls.
- **Buffering.** Compact commands buffer output in memory. Interactive and streaming commands take a separate path. On Unix, direct passthrough replaces the shim process with Git. See [how a call is routed](architecture.md).

## Local metrics

The shim records captured calls in `.hasu-git/metrics.jsonl`. Entries can contain paths and commit messages in the first 160 characters of command arguments, as well as sizes, estimates and read fingerprints. Keep the file private. `hgit stats --reset` clears the log. See [local measurements](architecture.md#local-measurements) for the matching rules and limits.
