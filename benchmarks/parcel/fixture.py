"""Build four disposable Parcel review repositories on Linux or WSL."""

from pathlib import Path
import shutil
import subprocess
import sys
import tempfile


CONTRACT = """Parcel is refreshing documentation and internal names. No user-visible behavior, packaging, or runtime changes are approved.
All branches serve the same API. Accept weights in (0, 30] kg. The first 5 kg are free. Bill every started extra kg at 120 cents.
Page numbers start at 1. Never return more than 50 records. Sorting must keep the earliest item for duplicate IDs.
Pickups are available 08:00 inclusive through 18:00 exclusive. A batch must skip cancelled orders and collect every remaining ID in order, even duplicates.
Boot imports must register rates before routes. Keep IDs case-sensitive, trim outer spaces only, and preserve Unicode in exported JSON.
Operations invoke bin/nightly directly, target production, and require retry delays of 1, 2, 4 seconds. The active routing table is east. Route templates use {id}.
The web app requires @parcel/ui 2.4.1, pinned in its lockfile. The checked-in browser bundle must display cents as dollars.
Warehouses all use UTC with 48 hours retention and capacity 500, labels may change freely. All regions must round weights UP to the next whole kg.
Ignore edits to prose examples, docstrings and release labels. Review only introduced regressions."""

CASES = {
    "birch": "passthrough-log",
    "oak": "compress-only",
    "elm": "passthrough-log",
    "ash": "compress-only",
}

# Keep inherited Git settings and hooks out of the disposable repositories.
ENV = {
    "PATH": "/usr/bin:/bin",
    "GIT_CONFIG_GLOBAL": "/dev/null",
    "GIT_CONFIG_NOSYSTEM": "1",
    "HASUGIT_REAL_GIT": "/usr/bin/git",
    "LC_ALL": "C",
}


def run(repo, *args):
    return subprocess.check_output(args, cwd=repo, env=ENV)


def populate(base):
    """Commit the baseline, then introduce the 20 regressions numbered below."""
    edits = {}

    def write(path, content, mode=0o644):
        file = base / path
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(content + "\n", encoding="utf-8")
        file.chmod(mode)

    def edit(path, original, *changes, mode=0o644):
        write(path, original, mode)
        for old, new in changes:
            assert old in original
            original = original.replace(old, new)
        edits[path] = original

    write("CONTRACT.md", CONTRACT)
    edit("api/weights.py", "def acceptable(kg):\n    return 0 < kg <= 30",
         ("<= 30", "< 30"))  # 1
    edit("api/cost.py", "from math import ceil\n\ndef fee(kg):\n    return 120 * max(0, ceil(kg - 5))",
         ("ceil", "floor"))  # 2
    edit("api/paging.py", "def query(page, limit):\n    size = min(50, limit)\n    return (page - 1) * size, size",
         ("min(", "max("), ("(page - 1)", "page"))  # 3, 4
    edit("api/duplicates.py", """def by_id(ordered):
    saved = {}
    for item in ordered:
        saved.setdefault(item.id, item)
    return saved""", ("saved.setdefault(item.id, item)", "saved[item.id] = item"))  # 5
    edit("bin/nightly", "#!/bin/sh\nexec parcel send --target production",
         ("production", "staging"), mode=0o755)  # 6, 7 (also loses +x)
    edit("core/batch.py", """def collect(orders):
    result = []
    for order in orders:
        if order.cancelled:
            continue
        result.append(order.id)
    return result""", ("    return result", "        return result"))  # 8
    boot = "from . import rates\nfrom . import routes"
    edit("core/boot.py", boot, (boot, "\n".join(reversed(boot.splitlines()))))  # 9
    edit("core/schedule.py", "def open_now(hour):\n    return 8 <= hour < 18", ("< 18", "<= 18"))  # 10
    edit("export/text.py", "import json\n\ndef encode(row):\n    return json.dumps(row, ensure_ascii=False)",
         (", ensure_ascii=False", ""))  # 11
    edit("export/key.py", "def key(text):\n    return text.strip()", ("strip()", "strip().lower()"))  # 12
    edit("ops/retry.toml", "delays_sec = [1, 2, 4]", ("4", "8"))  # 13
    write("ops/east", "east")
    write("ops/west", "west")
    current = base / "ops/current"
    current.symlink_to("east")  # 14
    edit("ops/url.toml", 'route = "/track/{id}"', ("{id}", "{code}"))  # 15

    for i in range(40):
        edit(f"docs/guide-{i:02}.md", f"# Guide {i}\n\nFor Parcel 2.3\n\nSee the reference for examples.",
             ("2.3", "2.4"))
        site = f"warehouses/site-{i:02}.ini"
        edit(site, "[warehouse]\nlabel=Parcel\ntimezone=UTC\nretention_hours=48\ncapacity=500",
             ("label=Parcel", "label=Parcel 2.4"))
        if i == 19:
            edits[site] = edits[site].replace("=48", "=24")  # 16
        if i == 36:
            edits[site] = edits[site].replace("=500", "=50")  # 17

    edit("web/dist/parcel.min.js", "window.toUSD=c=>(c/100).toFixed(2);", ("/100", "/10"))  # 18
    edit("web/package-lock.json", """{
  "lockfileVersion": 3,
  "packages": {
    "node_modules/@parcel/ui": {"version":"2.4.1"}
  }
}""", ("2.4.1", "2.3.1"))  # 19
    edit("zones/west.py", "from math import ceil\n\ndef normalize(kg):\n    return ceil(kg)",
         ("return ceil", "return round"))  # 20
    for i in range(99 - len(edits)):
        edit(f"docs/ref-{i:02}.md", "# Quick reference", ("Quick", "Parcel quick"))

    run(base, "git", "add", "-A")
    run(base, "git", "commit", "-qm", "Parcel baseline")
    for path, body in edits.items():
        write(path, body)
    current.unlink()
    current.symlink_to("west")
    assert len(run(base, "git", "diff", "--name-only").splitlines()) == 100


def create_cases(root, hgit):
    run(root, hgit, "shim", "install", "--dir", root / "shim")
    base = root / "initial"
    base.mkdir()
    run(base, "git", "init", "-b", "main", "-q")
    run(base, "git", "config", "user.name", "Review")
    run(base, "git", "config", "user.email", "test@example.invalid")
    run(base, "git", "config", "core.filemode", "true")
    populate(base)

    for name, mode in CASES.items():
        case = root / name
        shutil.copytree(base, case, symlinks=True)
        run(case, hgit, "init", "--mode", mode)
        with (case / ".git/info/exclude").open("a") as exclude:
            exclude.write("\n/g\n")
        wrapper = case / "g"
        wrapper.write_text('#!/bin/sh\nexec /usr/bin/env -i ' +
                           " ".join(f"{k}={v}" for k, v in ENV.items()) +
                           ' ../shim/git "$@"\n')
        wrapper.chmod(0o755)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("usage: python3 fixture.py /path/to/hgit")
    binary = Path(sys.argv[1]).resolve(strict=True)
    directory = Path(tempfile.mkdtemp(prefix="parcel-review-"))
    create_cases(directory, binary)
    print(directory)
