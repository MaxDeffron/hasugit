package cli

import (
	"fmt"
	"io"
	"os"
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

func isGitDir(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "HEAD"))
	return err == nil && !info.IsDir()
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
	existingBytes, _ := os.ReadFile(excludePath)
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
	if isGitDir(shadowDir) {
		return ensureGitExclude(shadowDir, shadowExcludeEntries())
	}

	// Preserve existing metrics.jsonl if switching from compress-only/passthrough-log.
	var savedMetrics []byte
	hadMetrics := false
	metricsFile := metrics.MetricsPath(shadowDir)
	if data, err := os.ReadFile(metricsFile); err == nil {
		savedMetrics = data
		hadMetrics = true
	}

	tmpDir, err := os.MkdirTemp(rootDir, ".hasu-git-init-*")
	if err != nil {
		return err
	}
	// Remove empty temp dir so `git clone --bare` can create it cleanly.
	_ = os.RemoveAll(tmpDir)
	defer func() {
		if tmpDir != "" {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	seeded := false
	if seedFromRealGit {
		if realgit.Run(realGit, rootDir, "rev-parse", "--verify", "HEAD").ExitCode == 0 {
			if err := seedShadowFromReal(realGit, rootDir, tmpDir); err == nil {
				seeded = true
			}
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

	if hadMetrics {
		_ = os.WriteFile(metrics.MetricsPath(tmpDir), savedMetrics, 0o644)
	}

	// If an empty/metrics-only shadowDir existed previously, remove it before rename.
	if _, err := os.Stat(shadowDir); err == nil {
		if err := os.RemoveAll(shadowDir); err != nil {
			return fmt.Errorf("failed to replace non-repo %s: %w", shadowDir, err)
		}
	}

	if err := os.Rename(tmpDir, shadowDir); err != nil {
		// Restore metrics if rename failed.
		if hadMetrics {
			_ = os.MkdirAll(shadowDir, 0o755)
			_ = os.WriteFile(metricsFile, savedMetrics, 0o644)
		}
		return err
	}
	tmpDir = "" // moved into place; skip deferred cleanup

	// Create baseline snapshot AFTER moving tmpDir -> shadowDir so no temporary
	// init directory exists in rootDir and nothing outside the project is staged.
	if !seeded {
		if st, err := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "--work-tree="+rootDir, "status", "--porcelain"); err == nil && strings.TrimSpace(st) != "" {
			_ = realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "--work-tree="+rootDir, "add", "-A")
			_ = realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "--work-tree="+rootDir, "commit", "-q", "-m", "hasugit: baseline snapshot")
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
func syncShadowToRealHead(realGit, rootDir, shadowDir string) (backupRef string, err error) {
	if !isGitDir(shadowDir) {
		return "", initShadowRepo(realGit, rootDir, shadowDir, true)
	}

	// Save previous shadow HEAD before moving the branch pointer.
	if oldShadowHead, err := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "rev-parse", "--verify", "HEAD"); err == nil && oldShadowHead != "" {
		ref := "refs/hasugit/pre-promote/" + time.Now().UTC().Format("20060102-150405")
		if realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "update-ref", ref, oldShadowHead).ExitCode == 0 {
			backupRef = ref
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

	if realBranch != "" {
		if err := realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "update-ref", "refs/heads/"+realBranch, realHead).Err(); err != nil {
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

	if err := ensureGitExclude(shadowDir, shadowExcludeEntries()); err != nil {
		return backupRef, err
	}
	if err := realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "--work-tree="+rootDir, "reset", "--mixed", "-q", "HEAD").Err(); err != nil {
		return backupRef, fmt.Errorf("sync shadow index: %w", err)
	}
	return backupRef, nil
}

// saveRollbackBackup records a non-destructive snapshot of the current working
// tree into `refs/hasugit/backups/<ts>` using a temporary index file.
func saveRollbackBackup(realGit, rootDir, shadowDir string) string {
	if !isGitDir(shadowDir) {
		return ""
	}
	st, err := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "--work-tree="+rootDir, "status", "--porcelain")
	if err != nil || strings.TrimSpace(st) == "" {
		return ""
	}
	tmpIdx, err := os.CreateTemp(shadowDir, "rollback-idx-*")
	if err != nil {
		return ""
	}
	tmpIdxPath := tmpIdx.Name()
	tmpIdx.Close()
	_ = os.Remove(tmpIdxPath) // git expects non-existent index or valid index
	defer os.Remove(tmpIdxPath)

	runWithIdx := func(args ...string) realgit.Result {
		// Use exec with GIT_INDEX_FILE override so we never touch the real shadow index.
		return runGitEnv(realGit, rootDir, []string{"GIT_INDEX_FILE=" + tmpIdxPath}, args...)
	}

	if runWithIdx("--git-dir="+shadowDir, "--work-tree="+rootDir, "add", "-A").ExitCode != 0 {
		return ""
	}
	treeRes := runWithIdx("--git-dir="+shadowDir, "write-tree")
	if treeRes.ExitCode != 0 {
		return ""
	}
	tree := strings.TrimSpace(treeRes.Stdout)

	commitArgs := []string{"--git-dir=" + shadowDir, "commit-tree", tree, "-m", "hasugit: pre-rollback safety backup"}
	if head, err := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "rev-parse", "--verify", "HEAD"); err == nil && head != "" {
		commitArgs = append(commitArgs, "-p", head)
	}
	commitRes := realgit.Run(realGit, rootDir, commitArgs...)
	if commitRes.ExitCode != 0 {
		return ""
	}
	commitHash := strings.TrimSpace(commitRes.Stdout)
	ref := "refs/hasugit/backups/" + time.Now().UTC().Format("20060102-150405")
	if realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "update-ref", ref, commitHash).ExitCode != 0 {
		return ""
	}
	return ref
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
	_ = os.Chmod(tmpName, info.Mode())
	if err := os.Rename(tmpName, dst); err != nil {
		// On Windows, Rename over an existing file can occasionally fail if locked;
		// remove target only if needed or return error cleanly.
		os.Remove(tmpName)
		return err
	}
	return nil
}
