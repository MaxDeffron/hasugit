# Parcel code review pilot

## Repeated edits in v0.3.0-dev

On 2026-12-20, four fresh GPT-6.2 Sol reviewers examined the same 100-file change in `compress-only` mode. Two used the published v0.2.3 Linux binary and two used the development build. Each reviewer received the contract and the same review instructions, with no hints about the defect count or the other runs. We scored distinct regressions by path and behavior against the numbered edits in [fixture.py](fixture.py).

| Reasoning | Build | Defects found | False positives | Git calls | Output bytes | Output tokens | Change vs. v0.2.3 |
|---|---|---:|---:|---:|---:|---:|---:|
| Low | v0.2.3 | 20/20 | 0 | 6 | 30,142 | 11,232 | — |
| Low | v0.3.0-dev | 20/20 | 0 | 3 | 6,534 | 2,119 | −81.1% |
| High | v0.2.3 | 20/20 | 0 | 7 | 34,034 | 12,740 | — |
| High | v0.3.0-dev | 20/20 | 0 | 6 | 31,455 | 11,524 | −9.5% |

The initial compact diff fell from 2,670 to 1,661 tokens. On v0.2.3 it had 249 lines, with 67 summaries and one truncated file. The development build used 141 lines and five groups of repeated edits. Both warehouse exceptions and the final file were visible. Both builds listed two filtered files, a browser bundle and a lockfile. A single targeted read retrieved their patches for 199 tokens.

Both v0.2.3 reviewers spent 7,630 tokens rereading the docs and warehouses. The Low reviewer using v0.3.0-dev needed only the contract, compact diff and targeted read. The High reviewer also requested five individual files together, the entire raw diff (8,960 tokens), and a lookup of missing files that failed (16 tokens). All calls count, including the error.

Each row is **one run**. The fixture was used during development and has unusually repetitive changes. The reviewers could see the output format. These results describe Git output on this example. They exclude prompts, reasoning, tool wrappers and answers. A broader estimate needs repeated trials on unseen changes, including changes with few repeated hunks.

### Replay the recorded reads

Use Linux or WSL and Git 2.43.0 to reproduce the original setup. The script builds disposable repositories and replays each version's recorded commands, including the failed lookup. It measures the cost of the recorded reads. A new blind review is needed to measure discovery or changes in agent behavior.

```bash
work=$(mktemp -d)
mkdir "$work/base"
git archive v0.2.3 | tar -x -C "$work/base"
(cd "$work/base" && go build -buildvcs=false -o "$work/hgit-023" ./cmd/hgit)
go build -buildvcs=false -o "$work/hgit-dev" ./cmd/hgit
python3 -B benchmarks/parcel/replay.py "$work/hgit-023" "$work/hgit-dev"
```

For token counts, add `--tokens` in a Python environment with `tiktoken==0.14.0` and the `o200k_base` encoding available. We counted each response independently, combining stdout and stderr, and checked byte counts and exit codes against the original metrics. The [replay script](replay.py) lists the commands for Low (`oak`) and High (`ash`).

## Original v0.2.2 comparison with Git

On 2026-12-19 four independent GPT-6.2 Sol reviewers examined the same 100-file change on HasuGit [v0.2.2](https://github.com/MaxDeffron/hasugit/commit/3a84d820dc4065d8c26b5a9b897dea0928f5af42). Each reviewer found all 20 planted defects. The compact first diff used 70.2% fewer tokens. Including follow-up reads changed the result substantially.

| Reasoning | Git output mode | Defects found | Git calls | Output bytes | Output tokens | Change vs. plain |
|---|---|---:|---:|---:|---:|---:|
| Low | passthrough-log | 20/20 | 2 | 24,810 | 9,219 | — |
| Low | compress-only | 20/20 | 6 | 30,663 | 11,431 | +24.0% |
| High | passthrough-log | 20/20 | 4 | 34,096 | 13,537 | — |
| High | compress-only | 20/20 | 8 | 34,195 | 12,774 | −5.6% |

Each row represents one run on one synthetic example with a detailed specification. Reviewers received the same instructions and no answer key or defect count. The output format was visible to them. The comparison measures Git output only. It excludes reasoning, prompts, tool wrappers and final answers. This experiment cannot rank models, estimate total session cost, or predict average savings on real projects.

### What drove the difference

The first diff cost 8,960 tokens with plain output and 2,670 with compression. Both compact reviewers then spent 7,630 tokens reading the full documentation and warehouse diffs. The docs contained only cosmetic edits. Two of the 40 warehouse files contained real defects. The High reviewer using plain output spent another 4,318 tokens checking the index and status.

### Reproduce the inputs

Use Linux or WSL with a filesystem supporting executable bits and symlinks. The original used Git 2.43.0. The Python 3 fixture uses only the standard library and creates a fresh temporary directory. It uses /usr/bin/git and a private shim. It leaves your installed Git and shell settings alone.

```bash
work=$(mktemp -d)
git archive v0.2.2 | tar -x -C "$work"
(cd "$work" && go build -buildvcs=false -o "$work/hgit" ./cmd/hgit)
python3 benchmarks/parcel/fixture.py "$work/hgit"
```

Give one fresh reviewer each of the printed directory's four subdirectories listed below. The working directory is the case directory. Keep the answer key, other runs and this report out of the reviewer's context. The original task asked each reviewer to run `./g show HEAD:CONTRACT.md` and `./g diff` first, then use at most eight additional read-only Git calls through `./g`. The reviewer had to list introduced regressions by exact path and incorrect behavior without editing files or using other commands. Allow at least 20,000 output tokens per tool call to avoid clipping.

The numbered changes in [fixture.py](fixture.py) are the answer key. Score each distinct behavior once. For example, the lost executable bit and the changed deployment target count separately. The fixture includes a symlink change, an indentation error, reordered imports, a dependency downgrade and a defect in the final file.

### Recorded calls

The two opening calls were common to all four runs. The contract cost 259 tokens. Subsequent commands below omit the `./g` prefix and give tokens per call.

| Directory | Reasoning and output | Follow-up calls in order |
|---|---|---|
| birch | Low plain | None |
| oak | Low compact | `diff -- core` (233), `diff -- export ops zones web` (639), `diff -- docs` (3,815), `diff -- warehouses` (3,815) |
| elm | High plain | `ls-files --stage` (3,596), `status --short --untracked-files=no` (722) |
| ash | High compact | `diff -- export ops zones web` (639), `diff -- warehouses` (3,815), `diff -- docs` (3,815), `diff -- api bin core` (691), `show HEAD:core/batch.py` (34), `diff --name-status` (851) |

For scoring, we replayed the commands from each case's `.hasu-git/metrics.jsonl` in a separate copy and checked each output length against the original byte count. We counted each response independently with `tiktoken` 0.14.0 using `o200k_base` and summed the counts. The built-in `hgit stats` heuristic gave different totals, including the opposite direction for High. The tokenizer is optional for analysis and has no role in the shipped binary.
