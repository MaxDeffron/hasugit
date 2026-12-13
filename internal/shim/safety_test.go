package shim_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MaxDeffron/hasugit/internal/config"
)

func TestShadowSafety(t *testing.T) {
	hgit, _, shim, git := buildTestBinaries(t)
	env := []string{"HASUGIT_REAL_GIT=" + git}
	fixture := func(t *testing.T) (dir string, run, reject func(string, ...string) string, write func(string, string)) {
		t.Helper()
		dir = t.TempDir()
		initRealRepo(t, git, dir)
		command := func(success bool) func(string, ...string) string {
			return func(bin string, args ...string) string {
				t.Helper()
				out, code := runCmd(t, dir, env, bin, args...)
				if (code == 0) != success {
					t.Fatalf("%s %v: unexpected exit %d: %s", bin, args, code, out)
				}
				return strings.TrimSpace(out)
			}
		}
		write = func(path, value string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, path), []byte(value), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		run = command(true)
		write("data", "base\n")
		run(git, "add", "data")
		run(git, "commit", "-qm", "base")
		return dir, run, command(false), write
	}

	for _, mode := range []string{"compress-only", "passthrough-log"} {
		t.Run(mode, func(t *testing.T) {
			_, run, reject, write := fixture(t)
			run(hgit, "init", "--mode", mode)
			head := run(git, "rev-parse", "HEAD")
			write("data", "draft\n")
			for _, command := range []string{"cp", "checkpoint", "rollback"} {
				reject(hgit, command)
				if run(git, "rev-parse", "HEAD") != head || run(git, "status", "--porcelain") != "M data" || run(git, "show", ":data") != "base" {
					t.Fatalf("%s changed the real repository", command)
				}
			}
		})
	}

	t.Run("repository overrides cannot redirect management commands", func(t *testing.T) {
		dir, run, _, write := fixture(t)
		run(hgit, "init")
		index, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
		if err != nil {
			t.Fatal(err)
		}
		write("other-index", string(index))
		write("data", "staged only\n")
		run(git, "add", "data")
		write("data", "work\n")
		for _, name := range []string{"GIT_INDEX_FILE", "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY"} {
			override := append(env, name+"="+filepath.Join(dir, "other-index"))
			for _, args := range [][]string{{"cp"}, {"rollback"}, {"promote", "--squash", "--include-worktree", "-m", "protect staged"}} {
				if out, code := runCmd(t, dir, override, hgit, args...); code == 0 || !strings.Contains(out, name) {
					t.Fatalf("%v with %s: exit %d, %s", args, name, code, out)
				}
			}
		}
		if run(git, "show", ":data") != "staged only" {
			t.Fatal("inherited Git override caused staged data loss")
		}
	})

	t.Run("broken project never falls back to real git", func(t *testing.T) {
		dir, run, reject, write := fixture(t)
		run(hgit, "init")
		head := run(git, "rev-parse", "HEAD")
		write("data", "draft\n")
		if err := os.Remove(filepath.Join(config.ShadowGitDir(dir), "HEAD")); err != nil {
			t.Fatal(err)
		}
		reject(shim, "--raw", "commit", "-am", "no fallback")
		reject(hgit, "init")
		reject(hgit, "cp")
		reject(hgit, "rollback")
		for _, cfg := range []string{"{", `{"mode":"typo"}`} {
			write(config.ConfigFileName, cfg)
			reject(shim, "commit", "-am", "no fallback")
			reject(hgit, "init")
			if run(shim, "--real", "rev-parse", "HEAD") != head {
				t.Fatal("unexpected commit in real .git")
			}
		}
	})

	t.Run("unrecognized directory survives init and mode change", func(t *testing.T) {
		dir, run, reject, write := fixture(t)
		run(hgit, "init", "--mode", "compress-only")
		path := filepath.Join(config.ShadowDirName, "notes")
		write(path, "keep")
		reject(hgit, "init", "--mode", "shadow")
		reject(hgit, "mode", "shadow")
		if data, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(data) != "keep" {
			t.Fatalf("existing file lost: %q, %v", data, err)
		}
		if cfg, err := config.Load(filepath.Join(dir, config.ConfigFileName)); err != nil || cfg.Mode != config.ModeCompressOnly {
			t.Fatalf("config changed on failed initialization: %v", err)
		}
	})

	t.Run("backup failure and mixed changes", func(t *testing.T) {
		dir, run, reject, write := fixture(t)
		run(hgit, "init")
		run(shim, "update-ref", "refs/hasugit/backups", "HEAD")
		write("data", "staged\n")
		run(shim, "add", "data")
		write("data", "unstaged\n")
		reject(hgit, "rollback")
		if data, err := os.ReadFile(filepath.Join(dir, "data")); err != nil || string(data) != "unstaged\n" || run(shim, "show", ":data") != "staged" {
			t.Fatal("rollback reset files or index after backup failure")
		}

		run(shim, "update-ref", "-d", "refs/hasugit/backups")
		run(hgit, "rollback")
		first := run(shim, "for-each-ref", "--format=%(refname)", "refs/hasugit/backups/")
		if run(shim, "show", first+":data") != "unstaged" || run(shim, "show", first+"^2:data") != "staged" {
			t.Fatal("backup missing worktree or index content")
		}
		write("data", "another\n")
		run(hgit, "rollback")
		run(hgit, "rollback") // clean reset must still preserve the old HEAD
		refs := strings.Fields(run(shim, "for-each-ref", "--format=%(refname)", "refs/hasugit/backups/"))
		if len(refs) != 3 || run(shim, "show", first+":data") != "unstaged" {
			t.Fatalf("backups overwritten: %v", refs)
		}
	})

	t.Run("promotion protects staged-only data and unrelated files", func(t *testing.T) {
		dir, run, reject, write := fixture(t)
		write("notes.md", "private draft\n")
		run(hgit, "init")
		head := run(git, "rev-parse", "HEAD")
		write("data", "feature\n")
		run(shim, "add", "data")
		run(shim, "commit", "-qm", "work")
		run(shim, "config", "status.showUntrackedFiles", "no")
		reject(hgit, "promote", "--squash", "-m", "no drafts")

		// Even a clean shadow status can hide files that real Git would add.
		exclude := filepath.Join(config.ShadowDirName, "info", "exclude")
		original, err := os.ReadFile(filepath.Join(dir, exclude))
		if err != nil {
			t.Fatal(err)
		}
		write(exclude, string(original)+"\nnotes.md\n")
		reject(hgit, "promote", "--squash", "--dry-run")
		reject(hgit, "promote", "--squash", "-m", "different excludes")
		if run(git, "diff", "--cached", "--name-only") != "" || run(git, "rev-parse", "HEAD") != head {
			t.Fatal("rejected promotion changed real index or HEAD")
		}
		if err := os.Remove(filepath.Join(dir, "notes.md")); err != nil {
			t.Fatal(err)
		}

		for _, bin := range []string{git, shim} {
			write("data", "staged only\n")
			run(bin, "add", "data")
			write("data", "feature\n")
			reject(hgit, "promote", "--squash", "-m", "protect index")
			reject(hgit, "promote", "--squash", "--include-worktree", "-m", "protect index")
			if run(bin, "show", ":data") != "staged only" || run(git, "rev-parse", "HEAD") != head {
				t.Fatal("promotion overwrote staged content or changed HEAD")
			}
			run(bin, "reset", "-q", "HEAD", "--", "data")
		}

		tree := run(shim, "rev-parse", "HEAD^{tree}")
		run(hgit, "promote", "--squash", "--dry-run")
		run(hgit, "promote", "--squash", "-m", "feature")
		if run(git, "rev-parse", "HEAD^{tree}") != tree || run(git, "rev-parse", "HEAD") != run(shim, "rev-parse", "HEAD") {
			t.Fatal("promoted tree or synchronized HEAD differs")
		}
	})
}
