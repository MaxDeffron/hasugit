# How HasuGit handles a Git call

[Quickstart](../README.md#quickstart) · [Modes and configuration](configuration.md) · [Safety and recovery](safety.md)

HasuGit delegates repository operations to the installed Git. Its own responsibilities are selecting the repository, protecting local state, shortening review output and measuring what it delivered. One Go executable provides both entry points. [The executable name](../cmd/hgit/main.go) selects the management CLI (`hgit`) or the shim (`git`).

## Which repository receives the command?

The [shim](../internal/shim/shim.go) resolves the real Git executable and the effective working directory, including `git -C` and directory symlinks. [Configuration discovery](../internal/config/config.go) walks up to the nearest project boundary. A nested `.git` stops the search. With no enabled configuration, ordinary commands go directly to Git.

```text
Agent runs git through the shim
  ├─ --real or HASUGIT_OFF=1 → use system Git directly
  └─ Resolve the directory and look for .hasugit.json
     ├─ Inactive project → use system Git directly
     └─ Active project → apply protections and select repository
        ├─ Remote, interactive or streaming call → direct execution
        └─ Captured call → select output and record local metrics
```

Repository selection and output formatting are independent. The table shows how the two choices interact.

| Command in shadow mode | History and index | Output |
|---|---|---|
| `git diff` | Shadow | Eligible for compact review |
| `git --raw diff` | Shadow | Original Git output |
| `git diff --binary` | Shadow | Original Git patch |
| `git --real diff` | Real | Original Git output |

In `compress-only`, all four commands use the real history. In `passthrough-log`, the shim also leaves the output unchanged. Streaming and interactive commands bypass capture. [Remote operations](safety.md#which-repository-changes) have separate routing rules. Shadow mode blocks a direct `git push` by default and sends `git pull` and `git fetch` to real Git.

## What does a checkpoint isolate?

Shadow mode directs ordinary local Git operations to `--git-dir=<root>/.hasu-git --work-tree=<root>`. A shadow commit leaves the real branch and its index alone. Both histories see the same working files. An agent can therefore include another agent's edits in a checkpoint if they share a directory. **Use a separate worktree for each independent writer.** A rollback changes files on disk, and its backup does not include ignored untracked files.

[Squash promotion](../internal/cli/promote.go) checks both indexes and prepares a proposed tree. By default it must match the shadow commit. Promotion reserves the indexes, commits through Git, checks the resulting tree and then synchronizes the shadow history. A hook can change the real commit during this sequence. When the tree check fails, the real commit may already exist and shadow synchronization stops. Inspect `git --real show HEAD` before retrying.

Direct system Git, shell commands and programs that edit files can bypass the shim. A separate worktree also shares parts of Git's repository state, including refs.

## What can a compact review omit?

[Output selection](../internal/compress/compress.go) preserves errors, explicit patch or machine formats, explicit path selections after `--` and blob reads. The formatter works on buffered output and falls back to Git when the compact stdout would be as large or larger in bytes.

For an ordinary diff the [renderer](../internal/compress/diff.go) keeps paths, modes and hunk coordinates. It can shorten context, summarize generated files, limit lines or show identical compact hunks once for consecutive paths. [Grouping](../internal/compress/repeated.go) compares the complete compact hunks before truncation. A one-line exception ends a group. Matching displayed hunks do not imply identical files.

[File summaries](../internal/compress/summary.go) give the first changed line for edits to existing files and flag multiple hunks. To inspect selected paths, reuse the original range and options. For example, follow `git diff HEAD~2..HEAD` with `git --raw diff HEAD~2..HEAD -- api.go api_test.go`. To export a patch with binary changes use `git diff --binary HEAD~2..HEAD`.

The [compact log](../internal/compress/log.go) repeats the author's display name on each entry so that a single copied line retains its attribution. It omits the address and skips names that look like email addresses. In the [public 40-commit capture](https://github.com/zuwasi/rtk-token-benchmark/tree/9803a553838ae59e66c31a55295dd57e56a94fe0/out/git_log), all 40 names were available at a cost of 1,738 output tokens, up from 1,511 without names. Git's original output used 7,468. We passed the captured stdout to `compress.Apply` with `log -40` and counted `o200k_base` tokens. For an exact identity field use an explicit Git format.

## Local measurements

`hgit stats` estimates tokens with a local heuristic. A model-specific tokenizer can change both the size and direction of the estimated savings. The report compares output for the same calls. An agent using plain Git might choose different calls.

For captured commands the shim writes one [event](../internal/metrics/metrics.go) to `.hasu-git/metrics.jsonl`. It records time, mode, subcommand, a shortened argument string, exit status, duration, sizes and estimated tokens. The log can contain private arguments. Git output itself stays out of the event. A failed metrics write does not change Git's exit code. The metrics reader, writer and reset command reject existing symlinks at the metadata directory or log path. These checks assume the paths remain stable during the operation.

[Read matching](../internal/metrics/efficiency.go) uses a fingerprint of the directory, effective argument list and original stdout for successful, nonempty `status`, `log`, `diff` and `show` calls. It compares up to eight previous captured calls within five minutes in the same mode. A matching compact diff followed by a full `git --raw diff` can be classified as a broad reread. Git's own `git diff --raw` requests a different output format. Ambiguous selections can go unclassified. Older events still contribute to totals.

`hgit doctor` reports likely patterns. Concurrent sessions can contribute to the same counts, and an intentional second review can look like wasted work. `hgit stats` compares original and delivered output for the calls actually made. To judge whether the tool changed what reviewers chose to read, compare separate runs like the [Pika exercise](../benchmarks/reviewbench/README.md#pika-review) and the [Parcel defect search](../benchmarks/parcel/README.md).
