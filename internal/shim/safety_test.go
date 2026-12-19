package shim_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MaxDeffron/hasugit/internal/config"
)

func safetyFixture(t *testing.T, git string, env []string) (dir string, run, reject func(string, ...string) string, write func(string, string)) {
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
		file := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run = command(true)
	write("data", "base\n")
	run(git, "add", "data")
	run(git, "commit", "-qm", "base")
	return dir, run, command(false), write
}

func TestShadowSafety(t *testing.T) {
	hgit, _, shim, git := buildTestBinaries(t)
	env := []string{"HASUGIT_REAL_GIT=" + git}

	for _, mode := range []string{"compress-only", "passthrough-log"} {
		t.Run(mode, func(t *testing.T) {
			_, run, reject, write := safetyFixture(t, git, env)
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
		dir, run, _, write := safetyFixture(t, git, env)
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
		dir, run, reject, write := safetyFixture(t, git, env)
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
		dir, run, reject, write := safetyFixture(t, git, env)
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

	t.Run("failed baseline can be retried", func(t *testing.T) {
		dir, run, reject, write := safetyFixture(t, git, env)
		// An unborn embedded repository makes git add -A fail.
		initRealRepo(t, git, filepath.Join(dir, "nested"))
		run(hgit, "init", "--mode", "compress-only")
		metrics := filepath.Join(config.ShadowDirName, "metrics.jsonl")
		write(metrics, "preserve\n")
		if out := reject(hgit, "init", "--mode", "shadow", "--no-seed"); !strings.Contains(out, "baseline snapshot") {
			t.Fatal(out)
		}
		if config.IsShadowRepo(config.ShadowGitDir(dir)) {
			t.Fatal("published a broken shadow repository")
		}
		if cfg, err := config.Load(filepath.Join(dir, config.ConfigFileName)); err != nil || cfg.Mode != config.ModeCompressOnly {
			t.Fatalf("failed init changed project mode: %+v, %v", cfg, err)
		}
		write(".gitignore", "/nested/\n")
		run(hgit, "init", "--mode", "shadow", "--no-seed")
		if got, err := os.ReadFile(filepath.Join(dir, metrics)); err != nil || string(got) != "preserve\n" {
			t.Fatalf("lost metrics: %q, %v", got, err)
		}
		if got := run(shim, "ls-tree", "-r", "--name-only", "HEAD"); got != ".gitignore\ndata" {
			t.Fatalf("wrong baseline paths: %q", got)
		}
	})

	t.Run("backup failure and mixed changes", func(t *testing.T) {
		dir, run, reject, write := safetyFixture(t, git, env)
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

	for _, reserved := range []string{config.ConfigFileName, config.ShadowDirName + "/HEAD"} {
		t.Run("tracked metadata "+reserved, func(t *testing.T) {
			_, run, reject, _ := safetyFixture(t, git, env)
			run(hgit, "init")
			before := run(shim, "rev-parse", "--git-dir")
			run(shim, "add", "-f", "--", reserved)
			reject(hgit, "cp")
			reject(hgit, "rollback")
			for _, args := range [][]string{{"stash"}, {"stash", "push"}, {"stash", "save"}, {"stash", "--staged"}} {
				if out := reject(shim, args...); !strings.Contains(out, "blocked git stash") {
					t.Fatalf("%v did not protect staged metadata: %s", args, out)
				}
			}
			if run(shim, "stash", "list") != "" {
				t.Fatal("blocked stash changed history")
			}
			if run(shim, "rev-parse", "--git-dir") != before || run(shim, "ls-files", "--", reserved) != reserved {
				t.Fatal("lost routing or staged metadata")
			}
		})
	}

	t.Run("promotion protects staged-only data and unrelated files", func(t *testing.T) {
		dir, run, reject, write := safetyFixture(t, git, env)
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
	t.Run("clean preserves history and routing", func(t *testing.T) {
		dir, run, reject, write := safetyFixture(t, git, env)
		run(hgit, "init")
		write("data", "saved\n")
		run(hgit, "cp", "checkpoint")
		head := run(shim, "rev-parse", "HEAD")
		for _, args := range [][]string{{"clean", "-fdx"}, {"--raw", "clean", "-X", "-df"}, {"clean", "-e", "-n", "-fdX"}, {"clean", "-fx", "-n", "--no-dry-run"}, {"clean", "-fd", "--exclude=!.hasugit.json"}} {
			reject(shim, args...)
		}
		run(shim, "clean", "-fdxn")
		write(".gitignore", "!/.hasugit.json\n!/.hasu-git/\n")
		reject(hgit, "cp", "unsafe")
		write("untracked", "remove me")
		run(shim, "clean", "-fd")
		if _, err := os.Stat(filepath.Join(dir, "untracked")); !os.IsNotExist(err) {
			t.Fatal("ordinary clean did not run")
		}
		if run(shim, "rev-parse", "HEAD") != head || run(shim, "show", "HEAD:data") != "saved" {
			t.Fatal("lost checkpoint or shadow routing")
		}
	})

	for _, mode := range []string{"shadow", "compress-only", "passthrough-log"} {
		t.Run("stash protects metadata in "+mode, func(t *testing.T) {
			dir, run, _, write := safetyFixture(t, git, env)
			run(hgit, "init", "--mode", mode)
			if mode == "shadow" {
				write("data", "saved\n")
				run(hgit, "cp", "checkpoint")
			}
			head := run(shim, "rev-parse", "HEAD")
			write("data", "draft\n")
			write("local", "untracked\n")
			for _, args := range [][]string{
				{"stash", "-a"}, {"stash", "push", "--all"}, {"stash", "save", "-qa"},
				{"--raw", "stash", "--al"}, {"stash", "push", "-m", "--", "-a"},
				{"stash", "push", "--mess", "--", "--a"}, {"stash", "push", "-qua"},
			} {
				out, code := runCmd(t, dir, env, shim, args...)
				if code != 2 || !strings.Contains(out, "blocked git stash") {
					t.Fatalf("%v: exit %d, %s", args, code, out)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, config.ConfigFileName)); err != nil {
				t.Fatal(err)
			}
			if run(shim, "rev-parse", "HEAD") != head || run(shim, "stash", "list") != "" {
				t.Fatal("blocked stash changed history")
			}
			// An ordinary -u must work, unless our own files became untracked.
			write(".gitignore", "!/.hasugit.json\n!/.hasu-git/\n")
			if out, code := runCmd(t, dir, env, shim, "stash", "push", "-u"); code != 2 {
				t.Fatalf("unsafe -u: exit %d, %s", code, out)
			}
			write(".gitignore", "")
			if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
				t.Fatal(err)
			}
			run(shim, "-C", "sub", "stash", "push", "-uqm", "--all")
			if run(shim, "show", "stash@{0}^3:local") != "untracked" || run(shim, "show", "stash@{0}:data") != "draft" {
				t.Fatal("safe stash did not save the tracked and untracked drafts")
			}
			run(shim, "stash", "pop")
			run(shim, "stash")
			run(shim, "stash", "pop")
			if run(shim, "rev-parse", "HEAD") != head {
				t.Fatal("stash lost project routing")
			}
		})
	}

	t.Run("promotion reserves both indexes", func(t *testing.T) {
		dir, run, reject, write := safetyFixture(t, git, env)
		run(hgit, "init")
		write("data", "approved\n")
		run(hgit, "cp", "approved")
		realHead := run(git, "rev-parse", "HEAD")
		shadowLock := filepath.Join(config.ShadowDirName, "index.lock")
		write(shadowLock, "other writer")
		reject(hgit, "promote", "--squash", "-m", "busy")
		if got, err := os.ReadFile(filepath.Join(dir, shadowLock)); err != nil || string(got) != "other writer" || run(git, "rev-parse", "HEAD") != realHead {
			t.Fatal("busy shadow index must stop promotion before committing or touching the other lock")
		}
		if err := os.Remove(filepath.Join(dir, shadowLock)); err != nil {
			t.Fatal(err)
		}

		// Simulate a second process staging a different version while the
		// real commit is running. Clear the hook's private candidate index.
		hook := filepath.Join(".git", "hooks", "pre-commit")
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, hook)), 0755); err != nil {
			t.Fatal(err)
		}
		write(hook, `#!/bin/sh
unset GIT_INDEX_FILE
test -f .hasu-git/index.lock || exit 1
echo concurrent >data
if git --git-dir=.hasu-git --work-tree=. add data; then exit 1; fi
echo approved >data
echo checked >.git/checked
`)
		if err := os.Chmod(filepath.Join(dir, hook), 0755); err != nil {
			t.Fatal(err)
		}
		run(hgit, "promote", "--squash", "-m", "approved")
		if _, err := os.Stat(filepath.Join(dir, ".git", "checked")); err != nil {
			t.Fatal(err)
		}
		if run(shim, "rev-parse", "HEAD") != run(git, "rev-parse", "HEAD") || run(shim, "show", ":data") != "approved" {
			t.Fatal("shadow sync did not install the promoted tree")
		}
		write("data", "next\n")
		run(shim, "add", "data")
		run(git, "add", "data")
	})

	t.Run("directory symlink resolves before dot dot", func(t *testing.T) {
		dir, run, _, write := safetyFixture(t, git, env)
		run(hgit, "init")
		if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(filepath.Join(dir, "sub"), alias); err != nil {
			t.Skip(err)
		}
		before := run(git, "rev-parse", "HEAD")
		write("sub/data", "only shadow\n")
		run(shim, "-C", alias, "add", "data")
		run(shim, "-C", alias, "-C", "..", "commit", "-qm", "via alias")
		if run(shim, "show", "HEAD:sub/data") != "only shadow" || run(git, "rev-parse", "HEAD") != before || run(git, "diff", "--cached", "--name-only") != "" {
			t.Fatal("unexpected real Git write")
		}
	})

	t.Run("ignored file survives rollback", func(t *testing.T) {
		dir, run, reject, write := safetyFixture(t, git, env)
		run(git, "rm", "data")
		write(".gitignore", "/data\n")
		run(git, "add", ".gitignore")
		run(git, "commit", "-qm", "ignore former file")
		run(hgit, "init")
		write("data", "local only\n")
		head := run(shim, "rev-parse", "HEAD")
		for _, v := range []string{"0", "1"} {
			t.Setenv("GIT_LITERAL_PATHSPECS", v)
			reject(hgit, "rollback", "HEAD^")
			data, err := os.ReadFile(filepath.Join(dir, "data"))
			if err != nil || string(data) != "local only\n" || run(shim, "rev-parse", "HEAD") != head {
				t.Fatal("lost ignored draft")
			}
		}
	})

	t.Run("no nested metadata and local excludes respected", func(t *testing.T) {
		dir, run, _, write := safetyFixture(t, git, env)
		if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
			t.Fatal(err)
		}
		if _, code := runCmd(t, filepath.Join(dir, "sub"), env, hgit, "init"); code == 0 {
			t.Fatal("accepted nested init")
		}
		write(".git/info/exclude", "/private.txt\n")
		run(hgit, "init")
		write("private.txt", "do not snapshot\n")
		write("data", "change\n")
		run(hgit, "cp", "snapshot")
		if run(shim, "ls-tree", "--name-only", "HEAD", "private.txt") != "" {
			t.Fatal("captured locally ignored file")
		}
	})

	t.Run("formatter changing approved tree stops sync", func(t *testing.T) {
		dir, run, reject, write := safetyFixture(t, git, env)
		run(hgit, "init")
		write("data", "approved\n")
		run(hgit, "cp", "approved")
		approved := run(shim, "rev-parse", "HEAD")
		if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0755); err != nil {
			t.Fatal(err)
		}
		write(".git/hooks/pre-commit", "#!/bin/sh\nprintf 'changed\\n' > data\ngit add data\n")
		if err := os.Chmod(filepath.Join(dir, ".git", "hooks", "pre-commit"), 0755); err != nil {
			t.Fatal(err)
		}
		output := reject(hgit, "promote", "--squash", "-m", "hook")
		if !strings.Contains(output, "real commit") || run(git, "show", "HEAD:data") != "changed" || run(shim, "rev-parse", "HEAD") != approved {
			t.Fatal(output)
		}
	})

	t.Run("archive displaced branch on promotion", func(t *testing.T) {
		_, run, _, write := safetyFixture(t, git, env)
		run(hgit, "init")
		write("data", "main only\n")
		run(hgit, "cp", "main")
		old := run(shim, "rev-parse", "HEAD")
		run(shim, "checkout", "-qb", "topic", "HEAD^")
		write("data", "topic\n")
		run(hgit, "cp", "topic")
		run(hgit, "promote", "--squash", "-m", "topic")
		if run(shim, "for-each-ref", "--format=%(objectname)", "refs/hasugit/pre-promote-branch/") != old {
			t.Fatal("displaced branch no longer anchored")
		}
	})
}
