"""Replay the recorded compact review commands in disposable Parcel copies."""

import argparse
from pathlib import Path
import re
import subprocess
import tempfile

from fixture import create_cases


OPENING = ["show HEAD:CONTRACT.md", "diff"]
OLD_READS = ["--raw diff -- export ops zones web", "--raw diff -- warehouses", "--raw diff -- docs"]
WEB = "--raw diff -- web/dist/parcel.min.js web/package-lock.json"
MISSING = "show HEAD:core/rates.py HEAD:core/routes.py HEAD:core/batch.py"

# Calls in the same batch are listed in completion order. The original High
# run on the development build included one failed lookup, charged in full.
BASELINE = {
    "oak": OPENING + ["show HEAD:core/batch.py"] + OLD_READS,
    "ash": OPENING + OLD_READS + ["--raw diff -- api bin core", "--raw diff --name-status"],
}
CANDIDATE = {
    "oak": OPENING + [WEB],
    "ash": OPENING + [WEB, "--raw diff -- core/batch.py core/boot.py api/duplicates.py api/paging.py zones/west.py",
                      "--raw diff", MISSING],
}


def capture(repo, command):
    result = subprocess.run(["./g", *command.split()], cwd=repo, capture_output=True)
    expected = 128 if command == MISSING else 0
    if result.returncode != expected:
        raise RuntimeError(f"{command} exited {result.returncode}: {result.stderr!r}")
    return result.stdout + result.stderr


def replay(binary, traces, encode):
    with tempfile.TemporaryDirectory(prefix="parcel-replay-") as folder:
        root = Path(folder)
        create_cases(root, binary.resolve(strict=True))
        for case, commands in traces.items():
            outputs = [capture(root / case, cmd) for cmd in commands]
            diff = outputs[1]
            tokens = sum(len(encode(out.decode())) for out in outputs) if encode else "-"
            summaries = diff.count(b"[summary only") + sum(
                int(n) for n in re.findall(rb"(?m)^\[hasugit: summary only for (\d+) files", diff)
            )
            print(binary.name, case, len(commands), sum(map(len, outputs)), tokens,
                  len(diff.splitlines()), summaries, diff.count(b"lines truncated"))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("--tokens", action="store_true", help="count Git output with tiktoken (o200k_base)")
    args = parser.parse_args()
    encoder = None
    if args.tokens:
        import tiktoken
        encoder = tiktoken.get_encoding("o200k_base").encode_ordinary
    print("binary case calls bytes tokens diff_lines summaries truncations")
    replay(args.baseline, BASELINE, encoder)
    replay(args.candidate, CANDIDATE, encoder)
