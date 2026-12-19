# HasuGit, RTK and ShadowGit

[HasuGit quickstart](../README.md#quickstart) · [Measurements](../benchmarks/README.md)

The tools address different parts of a coding session. Start with the task you want to change.

| If you want to… | Start with | What changes |
| --- | --- | --- |
| Give an agent a place to commit drafts before you review them | [HasuGit in shadow mode](../README.md#try-it-in-a-minute) | Ordinary local commits go into a separate history. You can promote the reviewed work as one real commit. |
| Shorten Git output while keeping commits on your branch | [HasuGit in `compress-only` mode](configuration.md#operating-modes) | The shim formats Git output in projects you enable. |
| Shorten output across tests, builds, linters and Git | [RTK](https://github.com/rtk-ai/rtk) | Command filters reduce what an agent reads. Hooks can route supported commands through RTK. |
| Record file saves automatically and inspect them on a timeline | [ShadowGit](https://shadowgit.com/) | A desktop app records local snapshots. An [MCP server](https://github.com/aflsolutions/shadowgit-mcp) can expose that history to an assistant. |

## How the tools fit into a session

**HasuGit** ships as a single [MIT-licensed](../LICENSE) Go executable. A copy named `git` goes first on PATH. The shim shortens output for commands such as `status`, `diff`, `show` and `log`. A draft is saved when the agent or developer commits it or calls `hgit checkpoint`. There is no background service. Shadow mode shares working files with the real repository, so [separate worktrees](safety.md) matter when two agents edit in parallel.

**RTK** provides a Rust CLI with filters for more than 100 commands. For example, an agent can use `rtk git diff` or inspect estimates with `rtk gain`. Its Git filters operate on the repository selected by Git. The [RTK project](https://github.com/rtk-ai/rtk#readme) lists an Apache-2.0 OSS edition, a distribution that also includes BUSL-1.1 engine components and an optional proxy daemon.

**ShadowGit** offers a [commercial desktop app](https://shadowgit.com/) and a separate [MIT-licensed Node.js MCP server](https://github.com/aflsolutions/shadowgit-mcp#readme). An MCP client can query history through the read-only `git_command` tool over standard input and output. The server also documents session tools for pausing automatic commits and creating checkpoints with a compatible app version.

## Comparing Git output

We compared Git, RTK v1.4.0 and two HasuGit builds on [the opening diff of 25 public pull requests](../benchmarks/reviewbench/README.md#opening-diff). The [guided follow-up reviews](../benchmarks/reviewbench/README.md#three-more-reviews) compared Git and HasuGit. Those experiments measure different things. A shorter first response can lead to extra reads.

If you use multiple command filters, choose which one handles Git. Check the executable and [active repository](installation.md#check-which-git-runs) from the agent's own shell. A command rewrite can change which program sees the arguments first.
