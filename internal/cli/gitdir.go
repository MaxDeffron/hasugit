package cli

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/MaxDeffron/hasugit/internal/config"
	"github.com/MaxDeffron/hasugit/internal/metrics"
	"github.com/MaxDeffron/hasugit/internal/realgit"
)

// resolveRealGitDirs resolves a repository's real git directory and common git
// directory (where `info/exclude` lives for linked worktrees).
// Handles both standard `.git/` directories and `.git` pointer files (`gitdir: ...`)
// used by git worktrees and submodules.
func resolveRealGitDirs(rootDir string) (gitDir, commonDir string, ok bool) {
	dotGit := filepath.Join(rootDir, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return "", "", false
	}

	if info.IsDir() {
		gitDir = dotGit
	} else {
		data, err := os.ReadFile(dotGit)
		if err != nil {
			return "", "", false
		}
		rawTarget := ""
		for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			if len(trimmed) >= 7 && strings.EqualFold(trimmed[:7], "gitdir:") {
				rawTarget = strings.TrimSpace(trimmed[7:])
				break
			}
		}
		if rawTarget == "" {
			return "", "", false
		}
		if filepath.IsAbs(rawTarget) {
			gitDir = filepath.Clean(rawTarget)
		} else {
			gitDir = filepath.Clean(filepath.Join(rootDir, rawTarget))
		}
		if gi, err := os.Stat(gitDir); err != nil || !gi.IsDir() {
			return "", "", false
		}
	}

	commonDir = gitDir
	if cdBytes, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		cd := strings.TrimSpace(string(cdBytes))
		if cd != "" {
			if filepath.IsAbs(cd) {
				commonDir = filepath.Clean(cd)
			} else {
				commonDir = filepath.Clean(filepath.Join(gitDir, cd))
			}
		}
	}
	return gitDir, commonDir, true
}

func ensureGitExclude(commonGitDir string, entries []string) error {
	info, err := os.Stat(commonGitDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	infoDir := filepath.Join(commonGitDir, "info")
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		return err
	}
	excludePath := filepath.Join(infoDir, "exclude")
	existingBytes, err := os.ReadFile(excludePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	existing := string(existingBytes)

	present := make(map[string]bool)
	for _, line := range strings.Split(strings.ReplaceAll(existing, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			present[t] = true
			// Also recognize unanchored legacy entries like ".hasu-git/" vs "/.hasu-git/"
			present[strings.TrimPrefix(t, "/")] = true
		}
	}

	var toAdd []string
	for _, entry := range entries {
		if present[entry] || present[strings.TrimPrefix(entry, "/")] {
			continue
		}
		toAdd = append(toAdd, entry)
	}
	if len(toAdd) == 0 {
		return nil
	}

	var b strings.Builder
	b.WriteString(existing)
	if len(existing) > 0 && !strings.HasSuffix(existing, "\n") {
		b.WriteByte('\n')
	}
	for _, e := range toAdd {
		b.WriteString(e + "\n")
	}
	return config.WriteFileAtomic(excludePath, []byte(b.String()), 0o644)
}

func shadowExcludeEntries() []string {
	entries := append([]string{}, config.ExcludeEntries()...)
	entries = append(entries, "/.git/", "/.git")
	return entries
}

// initShadowRepo creates `.hasu-git/` (or ensures excludes if already a valid git repo).
// Preserves any existing `metrics.jsonl` if `.hasu-git/` existed previously in
// `compress-only` or `passthrough-log` mode.
func initShadowRepo(realGit, rootDir, shadowDir string, seedFromRealGit bool) error {
	if config.IsShadowRepo(shadowDir) {
		return ensureGitExclude(shadowDir, shadowExcludeEntries())
	}

	// Only an empty directory or the metrics file from a logging mode may
	// precede initialization. Never replace a damaged repo or unrelated data.
	info, err := os.Lstat(shadowDir)
	exists := err == nil
	hasMetrics := false
	if exists {
		if !info.IsDir() {
			return fmt.Errorf("refusing to replace %s: expected a directory", shadowDir)
		}
		entries, err := os.ReadDir(shadowDir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Name() != metrics.MetricsFileName || !entry.Type().IsRegular() {
				return fmt.Errorf("refusing to replace %s: unexpected entry %q", shadowDir, entry.Name())
			}
			hasMetrics = true
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	staging, err := os.MkdirTemp(rootDir, ".hasu-git-init-*")
	if err != nil {
		return err
	}
	tmpDir := filepath.Join(staging, "new")
	previous := filepath.Join(staging, "previous")
	defer os.Remove(staging) // only if empty, never recursively remove previous data
	defer os.RemoveAll(tmpDir)

	seeded := false
	if seedFromRealGit {
		if realgit.Run(realGit, rootDir, "rev-parse", "--verify", "HEAD").ExitCode == 0 {
			if err := seedShadowFromReal(realGit, rootDir, tmpDir); err != nil {
				return fmt.Errorf("seed shadow repository: %w", err)
			}
			seeded = true
		}
	}

	if !seeded {
		if err := realgit.Run(realGit, rootDir, "--git-dir="+tmpDir, "--work-tree="+rootDir, "init", "-q").Err(); err != nil {
			return err
		}
		copyGitSettings(realGit, rootDir, tmpDir)
		if err := ensureGitExclude(tmpDir, shadowExcludeEntries()); err != nil {
			return err
		}
	}

	// Copy local ignore rules once, before any baseline snapshot. Keep
	// their original ordering (including negations) and protect our paths.
	if _, common, ok := resolveRealGitDirs(rootDir); ok {
		exclude := filepath.Join(common, "info", "exclude")
		if err := copyFileAtomic(exclude, filepath.Join(tmpDir, "info", "exclude")); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := ensureGitExclude(tmpDir, shadowExcludeEntries()); err != nil {
			return err
		}
	}
	// Build and verify the baseline before publishing the repository. A
	// failed add or commit must leave the project retryable, with any
	// previous metrics and mode intact. Verify the staging area is ignored
	// as well, since a project .gitignore can override info/exclude.
	if err := checkMetadataIgnored(realGit, rootDir, tmpDir); err != nil {
		return err
	}
	if !seeded {
		repo := []string{"--git-dir=" + tmpDir, "--work-tree=" + rootDir}
		if err := realgit.Run(realGit, rootDir, append(repo, "check-ignore", "-q", "--no-index", "--", filepath.Base(staging)+"/")...).Err(); err != nil {
			return fmt.Errorf("cannot confirm temporary baseline directory is ignored: %w", err)
		}
		if err := realgit.Run(realGit, rootDir, append(repo, "add", "-A")...).Err(); err != nil {
			return fmt.Errorf("stage baseline snapshot: %w", err)
		}
		changes := realgit.Run(realGit, rootDir, append(repo, "diff", "--cached", "--quiet", "--")...)
		if changes.ExitCode == 1 {
			if err := realgit.Run(realGit, rootDir, append(repo, "commit", "-q", "-m", "hasugit: baseline snapshot")...).Err(); err != nil {
				return fmt.Errorf("commit baseline snapshot: %w", err)
			}
		} else if err := changes.Err(); err != nil {
			return fmt.Errorf("check baseline snapshot: %w", err)
		}
	}
	if exists {
		if err := os.Rename(shadowDir, previous); err != nil {
			return err
		}
	}
	if err := os.Rename(tmpDir, shadowDir); err != nil {
		if exists {
			if restoreErr := os.Rename(previous, shadowDir); restoreErr != nil {
				return fmt.Errorf("%w (previous data retained at %s: %v)", err, previous, restoreErr)
			}
		}
		return err
	}
	if hasMetrics {
		if err := os.Rename(metrics.MetricsPath(previous), metrics.MetricsPath(shadowDir)); err != nil {
			return fmt.Errorf("previous metrics retained at %s: %w", previous, err)
		}
	}
	if exists {
		if err := os.Remove(previous); err != nil {
			return fmt.Errorf("previous data retained at %s: %w", previous, err)
		}
	}

	return nil
}

func seedShadowFromReal(realGit, rootDir, targetDir string) error {
	realHead, err := realgit.Output(realGit, rootDir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	realBranch, _ := realgit.Output(realGit, rootDir, "symbolic-ref", "--short", "HEAD")

	// Fast local bare clone works for standard repos; if it fails (e.g. shallow
	// or exotic worktree), fall back to init + fetch of the exact real HEAD.
	if res := realgit.Run(realGit, rootDir, "clone", "--local", "--bare", "-q", rootDir, targetDir); res.ExitCode == 0 {
		_ = realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "config", "core.bare", "false")
		_ = realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "remote", "remove", "origin")
	} else {
		_ = os.RemoveAll(targetDir)
		if err := realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "--work-tree="+rootDir, "init", "-q").Err(); err != nil {
			return err
		}
		if err := realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "fetch", "--no-tags", "-q", rootDir, "HEAD:refs/hasugit/seed").Err(); err != nil {
			return err
		}
	}

	// Ensure shadow HEAD matches the exact real HEAD and branch (important for
	// linked worktrees where clone might follow the main repo's default branch).
	if realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "cat-file", "-e", realHead+"^{commit}").ExitCode != 0 {
		if err := realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "fetch", "--no-tags", "-q", rootDir, "HEAD:refs/hasugit/seed").Err(); err != nil {
			return err
		}
	}
	if realBranch != "" {
		_ = realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "update-ref", "refs/heads/"+realBranch, realHead)
		_ = realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "symbolic-ref", "HEAD", "refs/heads/"+realBranch)
	} else {
		_ = realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "update-ref", "--no-deref", "HEAD", realHead)
	}
	_ = realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "update-ref", "-d", "refs/hasugit/seed")

	copyGitSettings(realGit, rootDir, targetDir)
	if err := ensureGitExclude(targetDir, shadowExcludeEntries()); err != nil {
		return err
	}
	return realgit.Run(realGit, rootDir, "--git-dir="+targetDir, "--work-tree="+rootDir, "reset", "--mixed", "-q", "HEAD").Err()
}

// syncShadowToRealHead updates `.hasu-git` in-place to match real `.git`'s HEAD
// without modifying working-tree files or touching `.hasu-git/metrics.jsonl`.
// Previous shadow HEAD (if any) is preserved under `refs/hasugit/pre-promote/<ts>`.
func syncShadowToRealHead(realGit, rootDir, shadowDir string, lock *indexLock) (backupRef string, err error) {
	if !config.IsShadowRepo(shadowDir) {
		return "", fmt.Errorf("missing or invalid shadow repository %s", shadowDir)
	}

	// Save previous shadow HEAD before moving the branch pointer.
	if oldShadowHead, err := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "rev-parse", "--verify", "HEAD"); err == nil && oldShadowHead != "" {
		backupRef, err = createBackupRef(realGit, rootDir, shadowDir, "pre-promote", oldShadowHead)
		if err != nil {
			return "", err
		}
	}

	realHead, err := realgit.Output(realGit, rootDir, "rev-parse", "HEAD")
	if err != nil {
		return backupRef, fmt.Errorf("read real HEAD: %w", err)
	}
	realBranch, _ := realgit.Output(realGit, rootDir, "symbolic-ref", "--short", "HEAD")

	// Fetch the new real HEAD commit into .hasu-git (zero working-tree writes).
	if err := realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "fetch", "--no-tags", "--force", "-q", rootDir, "HEAD:refs/hasugit/promoted-head").Err(); err != nil {
		return backupRef, fmt.Errorf("fetch real HEAD into shadow repo: %w", err)
	}

	// Prepare the new shadow index under the lock held since preflight.
	// read-tree without -u leaves the shared working files alone.
	if err := runGitEnv(realGit, rootDir, []string{"GIT_INDEX_FILE=" + lock.path},
		"--git-dir="+shadowDir, "--work-tree="+rootDir, "read-tree", realHead).Err(); err != nil {
		return backupRef, fmt.Errorf("prepare shadow index: %w", err)
	}
	if err := ensureGitExclude(shadowDir, shadowExcludeEntries()); err != nil {
		return backupRef, err
	}

	if realBranch != "" {
		// The destination may be a different branch with unpromoted work.
		dest := "refs/heads/" + realBranch
		current, _ := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "symbolic-ref", "HEAD")
		if current != dest {
			if old, err := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "rev-parse", "--verify", dest); err == nil && old != realHead {
				if _, err := createBackupRef(realGit, rootDir, shadowDir, "pre-promote-branch", old); err != nil {
					return backupRef, err
				}
			}
		}
		if err := realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "update-ref", dest, realHead).Err(); err != nil {
			return backupRef, err
		}
		if err := realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "symbolic-ref", "HEAD", "refs/heads/"+realBranch).Err(); err != nil {
			return backupRef, err
		}
	} else {
		if err := realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "update-ref", "--no-deref", "HEAD", realHead).Err(); err != nil {
			return backupRef, err
		}
	}
	_ = realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "update-ref", "-d", "refs/hasugit/promoted-head")

	return backupRef, lock.install()
}

// Use create-only updates so even a timestamp collision cannot overwrite a backup.
func createBackupRef(realGit, rootDir, shadowDir, namespace, commit string) (string, error) {
	ref := "refs/hasugit/" + namespace + "/" + time.Now().UTC().Format("20060102-150405.000000000")
	if err := realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "update-ref", ref, commit, "").Err(); err != nil {
		return "", err
	}
	return ref, nil
}

// saveRollbackBackup records the worktree and, like git stash, keeps a
// separate second parent for the index when there are staged changes.
func saveRollbackBackup(realGit, rootDir, shadowDir string) (string, error) {
	gitDir := "--git-dir=" + shadowDir
	head, err := realgit.Output(realGit, rootDir, gitDir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", err
	}
	headTree, err := realgit.Output(realGit, rootDir, gitDir, "rev-parse", head+"^{tree}")
	if err != nil {
		return "", err
	}
	indexTree, err := realgit.Output(realGit, rootDir, gitDir, "write-tree")
	if err != nil {
		return "", fmt.Errorf("save shadow index: %w", err)
	}

	// Seed the temporary index so add -A also includes tracked, ignored paths.
	tmp, err := os.MkdirTemp(shadowDir, "rollback-idx-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	if err := runGitEnv(realGit, rootDir, env, gitDir, "read-tree", indexTree).Err(); err != nil {
		return "", err
	}
	// Git reports untracked embedded repositories as paths ending in '/'.
	// Staging one would save only a gitlink, or fail for an unborn HEAD.
	// Keep these independent worktrees out of the parent snapshot.
	others, err := realgit.Output(realGit, rootDir, gitDir, "--work-tree="+rootDir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	add := []string{gitDir, "--work-tree=" + rootDir, "--no-literal-pathspecs", "add", "-A", "--"}
	for _, name := range strings.Split(others, "\x00") {
		if repo, ok := strings.CutSuffix(name, "/"); ok {
			add = append(add, ":(exclude,top,literal)"+repo)
		}
	}
	if err := runGitEnv(realGit, rootDir, env, add...).Err(); err != nil {
		return "", err
	}
	tree := runGitEnv(realGit, rootDir, env, gitDir, "write-tree")
	if err := tree.Err(); err != nil {
		return "", err
	}
	workTree := strings.TrimSpace(tree.Stdout)
	if workTree == headTree && indexTree == headTree {
		return createBackupRef(realGit, rootDir, shadowDir, "backups", head)
	}

	args := []string{gitDir, "commit-tree", workTree, "-p", head, "-m", "hasugit: pre-rollback safety backup"}
	if indexTree != headTree {
		indexCommit, err := realgit.Output(realGit, rootDir, gitDir, "commit-tree", indexTree, "-p", head, "-m", "hasugit: pre-rollback index")
		if err != nil {
			return "", err
		}
		args = append(args, "-p", indexCommit)
	}
	commit, err := realgit.Output(realGit, rootDir, args...)
	if err != nil {
		return "", err
	}
	return createBackupRef(realGit, rootDir, shadowDir, "backups", commit)
}

func copyGitSettings(realGit, rootDir, shadowDir string) {
	name, _ := realgit.Output(realGit, rootDir, "config", "--get", "user.name")
	email, _ := realgit.Output(realGit, rootDir, "config", "--get", "user.email")
	if name == "" {
		name = "HasuGit"
	}
	if email == "" {
		email = "hasugit@local"
	}
	_ = realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "config", "user.name", name)
	_ = realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "config", "user.email", email)

	// Copy repo-local line-ending and filemode settings if set on real .git.
	for _, key := range []string{"core.autocrlf", "core.eol", "core.filemode"} {
		if v, err := realgit.Output(realGit, rootDir, "config", "--local", "--get", key); err == nil && v != "" {
			_ = realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "config", key, v)
		}
	}
}

// copyFileAtomic copies src to dst via a temp file + rename in dst's directory.
func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	// Git rechecks same-size edits whose mtime matches the index. A fresh
	// timestamp on a private index copy makes those edits look unchanged.
	if err := os.Chtimes(tmpName, info.ModTime(), info.ModTime()); err != nil {
		os.Remove(tmpName)
		return err
	}
	_ = os.Chmod(tmpName, info.Mode())
	if err := os.Rename(tmpName, dst); err != nil {
		// On Windows, Rename over an existing file can occasionally fail if locked;
		// remove target only if needed or return error cleanly.
		os.Remove(tmpName)
		return err
	}
	return nil
}

// Ignored untracked files are absent from the backup. Reject both exact
// collisions and file/directory replacements before invoking reset --hard.
func checkRollbackPaths(git, root, shadow, target string) error {
	dir := "--git-dir=" + shadow
	ignored, err := realgit.Output(git, root, dir, "--work-tree="+root, "--no-literal-pathspecs", "ls-files", "--others", "--ignored", "--exclude-standard", "-z", "--", ":(exclude,top).git", ":(exclude,top)"+config.ShadowDirName)
	if err != nil {
		return err
	}
	tree, err := realgit.Output(git, root, dir, "ls-tree", "-rz", target)
	if err != nil {
		return err
	}
	tracked, err := realgit.Output(git, root, dir, "ls-files", "-z")
	if err != nil {
		return err
	}
	fold, _ := realgit.Output(git, root, dir, "config", "--bool", "core.ignorecase")
	if fold == "true" {
		ignored = strings.ToLower(ignored)
		tree = strings.ToLower(tree)
		tracked = strings.ToLower(tracked)
	}
	files, dirs := map[string]bool{}, map[string]bool{}
	for _, name := range strings.Split(ignored, "\x00") {
		if name == "" {
			continue
		}
		name = strings.TrimSuffix(name, "/")
		files[name] = true
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			dirs[parent] = true
		}
	}
	files[config.ShadowDirName] = true
	files[config.ConfigFileName] = true
	// A hard reset can write target files and remove paths in the current index.
	// Inspect their parent directories, plus the entire subtree if a file
	// or symlink would replace an existing directory. Gitlinks stay intact.
	affected := map[string]bool{}
	markParents := func(name string) {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if _, seen := affected[parent]; seen {
				break
			}
			affected[parent] = false
		}
	}
	for _, name := range strings.Split(tracked, "\x00") {
		markParents(name)
	}
	for _, entry := range strings.Split(tree, "\x00") {
		if entry == "" {
			continue
		}
		meta, name, ok := strings.Cut(entry, "\t")
		if !ok {
			return fmt.Errorf("cannot parse target tree entry %q", entry)
		}
		markParents(name)
		if !strings.HasPrefix(meta, "160000 ") {
			affected[name] = true
		}
		if dirs[name] {
			return fmt.Errorf("target would replace a directory containing ignored files: %q", name)
		}
		for p := name; p != "."; p = path.Dir(p) {
			if files[p] {
				return fmt.Errorf("target would overwrite ignored or reserved path %q", p)
			}
		}
	}
	return checkNestedRepositories(root, affected, fold == "true")
}

// A .git directory or a gitfile (linked worktree or submodule) marks a
// separate repository. Its own history and drafts are absent from our backup.
func checkNestedRepositories(root string, affected map[string]bool, fold bool) error {
	return filepath.WalkDir(root, func(name string, entry os.DirEntry, err error) error {
		if err != nil || name == root {
			return err
		}
		if entry.Name() == ".git" || (fold && strings.EqualFold(entry.Name(), ".git")) {
			if parent := filepath.Dir(name); parent != root {
				return fmt.Errorf("target or index overlaps nested Git repository %q", parent)
			}
		}
		if !entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if fold {
			rel = strings.ToLower(rel)
		}
		if affected[path.Dir(rel)] {
			affected[rel] = true
		}
		if _, inspect := affected[rel]; !inspect {
			return filepath.SkipDir
		}
		return nil
	})
}

// Check the live index as well as ignore rules. With --no-index a forced
// add of .hasugit.json would look ignored, and a rollback could delete it.
func checkMetadataIgnored(git, root, dir string) error {
	for _, p := range []string{config.ShadowDirName + "/", config.ConfigFileName} {
		if realgit.Run(git, root, "--git-dir="+dir, "--work-tree="+root, "check-ignore", "-q", "--", p).ExitCode != 0 {
			return fmt.Errorf("cannot confirm %s is ignored. Check the index, .gitignore and info/exclude", p)
		}
	}
	return nil
}
