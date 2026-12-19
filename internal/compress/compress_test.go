package compress

import (
	"fmt"
	"strings"
	"testing"

	"github.com/MaxDeffron/hasugit/internal/config"
)

func TestCompressStatus(t *testing.T) {
	raw := `On branch main
Your branch and 'origin/main' have diverged,
and have 2 and 1 different commits each, respectively.
  (use "git pull" if you want to integrate the remote branch with yours)

Changes to be committed:
  (use "git restore --staged <file>..." to unstage)
	new file:   src/export.js
	modified:   src/app.js

Changes not staged for commit:
  (use "git add <file>..." to update what will be committed)
  (use "git restore <file>..." to discard changes in working directory)
	modified:   README.md

Untracked files:
  (use "git add <file>..." to include in what will be committed)
	tmp/notes.txt
`
	got := CompressStatus(raw)
	if !strings.Contains(got, "branch: main") {
		t.Fatalf("expected branch in output, got:\n%s", got)
	}
	if !strings.Contains(got, "diverged") {
		t.Fatalf("expected diverged sync notice preserved, got:\n%s", got)
	}
	if !strings.Contains(got, "staged(2): A src/export.js, M src/app.js") {
		t.Fatalf("expected compact staged line, got:\n%s", got)
	}
	if !strings.Contains(got, "modified(1): M README.md") {
		t.Fatalf("expected compact modified line, got:\n%s", got)
	}
	if !strings.Contains(got, "untracked(1): tmp/notes.txt") {
		t.Fatalf("expected compact untracked line, got:\n%s", got)
	}
	if strings.Contains(got, "(use \"git ") {
		t.Fatalf("expected tutorial hints stripped, got:\n%s", got)
	}
	if len(got) >= len(raw)/2 {
		t.Fatalf("expected >50%% size reduction, raw=%d got=%d", len(raw), len(got))
	}
}

func TestStatusFilenamesAreNotBanners(t *testing.T) {
	raw := "On branch main\nChanges not staged for commit:\n\tmodified:   data\n\nUntracked files:\n" +
		"\tnothing to commit today\n\tOn branch other\n\tChanges to be committed:\n\nno changes added to commit\n"
	want := "branch: main\nmodified(1): M data\nuntracked(3): nothing to commit today, On branch other, Changes to be committed:\n"
	if got := CompressStatus(raw); got != want {
		t.Fatalf("wrong status:\n%s\nwant:\n%s", got, want)
	}
	if got := CompressStatus("On branch main\n\nnothing to commit, working tree clean\n"); got != "branch: main\nclean\n" {
		t.Fatalf("wrong clean status: %q", got)
	}
}

func TestStatusAdviceAndTrailersAreNotFiles(t *testing.T) {
	raw := "On branch main\nChanges not staged for commit:\n" +
		"  (commit or discard the untracked or modified content in submodules)\n" +
		"\tmodified:   lib (new commits, modified content)\n\tmodified:   still merging.txt\n"
	if got := CompressStatus(raw); got != "branch: main\nmodified(2): M lib (new commits, modified content), M still merging.txt\n" {
		t.Fatalf("wrong modified paths: %s", got)
	}
	for _, input := range []string{raw, "On branch main\nnothing to commit, working tree clean\n"} {
		input += "Your stash currently has 1 entry\n"
		if got := CompressStatus(input); got != input {
			t.Fatalf("status.showStash output was altered: %s", got)
		}
	}
}

func TestCompressDiffFiltersLockfileAndTightensContext(t *testing.T) {
	raw := `diff --git a/package-lock.json b/package-lock.json
index 1111111..2222222 100644
--- a/package-lock.json
+++ b/package-lock.json
@@ -1,5 +1,6 @@
 {
   "name": "demo",
+  "lockfileVersion": 3,
   "packages": {}
 }
diff --git a/src/app.js b/src/app.js
index 3333333..4444444 100644
--- a/src/app.js
+++ b/src/app.js
@@ -10,8 +10,8 @@ function run() {
   const a = 1;
   const b = 2;
   const c = 3;
-  return a + b;
+  return a + b + c;
   const d = 4;
   const e = 5;
   const f = 6;
 }
`
	cfg := config.Default()
	got := CompressDiff(raw, cfg, map[string]bool{})

	if !strings.Contains(got, "=== M src/app.js (+1/-1) ===") {
		t.Fatalf("expected compact file header, got:\n%s", got)
	}
	if !strings.Contains(got, "[hasugit: omitted 1 noisy file(s): package-lock.json (+1/-0)") {
		t.Fatalf("expected noisy lockfile omission note, got:\n%s", got)
	}
	if strings.Contains(got, "const a = 1;") || strings.Contains(got, "const f = 6;") {
		t.Fatalf("expected context tightened to 1 line around edits, got:\n%s", got)
	}
	if !strings.Contains(got, "const c = 3;") || !strings.Contains(got, "const d = 4;") {
		t.Fatalf("expected 1-line immediate context preserved, got:\n%s", got)
	}
	if !strings.Contains(got, "@@ -12,3 +12,3 @@ function run() {") {
		t.Fatalf("expected valid recalculated hunk header, got:\n%s", got)
	}

	// Explicit path request must NOT omit package-lock.json
	gotExplicit := CompressDiff(raw, cfg, map[string]bool{"package-lock.json": true})
	if !strings.Contains(gotExplicit, "=== M package-lock.json (+1/-0) ===") {
		t.Fatalf("expected explicit file path not omitted, got:\n%s", gotExplicit)
	}
}

func TestCompressDiffRespectsExplicitContextFlags(t *testing.T) {
	raw := `diff --git a/src/app.js b/src/app.js
index 3333333..4444444 100644
--- a/src/app.js
+++ b/src/app.js
@@ -1,11 +1,11 @@
 line1
 line2
 line3
 line4
 line5
-old
+new
 line7
 line8
 line9
 line10
 line11
`
	cfg := config.Default()
	for _, flagArgs := range [][]string{{"-U5"}, {"-U", "5"}, {"--unified=5"}, {"-W"}} {
		res := ApplyWithOptions(Options{
			Subcmd:    "diff",
			SubArgs:   flagArgs,
			RawStdout: raw,
			ExitCode:  0,
			Config:    cfg,
		})
		if !strings.Contains(res.Stdout, " line1\n") || !strings.Contains(res.Stdout, " line11\n") {
			t.Fatalf("flags %v: expected all 5 context lines preserved, got:\n%s", flagArgs, res.Stdout)
		}
	}
}

func TestCompressDiffUnifiedModeAndPatchFlags(t *testing.T) {
	raw := `diff --git a/package-lock.json b/package-lock.json
index 1111111..2222222 100644
--- a/package-lock.json
+++ b/package-lock.json
@@ -1,3 +1,4 @@
 {
+  "lock": 1,
   "a": 2
 }
diff --git a/src/a.txt b/src/a.txt
index 3333333..4444444 100644
--- a/src/a.txt
+++ b/src/a.txt
@@ -1,10 +1,10 @@
 l1
-l2
+L2
 l3
 l4
 l5
 l6
 l7
-l8
+L8
 l9
 l10
`
	// 1. Unified mode in config
	cfg := config.Default()
	cfg.DiffFormat = config.DiffUnified
	res := ApplyWithOptions(Options{
		Subcmd:    "diff",
		SubArgs:   nil,
		RawStdout: raw,
		ExitCode:  0,
		Config:    cfg,
	})
	if res.Stdout != raw {
		t.Fatal("unified diff changed")
	}
	cfg = config.Default()
	cfg.MaxDiffLines = 1
	cfg.ContextLines = 0
	for _, cmd := range []string{"diff", "show", "log"} {
		for _, flag := range []string{"-u", "-p", "-pU3", "--patch", "--binary", "--full-index", "-U1", "--submodule=log"} {
			if got := Apply(cmd, []string{flag}, raw, 0, cfg); got != raw {
				t.Errorf("%s %s changed patch bytes", cmd, flag)
			}
		}
	}
}

func TestParseDiffGitPathsSpacesQuotesAndRenames(t *testing.T) {
	cases := []struct {
		line         string
		wantOld, new string
	}{
		{`diff --git a/my dir/hello world.txt b/my dir/hello world.txt`, "my dir/hello world.txt", "my dir/hello world.txt"},
		{`diff --git a/dir b/file.txt b/dir b/file.txt`, "dir b/file.txt", "dir b/file.txt"},
		{`diff --git "a/caf\303\251 \"1\".txt" "b/caf\303\251 \"1\".txt"`, `café "1".txt`, `café "1".txt`},
		{`diff --git src/app.go src/app.go`, "src/app.go", "src/app.go"},
		{`diff --git "a/caf\303\251.txt" "a/caf\303\251.txt"`, "a/café.txt", "a/café.txt"},
	}
	for _, tc := range cases {
		gotOld, gotNew := parseDiffGitPaths(tc.line)
		if gotOld != tc.wantOld || gotNew != tc.new {
			t.Errorf("parseDiffGitPaths(%q) = (%q, %q), want (%q, %q)", tc.line, gotOld, gotNew, tc.wantOld, tc.new)
		}
	}

	// Verify +++ and --- inside hunks count accurately and rename paths come from rename from/to
	renameDiff := `diff --git a/old name.md b/new name.md
similarity index 80%
rename from old name.md
rename to new name.md
index 111..222 100644
--- a/old name.md
+++ b/new name.md
@@ -1,3 +1,3 @@
 title
----
++++
 body
`
	files := parseUnifiedDiff(renameDiff)
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	f := files[0]
	if f.status != "R" || f.oldPath != "old name.md" || f.path != "new name.md" {
		t.Fatalf("unexpected rename parse: %+v", f)
	}
	if f.added != 1 || f.deleted != 1 {
		t.Fatalf("expected +++/--- inside hunk counted (+1/-1), got +%d/-%d", f.added, f.deleted)
	}
}

func TestCompressDiffCombinedMergeConflictUntouched(t *testing.T) {
	raw := "diff --cc src/app.go\nindex 111,222..000\n--- a/src/app.go\n+++ b/src/app.go\n@@@ -1,3 -1,3 +1,5 @@@\n"
	cfg := config.Default()
	got := Apply("diff", nil, raw, 0, cfg)
	if got != raw {
		t.Fatalf("expected combined merge diff untouched, got:\n%s", got)
	}
}

func TestCompressDiffBudgetsAndSubdirExplicitPath(t *testing.T) {
	var b strings.Builder
	b.WriteString("diff --git a/src/big.go b/src/big.go\nindex 111..222 100644\n--- a/src/big.go\n+++ b/src/big.go\n@@ -1,1 +1,120 @@\n ctx\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&b, "+line %d\n", i)
	}
	raw := b.String()
	cfg := config.Default() // MaxFileLines=90, MaxDiffLines=180

	// Broad diff gets truncated at MaxFileLines (90)
	gotBroad := ApplyWithOptions(Options{
		Subcmd:    "diff",
		SubArgs:   nil,
		RawStdout: raw,
		ExitCode:  0,
		Config:    cfg,
		StartDir:  "/repo",
		RootDir:   "/repo",
	}).Stdout
	if !strings.Contains(gotBroad, "lines truncated in src/big.go") {
		t.Fatalf("expected broad diff truncated at MaxFileLines, got:\n%s", gotBroad)
	}

	// Explicit path from subdirectory `src` (`git diff big.go`) must NOT be truncated!
	gotExplicitSub := ApplyWithOptions(Options{
		Subcmd:    "diff",
		SubArgs:   []string{"big.go"},
		RawStdout: raw,
		ExitCode:  0,
		Config:    cfg,
		StartDir:  "/repo/src",
		RootDir:   "/repo",
	}).Stdout
	if strings.Contains(gotExplicitSub, "truncated") || !strings.Contains(gotExplicitSub, "+line 119") {
		t.Fatalf("expected explicit path from subdir never truncated, got tail:\n%s", gotExplicitSub[max(0, len(gotExplicitSub)-200):])
	}
}

func TestCompressShowBlobPreservedUntouched(t *testing.T) {
	blob := "  leading spaces\nline2\n\n"
	cfg := config.Default()
	got := Apply("show", []string{"HEAD:foo.txt"}, blob, 0, cfg)
	if got != blob {
		t.Fatalf("expected blob from git show HEAD:file untouched, got %q want %q", got, blob)
	}
}

func TestCompressLogPreservesAllRefs(t *testing.T) {
	raw := `commit 1234567890abcdef1234567890abcdef12345678 (HEAD -> main)
Author: Alice <alice@example.com>
Date:   Sun Nov 29 12:00:00 2026 +0500

    feat: add tag filtering

commit fedcba0987654321fedcba0987654321fedcba09 (tag: v0.1.0, origin/main)
Author: Alice <alice@example.com>
Date:   Sat Nov 28 10:00:00 2026 +0500

    init: seed repository
`
	got := CompressLog(raw, 1, false)
	if !strings.Contains(got, "1234567 2026-11-29 (HEAD -> main) [Alice] feat: add tag filtering") {
		t.Fatalf("unexpected compressed log:\n%s", got)
	}
	if !strings.Contains(got, "[hasugit: showing 1 of 2 commits") {
		t.Fatalf("expected truncation hint, got:\n%s", got)
	}

	gotAll := CompressLog(raw, 1, true)
	if !strings.Contains(gotAll, "fedcba0 2026-11-28 (tag: v0.1.0, origin/main) [Alice] init: seed repository") {
		t.Fatalf("expected refs/tags preserved on non-HEAD commits, got:\n%s", gotAll)
	}
}

func TestMachineFlagsPassThrough(t *testing.T) {
	cfg := config.Default()
	cases := []struct {
		sub  string
		args []string
		raw  string
	}{
		{"status", []string{"--porcelain"}, "M  src/app.js\n?? tmp.txt\n"},
		{"status", []string{"-s"}, " M src/app.js\n"},
		{"status", []string{"-v"}, "On branch main\ndiff --git a/x b/x\n"},
		{"log", []string{"--graph"}, "* commit 1234567\n| Author: A\n"},
		{"diff", []string{"--raw"}, ":100644 100644 aaa bbb M\tsrc/app.js\n"},
		{"diff", []string{"--output=out.patch"}, "diff --git a/x b/x\n"},
	}
	for _, tc := range cases {
		if got := Apply(tc.sub, tc.args, tc.raw, 0, cfg); got != tc.raw {
			t.Errorf("Apply(%s, %v) altered output: got %q want %q", tc.sub, tc.args, got, tc.raw)
		}
	}
}

func TestCompressStderrCollapsesCRLFWarnings(t *testing.T) {
	// Mix modern single-line and legacy two-line CRLF warnings + hint
	raw := "warning: in the working copy of 'src/cli.js', LF will be replaced by CRLF the next time Git touches it\n" +
		"warning: LF will be replaced by CRLF in src/format.js.\n" +
		"The file will have its original line endings in your working directory\n" +
		"hint: Using 'master' as the name for the initial branch.\n"

	got := CompressStderr(raw, 0)
	if got != "[hasugit: collapsed 2 git CRLF/LF warning(s)]\n" {
		t.Fatalf("unexpected compressed stderr: %q", got)
	}

	// Non-zero exit must NEVER alter stderr
	errRaw := "fatal: not a git repository\nhint: run git init\n"
	if CompressStderr(errRaw, 128) != errRaw {
		t.Fatalf("expected error stderr untouched on non-zero exit")
	}
}

func TestReviewPreservesEvidence(t *testing.T) {
	cfg := config.Default()
	raw := "diff --git a/tool b/tool\nold mode 100644\nnew mode 100755\ndiff --git a/link b/link\nnew file mode 120000\n--- /dev/null\n+++ b/link\n@@ -0,0 +1 @@\n+target\n"
	got := CompressDiff(raw, cfg, nil)
	for _, part := range []string{"old mode 100644", "new mode 100755", "120000", "+target"} {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in %s", part, got)
		}
	}
	for _, args := range [][]string{{"HEAD:draft.patch"}, {":draft.patch"}, {"HEAD", "HEAD^"}, {"deadbeef"}} {
		for _, blob := range []string{raw, "commit example\nAuthor: example\n\n    title\n\n" + raw} {
			if Apply("show", args, blob, 0, cfg) != blob {
				t.Errorf("show %v changed content", args)
			}
		}
	}
	merge := "On branch main\nAll conflicts fixed but you are still merging.\n  (use \"git commit\" to conclude merge)\n"
	if got := CompressStatus(merge); !strings.Contains(got, "still merging") || strings.Contains(got, "clean") {
		t.Fatal(got)
	}
}

func TestReviewFilteredMetadata(t *testing.T) {
	raw := "diff --git a/dist/run b/dist/run\nold mode 100644\nnew mode 100755\n" +
		"diff --git a/dist/link b/dist/link\nindex abc..def 120000\n@@ -1 +1 @@\n-a\n+b\n" +
		"diff --git a/dist/module b/dist/module\nindex abc..def 160000\n@@ -1 +1 @@\n-Subproject commit abc\n+Subproject commit def\n" +
		"diff --git a/icon b/dist/icon\nrename from icon\nrename to dist/icon\nBinary files a/icon and b/dist/icon differ\n"
	out := CompressDiff(raw, config.Default(), nil)
	for _, want := range []string{"omitted 4 noisy", "dist/run (+0/-0) [old mode 100644, new mode 100755]",
		"dist/link (+1/-1) [mode 120000]", "dist/module (+1/-1) [mode 160000]",
		"R icon -> dist/icon (+0/-0) [binary]", "git --raw diff -- dist/run dist/link dist/module icon dist/icon"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "Subproject commit") {
		t.Fatalf("ignored hunk leaked into summary: %s", out)
	}
}

func TestReviewHintsKeepOriginalSelection(t *testing.T) {
	cfg := config.Default()
	raw := "diff --git a/package-lock.json b/package-lock.json\n--- a/package-lock.json\n+++ b/package-lock.json\n@@ -0,0 +1,100 @@\n" + strings.Repeat("+dependency\n", 100)
	for _, cmd := range []string{"diff --staged", "diff --cached", "diff HEAD^..HEAD", "diff HEAD^ HEAD", "show HEAD"} {
		args := strings.Fields(cmd)
		input := raw
		if args[0] == "show" {
			input = "commit 12345678\nAuthor: example\n\n    title\n\n" + raw
		}
		want := "git --raw " + cmd + " -- package-lock.json"
		if got := Apply(args[0], args[1:], input, 0, cfg); !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	cfg.MaxFileLines = 1
	cfg.IgnorePatterns = nil
	if got := Apply("diff", []string{"--staged"}, raw, 0, cfg); !strings.Contains(got, "git --raw diff --staged -- package-lock.json") {
		t.Fatal(got)
	}
}
