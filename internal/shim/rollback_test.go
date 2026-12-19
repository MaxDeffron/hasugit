package shim_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckpointAndRollback(t *testing.T) {
	hgit, _, shim, git := buildTestBinaries(t)
	env := []string{"HASUGIT_REAL_GIT=" + git}

	fixture := func(t *testing.T) (dir string, run, reject func(string, ...string) string, write func(string, string)) {
		t.Helper()
		dir, run, reject, write = safetyFixture(t, git, env)
		run(hgit, "init")
		return
	}

	t.Run("checkpoint detects same-size edits at index timestamp", func(t *testing.T) {
		dir, run, _, write := fixture(t)
		run(shim, "config", "core.trustctime", "false")
		run(shim, "config", "core.checkStat", "minimal")
		// Model a filesystem with coarse timestamps. The original index
		// and both versions of the file share the same modification time.
		stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
		touch := func(path string) {
			t.Helper()
			if err := os.Chtimes(filepath.Join(dir, path), stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		write("data", "prior\n")
		touch("data")
		run(shim, "add", "data")
		run(shim, "commit", "-qm", "prior")
		touch(".hasu-git/index")
		write("data", "after\n")
		touch("data")
		run(hgit, "cp", "same size")
		if run(shim, "show", "HEAD:data") != "after" {
			t.Fatal("checkpoint missed same-size edit")
		}
	})

	t.Run("checkpoint preserves partial staging", func(t *testing.T) {
		_, run, reject, write := fixture(t)
		head := run(shim, "rev-parse", "HEAD")
		write("data", "staged\n")
		run(shim, "add", "data")
		for _, disk := range []string{"base\n", "draft\n"} {
			write("data", disk)
			out := reject(hgit, "cp", "keep staged version")
			if !strings.Contains(out, "staged") || run(shim, "show", ":data") != "staged" || run(shim, "rev-parse", "HEAD") != head {
				t.Fatalf("checkpoint did not protect index and HEAD: %s", out)
			}
		}
	})

	t.Run("checkpoint protects both sides of a rename", func(t *testing.T) {
		_, run, reject, write := fixture(t)
		run(shim, "mv", "data", "new name")
		write("data", "replacement\n")
		reject(hgit, "checkpoint")
		reject(shim, "show", ":data")
		if run(shim, "show", ":new name") != "base" {
			t.Fatal("lost staged rename")
		}
	})

	t.Run("rejected hook leaves staging intact and retry accepts matching files", func(t *testing.T) {
		dir, run, reject, write := fixture(t)
		write("data", "staged\n")
		run(shim, "add", "data")
		write("other", "unstaged\n")
		index := filepath.Join(dir, ".hasu-git", "index")
		before, err := os.ReadFile(index)
		if err != nil {
			t.Fatal(err)
		}
		hook := filepath.Join(".hasu-git", "hooks", "pre-commit")
		write(hook, "#!/bin/sh\necho reject-commit >&2\nexit 1\n")
		if err := os.Chmod(filepath.Join(dir, hook), 0755); err != nil {
			t.Fatal(err)
		}
		out := reject(hgit, "cp", "rejected")
		if after, err := os.ReadFile(index); err != nil || !bytes.Equal(before, after) || !strings.Contains(out, "reject-commit") {
			t.Fatalf("failed hook changed the index: %s, %v", out, err)
		}
		if err := os.Remove(filepath.Join(dir, hook)); err != nil {
			t.Fatal(err)
		}
		run(hgit, "cp", "accepted")
		if run(shim, "show", "HEAD:data") != "staged" || run(shim, "show", "HEAD:other") != "unstaged" || run(shim, "status", "--porcelain") != "" {
			t.Fatal("expected checkpoint with both staged and unrelated changes")
		}
	})

	for _, tc := range []struct {
		name, nested string
		linked       bool
	}{
		{"embedded repo replaced by file", "data", false},
		{"linked worktree under replaced directory", "data/child", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, run, reject, write := fixture(t)
			run(shim, "rm", "data")
			run(shim, "commit", "-qm", "remove data")
			head := run(shim, "rev-parse", "HEAD")
			if tc.linked {
				run(git, "worktree", "add", "-q", "--detach", tc.nested, "HEAD")
			} else {
				initRealRepo(t, git, filepath.Join(dir, tc.nested))
				run(git, "-C", tc.nested, "commit", "--allow-empty", "-qm", "inner")
			}
			inner := run(git, "-C", tc.nested, "rev-parse", "HEAD")
			write(tc.nested+"/.gitignore", "draft\n")
			write(tc.nested+"/draft", "keep\n")
			out := reject(hgit, "rollback", "HEAD^")
			if !strings.Contains(out, "nested Git repository") || run(shim, "rev-parse", "HEAD") != head || run(git, "-C", tc.nested, "rev-parse", "HEAD") != inner {
				t.Fatal(out)
			}
			if got, err := os.ReadFile(filepath.Join(dir, tc.nested, "draft")); err != nil || string(got) != "keep\n" {
				t.Fatalf("lost nested draft: %s, %v", got, err)
			}
		})
	}

	t.Run("reset would remove a tracked path in a new nested repository", func(t *testing.T) {
		dir, run, reject, write := fixture(t)
		write("sub/tracked", "old\n")
		run(hgit, "cp", "outer tracked file")
		initRealRepo(t, git, filepath.Join(dir, "sub"))
		write("sub/tracked", "local\n")
		out := reject(hgit, "rollback", "HEAD^")
		if got, err := os.ReadFile(filepath.Join(dir, "sub", "tracked")); !strings.Contains(out, "nested Git repository") || err != nil || string(got) != "local\n" {
			t.Fatalf("nested file: %s, %v, %s", got, err, out)
		}
	})

	t.Run("unrelated nested worktrees do not block rollback", func(t *testing.T) {
		dir, run, _, write := fixture(t)
		initRealRepo(t, git, filepath.Join(dir, "side", "[new]"))
		write("side/[new]/draft", "keep\n")
		write("side/n", "backup\n")
		write("data", "updated\n")
		run(hgit, "rollback")
		ref := run(shim, "for-each-ref", "--format=%(refname)", "refs/hasugit/backups/")
		if run(shim, "show", ref+":side/n") != "backup" || run(shim, "show", ref+":data") != "updated" {
			t.Fatal("rollback backup omitted unrelated work")
		}
		for path, want := range map[string]string{"side/[new]/draft": "keep\n", "data": "base\n"} {
			if got, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(got) != want {
				t.Fatalf("%s: %s, %v", path, got, err)
			}
		}
	})
}
