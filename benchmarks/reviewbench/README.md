# Git output on public pull requests

We used the [25 PRs in the pinned ReviewBench test split](https://github.com/review-bench/ReviewBench/blob/5aab619cf8521b648027c8741e4a907f2e3e5825/corpus/test/test.json) as a source of real diffs. We measured the opening diff on every PR and ran 30 guided reading trials across four PRs. ReviewBench's official defect detection metric was outside this experiment.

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

## Three more reviews

We selected three more PRs with different languages and changes that fit in one 20,000-token tool response. We used the Pika protocol with one fresh Sol reviewer per condition per PR. Each reviewer answered six questions and supplied source paths. All 18 scored 6/6. Each cell gives Git calls and output tokens, including follow-up reads.

| PR | Effort | Git | v0.2.3 | v0.3.0-dev | Token change vs. Git |
|---|---|---:|---:|---:|---:|
| [node-postgres #3650](https://github.com/brianc/node-postgres/pull/3650) | Low | 1 / 5,341 | 2 / 2,823 | 2 / 7,075 | +32.5% |
| node-postgres | High | 1 / 5,341 | 2 / 2,823 | 2 / 2,833 | −47.0% |
| [AddressMe #152](https://github.com/AY2526S2-CS2103T-W14-3/tp/pull/152) | Low | 1 / 9,116 | 2 / 11,213 | 2 / 4,667 | −48.8% |
| AddressMe | High | 2 / 10,515 | 3 / 12,612 | 3 / 7,757 | −26.2% |
| [FastImage #165](https://github.com/sdsykes/fastimage/pull/165) | Low | 1 / 7,263 | 2 / 9,134 | 2 / 9,162 | +26.1% |
| FastImage | High | 1 / 7,263 | 2 / 9,134 | 2 / 9,162 | +26.1% |
| **Total** | Both | **7 / 44,839** | **13 / 47,739** | **13 / 40,656** | **−9.3%** |

In the development trials, reviewers who selected paths on AddressMe and node-postgres High used fewer tokens than Git. The other three reviewers requested the entire patch again and used more. The aggregate depends on these choices. We report Pika separately because it had twice as many trials per condition.

We recorded command arguments, exit codes, byte counts and SHA-256 digests of the combined output for these three tasks. The candidate was built from `8461dfc`. We replayed the reads after the pre-PR fixes and verified the output byte for byte. The original reviewers saw the earlier build. One AddressMe reviewer used the shim's `--raw` flag for a targeted read as well as for a full reread. Both calls count.

<details>
<summary>Code behavior checked in each task</summary>

**node-postgres** covered six details of diagnostics in JavaScript.

1. The pool helper traces when `hasSubscribers` is undefined because it tests for an explicit false.
2. The connect snapshot includes total, idle, waiting and maximum counts. A client's prior pool use determines reuse.
3. A falsy release error becomes undefined.
4. Tracing a query requires both tracing enabled and a callback. Otherwise the client calls `enqueue()` directly.
5. The query context carries text, name and row mode. A truthy result adds row count and command.
6. The client helper registers `pg:query` and `pg:connection` with `tracingChannel`.

**AddressMe** covered six details of Java planner notes.

1. The command calls the model's `setNote` and declares itself state-mutating.
2. The address book uses a `LinkedHashMap`, replaces an equal key's value and exposes an unmodifiable view.
3. Notes matching a day are joined in iteration order with two newlines. No match yields null.
4. A write refreshes the planner when the active date exists and matches.
5. An absent JSON notes map is empty. A null note for a valid date raises `IllegalValueException`.
6. The panel shows the initial note when present, then passes updates to `showNote` through a listener.

**FastImage** covered six details of Ruby image resolution handling.

1. The class method returns a pair of densities and a unit, or nil.
2. BMP returns nil for headers below 40 bytes or two zero densities. Otherwise it uses meters.
3. EXIF skips backward offsets and treats a zero denominator as nil for that axis.
4. A JFIF segment before a scan or frame takes precedence over earlier EXIF data. Unit zero means no units.
5. PNG reads `pHYs` and maps 1 to meters and other unit bytes to no units. Encountering `IDAT` or `IEND` first returns nil.
6. TIFF needs both axes and defaults to inches when the unit tag is absent.

</details>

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

Omit `--fetch` to reuse the cache. Add `--rtk /path/to/rtk` for the optional RTK comparison. We used the published Linux x86-64 musl binary. Add `--tokens` in an environment with `tiktoken==0.14.0` and the `o200k_base` encoding to reproduce the tables. By default the script reports bytes. Token counts use `encode_ordinary` per response, with stdout alone for the corpus and stdout plus stderr for the guided exercises.

[measure.py](measure.py) prints per-PR results and replays [all 30 read sequences](reviews.py). The displayed wall times include process startup and depend on the local machine and cache state. Replays measure output for fixed reads. Fresh reviewers are required to test changes in behavior.
