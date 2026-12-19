# Parcel code review pilot

On 2026-12-19 four independent GPT-6.2 Sol reviewers examined the same 100-file change on HasuGit [v0.2.2](https://github.com/MaxDeffron/hasugit/commit/3a84d820dc4065d8c26b5a9b897dea0928f5af42). Each reviewer found all 20 planted defects. The compact first diff used 70.2% fewer tokens. Including follow-up reads changed the result substantially.

| Reasoning | Git output mode | Defects found | Git calls | Output bytes | Output tokens | Change vs. plain |
|---|---|---:|---:|---:|---:|---:|
| Low | passthrough-log | 20/20 | 2 | 24,810 | 9,219 | — |
| Low | compress-only | 20/20 | 6 | 30,663 | 11,431 | +24.0% |
| High | passthrough-log | 20/20 | 4 | 34,096 | 13,537 | — |
| High | compress-only | 20/20 | 8 | 34,195 | 12,774 | −5.6% |

Each row represents one run on one synthetic example with a detailed specification. Reviewers received the same instructions and no answer key or defect count. The output format was visible to them. The comparison measures Git output only. It excludes reasoning, prompts, tool wrappers and final answers. This experiment cannot rank models, estimate total session cost, or predict average savings on real projects.

## What drove the difference

The first diff cost 8,960 tokens with plain output and 2,670 with compression. Both compact reviewers then spent 7,630 tokens reading the full documentation and warehouse diffs. The docs contained only cosmetic edits. Two of the 40 warehouse files contained real defects. The High reviewer using plain output spent another 4,318 tokens checking the index and status.

A useful follow-up would test whether showing repeated edits once, with all exceptions and their paths visible, reduces those extra reads. Keep exact exports and explicit file requests intact. Use new unseen examples, repeat each condition, and track missed defects and false positives alongside tokens and calls.

## Reproduce the inputs

Use Linux or WSL with a filesystem supporting executable bits and symlinks. The original used Git 2.43.0. The Python 3 fixture uses only the standard library and creates a fresh temporary directory. It uses /usr/bin/git and a private shim. It leaves your installed Git and shell settings alone.

```bash
work=$(mktemp -d)
git archive v0.2.2 | tar -x -C "$work"
(cd "$work" && go build -o "$work/hgit" ./cmd/hgit)
python3 benchmarks/parcel/fixture.py "$work/hgit"
```

Give one fresh reviewer each of the printed directory's four subdirectories listed below. The working directory is the case directory. Keep the answer key, other runs and this report out of the reviewer's context. The original task asked each reviewer to run `./g show HEAD:CONTRACT.md` and `./g diff` first, then use at most eight additional read-only Git calls through `./g`. The reviewer had to list introduced regressions by exact path and incorrect behavior without editing files or using other commands. Allow at least 20,000 output tokens per tool call to avoid clipping.

The numbered changes in [fixture.py](fixture.py) are the answer key. Score each distinct behavior once. For example, the lost executable bit and the changed deployment target count separately. The fixture includes a symlink change, an indentation error, reordered imports, a dependency downgrade and a defect in the final file.

## Recorded calls

The two opening calls were common to all four runs. The contract cost 259 tokens. Subsequent commands below omit the `./g` prefix and give tokens per call.

| Directory | Reasoning and output | Follow-up calls in order |
|---|---|---|
| birch | Low plain | None |
| oak | Low compact | `diff -- core` (233), `diff -- export ops zones web` (639), `diff -- docs` (3,815), `diff -- warehouses` (3,815) |
| elm | High plain | `ls-files --stage` (3,596), `status --short --untracked-files=no` (722) |
| ash | High compact | `diff -- export ops zones web` (639), `diff -- warehouses` (3,815), `diff -- docs` (3,815), `diff -- api bin core` (691), `show HEAD:core/batch.py` (34), `diff --name-status` (851) |

For scoring, we replayed the commands from each case's `.hasu-git/metrics.jsonl` in a separate copy and checked each output length against the original byte count. We counted each response independently with `tiktoken` 0.14.0 using `o200k_base` and summed the counts. The built-in `hgit stats` heuristic gave different totals, including the opposite direction for High. The tokenizer is optional for analysis and has no role in the shipped binary.
