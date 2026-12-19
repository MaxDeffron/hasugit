# HasuGit changelog

[Quickstart](README.md#quickstart) · [Upgrade instructions](docs/installation.md#upgrade) · [All releases](https://github.com/MaxDeffron/hasugit/releases)

## v0.3.0

[Release and downloads](https://github.com/MaxDeffron/hasugit/releases/tag/v0.3.0) · [Changes since v0.2.3](https://github.com/MaxDeffron/hasugit/compare/v0.2.3...v0.3.0)

- **Repeated edits.** Compact reviews group consecutive files with matching hunks and list every path. Different edits stay separate. [See an example](docs/commands.md#repeated-edits) or turn off `group_repeated_edits` in the [configuration](docs/configuration.md).
- **Large diffs.** Summaries locate the first change in each modified file and show how to read several full patches in one command. [Read the hints](docs/commands.md#finding-changes-in-large-diffs).
- **Attribution.** Compact `git log` and `git show HEAD` retain author names when available.
- **Local diagnostics.** `hgit doctor` reports repeated reads and calls that increased estimated output. `hgit stats --json` exposes the counts under `efficiency`. [See the measurements](docs/architecture.md#local-measurements).
- **Downloads.** GitHub build attestations cover the five release programs and `checksums.txt`. [Verify a download](docs/installation.md#verify-a-download).
- **Benchmarks.** Published [replay scripts and results](benchmarks/README.md) for public pull requests and a 100-file review exercise.

## v0.2.3

[Changes since v0.2.2](https://github.com/MaxDeffron/hasugit/compare/v0.2.2...v0.2.3)

- **Stash.** The enabled shim blocks `git stash --all` and `git stash -a`, even with `--raw`. Use `git stash push -u` to include untracked files while keeping ignored files in place. Before a stash resets working files, the shim checks that Git ignores HasuGit's metadata and that the index contains none of it.
- **Checkpoints.** If a checkpoint would replace a staged version with different working files, it stops. Commit that version first or intentionally unstage it. A failed checkpoint leaves the original shadow index intact.
- **Rollback and promotion.** Rollback stops before replacing a nested Git repository or removing staged HasuGit metadata. Backups exclude independent untracked repositories. Promotion reserves both indexes so a second writer gets a lock error instead of losing staged work during synchronization. Working files remain shared.
- **Initialization.** If the initial snapshot fails, fix the reported issue and retry `hgit init`. The failed attempt leaves the previous mode and metrics in place.
- **Review output.** Mixed staged and unresolved diffs, `git diff .` and `git status --show-stash` retain Git's output. Rename recovery commands include both paths, and compact logs retain merge parents.

## v0.2.2

[Changes since v0.2.1](https://github.com/MaxDeffron/hasugit/compare/v0.2.1...v0.2.2)

- Resolved physical working directories when routing Git commands through symlinks.
- Added checks for destructive cleanup and rollback conflicts with ignored files.
- Preserved explicit patches, object reads, file modes and merge state. Review hints keep the original comparison.
- Checked the committed tree before synchronizing shadow history after promotion.

## v0.2.1

[Changes since v0.2.0](https://github.com/MaxDeffron/hasugit/compare/v0.2.0...v0.2.1)

- Added checks for ambiguous repository selection and staged work during promotion.
- Recorded staged content separately in rollback backups when it differed from HEAD.
- Required `--include-worktree` for an intentional squash of uncommitted working files.
- Preserved filenames that resemble Git status messages.

## v0.2.0

[Source at v0.2.0](https://github.com/MaxDeffron/hasugit/tree/v0.2.0)

- Introduced the `hgit` CLI, the per-project Git shim, shadow checkpoints and squash promotion.
- Added platform-specific installers and detection of other Go-based shims when locating Git.
