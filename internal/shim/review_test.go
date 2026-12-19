package shim_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewFidelity(t *testing.T) {
	hgit, _, shim, git := buildTestBinaries(t)
	dir := t.TempDir()
	initRealRepo(t, git, dir)
	env := []string{"HASUGIT_REAL_GIT=" + git, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	run := func(bin string, args ...string) string {
		t.Helper()
		out, stderr, code := runCmdSep(t, dir, env, bin, args...)
		if code != 0 {
			t.Fatalf("%s %v exited %d: %s", bin, args, code, stderr)
		}
		return out
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(hgit, "init", "--mode", "compress-only")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	context := strings.Repeat("same\n", 10)
	original := strings.Repeat("original\n", 500)
	write("a", "base\n"+context)
	write("z", "base\n")
	write("old.txt", original)
	write("sub/package-lock.json", "base\n")
	write("sub/file..txt", "base\n")
	run(git, "add", "-A")
	run(git, "commit", "-qm", "base")

	// An automatically staged file sorts before the unresolved path.
	run(git, "checkout", "-qb", "side")
	write("a", "changed\n"+context)
	write("z", "side\n")
	run(git, "commit", "-qam", "side")
	run(git, "checkout", "-qb", "work", "HEAD^")
	write("z", "work\n")
	run(git, "commit", "-qam", "work")
	if out, code := runCmd(t, dir, env, git, "merge", "side"); code != 1 {
		t.Fatalf("expected merge conflict, exit %d: %s", code, out)
	}
	want := run(git, "diff", "--cached")
	if !strings.Contains(want, "* Unmerged path z") || run(shim, "diff", "--cached") != want {
		t.Fatalf("mixed staged and unmerged diff was not preserved: %s", want)
	}
	write("z", "work\n")
	run(git, "add", "z")
	run(git, "commit", "-qm", "integrate")
	parents := "Merge: " + strings.TrimSpace(run(git, "log", "-1", "--format=%p"))
	for _, args := range [][]string{{"show", "HEAD"}, {"log", "-1"}} {
		if out := run(shim, args...); !strings.Contains(out, parents) {
			t.Fatalf("%v lost %q in %q", args, parents, out)
		}
	}

	changes := strings.Repeat("added\n", 200) + "last\n"
	write("sub/package-lock.json", changes)
	write("sub/file..txt", changes)
	if run(shim, "-C", "sub", "diff", ".") != run(git, "-C", "sub", "diff", ".") {
		t.Error("directory path was treated as a revision")
	}
	if out := run(shim, "-C", "sub", "diff", "file..txt"); !strings.Contains(out, "+last\n") {
		t.Errorf("explicit file was truncated: %s", out)
	}
	if out := run(shim, "-C", "sub", "diff"); !strings.Contains(out, "diff -- sub/package-lock.json") {
		t.Errorf("missing root-relative hint: %s", out)
	}
	relative := []string{"-C", "sub", "-c", "diff.relative=true", "diff"}
	if run(shim, relative...) != run(git, relative...) {
		t.Error("a relative diff should not suggest a path at the wrong root")
	}
	run(git, "stash", "push", "-q")
	write("extra", "untracked\n")
	if run(shim, "status", "--show-stash") != run(git, "status", "--show-stash") {
		t.Error("status lost the stash count or treated it as a filename")
	}

	run(git, "mv", "old.txt", "new.txt")
	write("new.txt", original+changes)
	run(git, "add", "new.txt")
	out := run(shim, "diff", "--cached", "-M")
	if !strings.Contains(out, "git --raw diff --cached -M -- old.txt new.txt") {
		t.Fatalf("rename recovery must include both paths: %s", out)
	}
	if run(shim, "--raw", "diff", "--cached", "-M", "--", "old.txt", "new.txt") != run(git, "diff", "--cached", "-M") {
		t.Error("rename recovery produced a different patch")
	}
}

func TestRepeatedEditReview(t *testing.T) {
	hgit, _, shim, git := buildTestBinaries(t)
	env := []string{"HASUGIT_REAL_GIT=" + git, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	dir, run, _, write := safetyFixture(t, git, env)
	run(hgit, "init", "--mode", "compress-only")
	run(git, "config", "core.quotePath", "true")
	const folder = "café dir"
	names := []string{"a", "b", "c", "d", "package-lock.json"}
	for _, name := range names {
		write(folder+"/"+name, "base\n")
	}
	run(git, "add", "-A")
	run(git, "commit", "-qm", "base files")
	for _, name := range names {
		write(folder+"/"+name, "changed\n")
	}
	write(folder+"/d", "changed\r\n")
	write(folder+"/package-lock.json", "dependency\n")

	compact := func(args ...string) {
		t.Helper()
		out := run(shim, args...)
		for _, want := range []string{"3 modified files", "\"café dir/a\", \"café dir/b\", \"café dir/c\"",
			"=== M café dir/d ", "+changed\r\n", "omitted 1 noisy file(s): café dir/package-lock.json", "-- 'café dir/package-lock.json'"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v missing %q in %q", args, want, out)
			}
		}
		if strings.Count(out, "+changed\n") != 1 || strings.Contains(out, "+dependency") {
			t.Errorf("%v unexpected compact edits: %q", args, out)
		}
	}
	exact := func(args ...string) {
		t.Helper()
		want, wantErr, code := runCmdSep(t, dir, env, git, args...)
		got, gotErr, gotCode := runCmdSep(t, dir, env, shim, args...)
		if code != 0 || gotCode != code || got != want || gotErr != wantErr || want == "" {
			t.Errorf("%v differs from Git: exit %d/%d, stdout %q/%q, stderr %q/%q", args, gotCode, code, got, want, gotErr, wantErr)
		}
	}
	compact("diff")
	compact("-c", "diff.noprefix=true", "diff")
	if out := run(shim, "diff", folder); strings.Contains(out, "identical") || !strings.Contains(out, "+dependency") {
		t.Errorf("positional directory was grouped or filtered: %s", out)
	}
	for _, flag := range []string{"--patch", "--binary", "--full-index", "-U2", "--stat"} {
		exact("diff", flag)
	}
	exact("diff", "--", folder)
	run(git, "add", "-A")
	compact("diff", "--cached")
	exact("diff", "--staged", "--binary")
	run(git, "commit", "-qm", "update")
	compact("show", "HEAD")
	compact("diff", "HEAD^..HEAD")
	exact("show", "HEAD:"+folder+"/d")
	exact("show", "HEAD", "--", folder)
	run(hgit, "init", "--diff-format", "unified")
	exact("show", "HEAD")
	exact("diff", "HEAD^..HEAD")
}
