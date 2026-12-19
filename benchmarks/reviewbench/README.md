# Git output on public pull requests

We used the [25 PRs in the pinned ReviewBench test split](https://github.com/review-bench/ReviewBench/blob/5aab619cf8521b648027c8741e4a907f2e3e5825/corpus/test/test.json) as a source of real diffs. We measured the opening diff on every PR and ran a separate reading exercise on one PR. ReviewBench's official defect detection metric was outside this experiment.

## Opening diff

We ran `git diff <base>...<head>` once per PR, using full commit IDs. Each tool used its default review formatting. Both HasuGit builds used `compress-only`. The RTK command was `rtk git diff <base>...<head>`.

| Tool | Total stdout tokens | Median reduction per PR vs. Git | Paths found verbatim |
|---|---:|---:|---:|
| Git 2.43.0 | 616,244 | — | 735/735 |
| [RTK v1.4.0](https://github.com/rtk-ai/rtk/releases/tag/v1.4.0) | 115,515 | 41.7% | 591/735 |
| [HasuGit v0.2.3](https://github.com/MaxDeffron/hasugit/releases/tag/v0.2.3) | 60,044 | 72.9% | 735/735 |
| HasuGit v0.3.0-dev | 60,165 | 72.5% | 735/735 |

One PR accounts for 408 paths and 258,259 Git tokens. The median gives each PR equal weight. We looked for each exact byte string from `git diff --name-only -z` anywhere in stdout. Abbreviations can miss this check and a reference in code can satisfy it. This test says little about how much of a change a reviewer understands. We used Git's actual path counts because the manifest disagreed for TechDebtMCP, CrabTrap and Pika.

The development build spent 121 more tokens than v0.2.3 across the corpus. It showed 576 files as summaries, 28 truncation markers and five filtered paths. The old build marked 594 files as summaries, including 18 with no hunks to retrieve. No changes qualified for the repeated-hunk grouping that helped on [Parcel](../parcel/README.md).

All **125 comparisons** against Git succeeded. For each PR we compared stdout and stderr for the shim's `git --raw diff`, Git's `--patch`, `--binary` and `--stat` options, and a diff restricted to the last path. Every command had to exit successfully.

## Pika review

We gave 12 fresh GPT-6.2 Sol reviewers the same six questions about [Pika PR 200](https://github.com/superhighfives/pika/pull/200). Each condition had two trials. Low and High are model reasoning settings. The Git configuration stayed the same across effort levels.

| Effort | Output | Correct answers per trial | Calls per trial | Tokens per trial | Combined change vs. Git |
|---|---|---|---|---|---:|
| Low | Git | 6/6, 6/6 | 2, 2 | 17,317 and 17,317 | — |
| Low | v0.2.3 | 6/6, 6/6 | 3, 3 | 16,479 and 10,094 | −23.3% |
| Low | v0.3.0-dev | 6/6, 6/6 | 3, 3 | 16,511 and 19,568 | +4.2% |
| High | Git | 6/6, 6/6 | 2, 2 | 17,317 and 17,317 | — |
| High | v0.2.3 | 6/6, 6/6 | 6, 4 | 10,770 and 19,536 | −12.5% |
| High | v0.3.0-dev | 6/6, 6/6 | 3, 3 | 10,802 and 10,802 | −37.6% |

The development build's first diff cost 2,251 tokens. Both Low reviewers read the entire 11,604-token diff again. Both High reviewers chose two targeted reads. The four development trials used **57,683 tokens in 12 calls**, compared with **56,879 in 16 calls** for v0.2.3 and **69,268 in 8 calls** for Git. Fewer calls alone did not predict lower output cost.

Each reviewer started with `./g diff pr-base...pr-head` and a 20,000-token tool output limit. The short ref names reduce hint length relative to the full hashes above. The wrapper allowed up to five more reads, using the same range followed by `-- path ...` or the full `./g --raw diff pr-base...pr-head`. Reviewers had separate repositories. They could see the output format. We withheld the build label, other trials and answer key. We required a source path for each answer.

<details>
<summary>Questions and scoring key</summary>

1. Where does migration put existing nonempty history and what is cleared? In `Pika/AppDelegate.swift` the entries go into one unnamed palette and the old color history is cleared.
2. What are the JSON export keys, default name and date condition? In `Pika/Services/Exporter.swift` the wrapper has `name` and `colors`, the default is `Color History` and dates appear when the supplied name is nil.
3. With palettes [history, A, B, C, D] and index 3 active, what happens after deleting A? In `Pika/Services/Eyedroppers.swift` index 3 remains active and now selects D.
4. How does saving a named palette affect the active index and entry ID? In `Pika/Services/Eyedroppers.swift` the new last index becomes active and the selected entry ID stays unchanged.
5. What does a positive out-of-range index do in the drawer? In `Pika/Views/ColorHistoryDrawer.swift` the first available palette appears and `isAutoHistory` returns false.
6. Which icon and foreground color does the compliance button use in each state? In `Pika/Views/NavigationMenu.swift` both use `checkmark.shield`, with the accent color when on and primary when off.

</details>

We counted the original command sequences by replaying each call and checking the exit status and combined output length against its recorded values. The questions concern code behavior. They do not measure unprompted bug discovery. With just one task and two trials per condition, the results cannot establish an effort ranking or general savings. Tokens exclude prompts, reasoning, tool wrappers, answers and billing effects.

## Reproduce

Use Linux or WSL with `/usr/bin/git` and Python 3.9+. The first run downloads the manifest and Git objects from the public ReviewBench mirrors into a new cache. It never checks out or executes the PR code. Each comparison uses disposable repositories, a private home directory and temporary shims. The script leaves the installed Git and shell settings alone.

```bash
work=$(mktemp -d)
mkdir "$work/base"
git archive v0.2.3 | tar -x -C "$work/base"
(cd "$work/base" && go build -buildvcs=false -o "$work/hgit-023" ./cmd/hgit)
go build -buildvcs=false -o "$work/hgit-dev" ./cmd/hgit
python3 -B benchmarks/reviewbench/measure.py "$work/cache" "$work/hgit-023" "$work/hgit-dev" --fetch
```

Omit `--fetch` to reuse the cache. Add `--rtk /path/to/rtk` for the optional RTK comparison. We used the published Linux x86-64 musl binary. Add `--tokens` in an environment with `tiktoken==0.14.0` and the `o200k_base` encoding to reproduce the tables. By default the script reports bytes. Token counts use `encode_ordinary` per response, with stdout alone for the corpus and stdout plus stderr for Pika.

[measure.py](measure.py) prints per-PR results and includes the [Pika read sequences](pika.py). The displayed wall times include process startup and depend on the local machine and cache state. Replays measure output for fixed reads. Fresh reviewers are required to test changes in behavior.
