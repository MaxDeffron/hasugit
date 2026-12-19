"""Compare Git output on pinned ReviewBench PRs in disposable Linux repositories."""

import argparse
import json
from pathlib import Path
import re
import shutil
import statistics
import subprocess
import tempfile
import time
import urllib.request

from pika import replay


GIT = "/usr/bin/git"
REVISION = "5aab619cf8521b648027c8741e4a907f2e3e5825"
MANIFEST = f"https://raw.githubusercontent.com/review-bench/ReviewBench/{REVISION}/corpus/test/test.json"


def environment(home):
    return {
        "PATH": "/usr/bin:/bin", "HOME": str(home), "LC_ALL": "C", "NO_COLOR": "1",
        "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_TERMINAL_PROMPT": "0",
        "GIT_ALLOW_PROTOCOL": "file", "HASUGIT_REAL_GIT": GIT, "RTK_TELEMETRY_DISABLED": "1",
        "XDG_CONFIG_HOME": str(home / "config"), "XDG_DATA_HOME": str(home / "data"),
    }


def run(repo, env, *cmd):
    result = subprocess.run(cmd, cwd=repo, env=env, capture_output=True, timeout=180)
    if result.returncode:
        raise RuntimeError(f"{cmd} exited {result.returncode}: {result.stderr[:500]!r}")
    return result


def cases(cache, download):
    if download:
        cache.mkdir(mode=0o700)
        with urllib.request.urlopen(MANIFEST, timeout=30) as response:
            data = json.load(response)
        fields = ("nwo", "pr_number", "base", "head", "files_changed")
        rows = [{key: row[key] for key in fields} for row in data]
        (cache / "test.json").write_text(json.dumps(rows))
    rows = json.loads((cache / "test.json").read_text())
    if len(rows) != 25:
        raise ValueError("expected the 25 PR test split")
    for row in rows:
        if not re.fullmatch(r"[\w.-]+/[\w.-]+", row["nwo"], re.ASCII):
            raise ValueError("invalid repository name")
        if not all(re.fullmatch("[0-9a-f]{40}", row[k]) for k in ("base", "head")):
            raise ValueError("invalid commit")
    return rows


def prepare(repo, env, task, source, download):
    base, head = task["base"], task["head"]
    rev = f"{base}...{head}"
    if download:
        source.mkdir(parents=True)
        remote = "https://github.com/review-bench/" + task["nwo"].replace("/", "_") + ".git"

        def fetch_git(*args):
            return run(source, dict(env, GIT_ALLOW_PROTOCOL="https"), GIT, *args)

        fetch_git("init", "-q", "--template=")
        fetch_git("config", "fetch.unpackLimit", "1")
        fetch_git("config", "remote.origin.url", remote)
        fetch_git("config", "remote.origin.promisor", "true")
        fetch_git("config", "remote.origin.partialclonefilter", "blob:none")
        fetch_git("fetch", "-q", "--no-tags", "--no-recurse-submodules", "--depth=80",
                  "--filter=blob:none", "origin", base, head)
        # Materialize the changed blobs before disabling network access.
        fetch_git("diff", "--no-ext-diff", "--no-textconv", "--binary", rev)

    # Import only objects and shallow boundaries. Never copy hooks, worktrees
    # or configuration. Neither phase checks out or runs code from a PR.
    repo.mkdir()
    run(repo, env, GIT, "init", "-q", "--template=")
    for pack in (source / ".git/objects/pack").glob("pack-*"):
        if pack.suffix in (".pack", ".idx"):
            shutil.copyfile(pack, repo / ".git/objects/pack" / pack.name)
    if (source / ".git/shallow").exists():
        shutil.copyfile(source / ".git/shallow", repo / ".git/shallow")
    if run(repo, env, GIT, "merge-base", base, head).stdout.strip().decode() != base:
        raise ValueError(f"unexpected merge base for {rev}")
    run(repo, env, GIT, "update-ref", "refs/heads/pr-base", base)
    run(repo, env, GIT, "update-ref", "refs/heads/pr-head", head)
    run(repo, env, GIT, "symbolic-ref", "HEAD", "refs/heads/pr-head")
    return rev


def measure(repo, env, commands, rev, encode):
    paths = run(repo, env, GIT, "diff", "--name-only", "-z", rev).stdout.split(b"\0")[:-1]
    if not paths:
        raise ValueError(f"no paths for {rev}")
    results = {}
    for name, command in commands.items():
        start = time.perf_counter()
        data = run(repo, env, *command, "diff", rev).stdout
        elapsed = time.perf_counter() - start
        results[name] = dict(
            size=len(encode(data.decode(errors="replace"))) if encode else len(data),
            paths=sum(path in data for path in paths),
            summaries=data.count(b"[summary only") + sum(
                int(n) for n in re.findall(rb"(?m)^\[hasugit: summary only for (\d+) files", data)),
            filtered=sum(int(n) for n in re.findall(rb"(?m)^\[hasugit: omitted (\d+) noisy", data)),
            truncations=data.count(b"lines truncated"),
            groups=data.count(b"identical compact hunks"),
            ms=elapsed * 1000,
        )
    for args in (["--raw", "diff", rev], ["diff", rev, "--patch"], ["diff", rev, "--binary"],
                 ["diff", rev, "--stat"], ["diff", rev, "--", paths[-1].decode()]):
        actual = run(repo, env, *commands["candidate"], *args)
        expected = run(repo, env, GIT, *(args[1:] if args[0] == "--raw" else args))
        if (actual.stdout, actual.stderr) != (expected.stdout, expected.stderr):
            raise ValueError(f"output mismatch for {args}")
    return len(paths), results


def main(args, root):
    encode = None
    if args.tokens:
        import tiktoken
        encode = tiktoken.get_encoding("o200k_base").encode_ordinary
    env = environment(root)
    commands = {"git": [GIT]}
    if args.rtk:
        commands["rtk"] = [args.rtk.resolve(strict=True), "git"]
    for name in ("baseline", "candidate"):
        binary = getattr(args, name).resolve(strict=True)
        run(root, env, binary, "shim", "install", "--dir", root / name)
        commands[name] = [root / name / "git"]

    rows = []
    total = 0
    print("PR paths", *commands, "(tokens)" if encode else "(bytes)", flush=True)
    for i, task in enumerate(cases(args.cache, args.fetch)):
        repo = root / f"{i:02d}"
        source = args.cache / "corpus" / repo.name / "repo"
        rev = prepare(repo, env, task, source, args.fetch)
        run(repo, env, args.baseline.resolve(), "init", "--mode", "compress-only")
        count, row = measure(repo, env, commands, rev, encode)
        rows.append(row)
        total += count
        label = f"{task['nwo']}#{task['pr_number']}"
        print(label, count, *(v["size"] for v in row.values()), flush=True)
        if label == "superhighfives/pika#200":
            replay(commands, lambda *cmd: run(repo, env, *cmd), encode)
    print(f"{len(rows)} PRs, {total} paths, {len(rows) * 5} Git parity checks passed")
    for name in commands:
        totals = {key: sum(r[name][key] for r in rows) for key in rows[0][name] if key != "ms"}
        saved = statistics.median(1 - r[name]["size"] / r["git"]["size"] for r in rows)
        ms = statistics.median(r[name]["ms"] for r in rows)
        print(name, totals, f"median reduction {saved:.1%}, median wall time {ms:.1f} ms")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cache", type=Path, help="local ReviewBench object cache")
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("--fetch", action="store_true", help="download into a new cache directory")
    parser.add_argument("--rtk", type=Path, help="optional RTK executable")
    parser.add_argument("--tokens", action="store_true", help="count o200k_base tokens with tiktoken")
    with tempfile.TemporaryDirectory(prefix="hasugit-review-") as work:
        main(parser.parse_args(), Path(work).resolve())
