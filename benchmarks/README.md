# HasuGit benchmarks

[Back to HasuGit](../README.md) · [Public PRs and replay commands](reviewbench/README.md#reproduce) · [Parcel exercise](parcel/README.md)

We measured Git output with the `o200k_base` tokenizer during v0.3.0 development. Results exclude prompts, reasoning, tool wrappers, answers and billing effects. The tables in the linked reports identify the development builds and baselines.

## What the experiments measured

| Experiment | What we measured | Result |
| --- | --- | --- |
| [25 public PRs](reviewbench/README.md) | First diff against Git | Median reduction of 72.5%. All 735 path strings appeared. HasuGit showed 576 files as summaries. All 125 checks of explicit output matched Git byte for byte. |
| [JavaScript, Java and Ruby](reviewbench/README.md#three-more-reviews) | Git output including follow-ups across three PRs | 40,656 tokens in 13 calls versus 44,839 in 7 calls for Git. All 18 reviewers answered six questions correctly. |
| [Pika](reviewbench/README.md#pika-review) | Follow-up reads at two reasoning settings on one PR | 4.2% more tokens than Git at Low and 37.6% fewer at High. All 12 reviewers answered six questions correctly. |
| [Parcel](parcel/README.md) | Finding 20 planted defects across 100 files | All four reviewers found all 20. Output fell by 81.1% at Low and 9.5% at High versus v0.2.3. |

Low and High refer to reviewer reasoning settings. The three-PR total represents 9.3% fewer output tokens than Git, including follow-ups. On FastImage both reviewers reread the entire patch and used 26.1% more. The opening diff alone cannot predict the cost of a full review.

None of the 25 public PRs qualified for repeated-hunk grouping. Parcel had five groups. The guided public reviews used one or two trials per condition and tested specific questions. Parcel tested discovery of planted defects. The [replay script](reviewbench/measure.py) measures the cost of recorded reads. A new blind review is needed to test which reads an agent chooses.

## Earlier experiments

In a [100-file code review pilot](parcel/README.md) on v0.2.2, all four reviewers found 20 of 20 planted defects. After follow-up reads, total Git output ranged from 5.6% less to 24% more than the corresponding plain-output run.

### Same Git commands, with and without compression

In one local Python task on commit `4369fc4`, the agent ran 11 Git commands. We compared the output it received with the full output for the same operations and counted tokens with `o200k_base`. These figures cover Git output only.

| Measurement | Raw | Delivered | Reduction |
| :--- | ---: | ---: | ---: |
| All 11 Git commands | 2,494 | 1,806 | 27.6% |
| Of those, `git log -4` | 251 | 70 | 72.1% |
| Of those, `git diff` | 881 | 724 | 17.8% |
| Of those, `git status --short --branch` (one call) | 7 | 7 | 0% |

A separate agent using ordinary Git ran nine commands and received 1,973 Git tokens. The agents chose different commands and wrote different code. The difference between those runs cannot establish how much compression saves across a full session.

### Earlier Node.js experiment

We ran one controlled A/B experiment with one agent in each condition. Both agents received identical prompts and acceptance criteria for a Node.js CLI repository called `taskledger`. Each implemented a feature, updated a lockfile and generated files, then reviewed a multi-commit diff. The control arm used `passthrough-log`. The treatment arm used `shadow` mode.

| Metric | Result |
| :--- | :--- |
| **Internal `git` output token reduction** (all git calls) | **74.2%** |
| **Lockfile / minified-fixture churn scenario** | **89.4%** |
| **Correctness & tests** | **8/8** unit tests + all acceptance checks passed in both arms |

The original report also listed 48.9% for total tokens delivered. The published data lacks the raw totals needed to determine whether that was the share delivered or the reduction. We exclude it from the savings estimates.
