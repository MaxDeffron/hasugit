# Configure HasuGit

[Quickstart](../README.md#quickstart) · [Commands](commands.md) · [Safety and recovery](safety.md)

`hgit init` stores the project settings in `.hasugit.json` at the worktree root. The shim reads this file on each invocation. A nested repository or linked worktree has its own project boundary.

## Operating modes

| Mode | Ordinary Git commands use | Shorten output | Block direct `git push` | Checkpoint, rollback and squash |
| --- | --- | --- | --- | --- |
| `shadow` (default) | Local `.hasu-git/` | Yes | By default | Yes |
| `compress-only` | Real Git | Yes | No | No |
| `passthrough-log` | Real Git | No | No | No |

All three enabled modes record [local metrics](safety.md#local-metrics) for captured commands. Use `passthrough-log` to measure a baseline. Use `hgit off` to stop routing, compression and capture for the project. `hgit on` resumes the configured mode.

Switch an initialized project with `hgit mode compress-only`, `hgit mode passthrough-log` or `hgit mode shadow`. A switch keeps the working files and existing shadow history. Returning to shadow mode can reveal differences if the real branch moved in the meantime. [Check both histories](safety.md#which-repository-changes) before committing.

## Default configuration

A fresh `hgit init` uses these values. Missing keys inherit defaults, so older configurations automatically pick up new options such as `group_repeated_edits`. An explicit `ignore_patterns` list replaces the defaults.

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

## Review settings

| Field | Effect |
| --- | --- |
| `enabled` | Per-project switch controlled by `hgit on` and `hgit off`. |
| `mode` | Selects the [operating mode](#operating-modes). Use `hgit mode` to initialize a shadow history when switching for the first time. |
| `diff_format` | `compact` shortens broad reviews. `unified` preserves the original Git output for `diff` and `show`. |
| `group_repeated_edits` | Combine at least three consecutive modified files with identical complete compact hunks. Each path remains visible. |
| `context_lines` | Number of surrounding lines retained in a compact hunk. Explicit context flags such as `-U5` preserve Git's output. |
| `max_diff_lines` | Line budget for a compact review. Additional files get summaries and hints, which can take the output past the budget. |
| `max_file_lines` | Per-file line limit for compact multi-file reviews. |
| `max_log_entries` | Entry limit for compact `git log` unless the caller supplies an explicit count such as `-n 30`. |
| `block_remote_push` | Block direct `git push` in shadow mode. [Other remote operations](safety.md#which-repository-changes) can still use real Git. |
| `ignore_patterns` | File names and glob patterns to summarize in broad diffs. These settings affect review output. They do not change which files Git stages. |

For the three `max_` settings, `0` removes the respective limit. For `context_lines`, `0` keeps only changed lines. Negative values restore the default for each of these four settings.

## Common changes

- **Keep all lockfiles in broad reviews.** Remove the relevant names from `ignore_patterns`, or set the list to `[]` to turn off pattern filtering. Line limits still apply.
- **Keep all paths separate.** Set `group_repeated_edits` to `false`. Other compression settings stay active.
- **Keep full patches and compact logs.** Set `diff_format` to `"unified"`. For one call, `git --raw diff` keeps the active repository and bypasses compression.
- **Read one file in full.** Run `git diff -- package-lock.json`. Explicit paths after `--` bypass review filters and line limits.

[See examples of compact output](commands.md#compact-output-examples) or inspect the [configuration loader](../internal/config/config.go).
