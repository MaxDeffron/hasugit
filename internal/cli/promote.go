package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MaxDeffron/hasugit/internal/config"
	"github.com/MaxDeffron/hasugit/internal/realgit"
)

func cmdPromote(args []string) int {
	squash := false
	dryRun := false
	includeWorktree := false
	var messages []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			printPromoteHelp()
			return 0
		case a == "--squash":
			squash = true
		case a == "--include-worktree":
			includeWorktree = true
		case a == "--dry-run":
			dryRun = true
		case a == "-m" || a == "--message":
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "hgit promote: %s requires a commit message\n", a)
				return 1
			}
			messages = append(messages, args[i+1])
			i++
		case strings.HasPrefix(a, "--message="):
			messages = append(messages, strings.TrimPrefix(a, "--message="))
		case strings.HasPrefix(a, "-m") && len(a) > 2:
			messages = append(messages, strings.TrimPrefix(a[2:], "="))
		default:
			fmt.Fprintf(os.Stderr, "hgit promote: unknown flag %q (run 'hgit promote --help')\n", a)
			return 1
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote: %v\n", err)
		return 1
	}

	rootDir, cfg, found, cfgErr := config.Find(cwd)
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "hgit promote: %v\n", cfgErr)
		return 1
	}
	if !found {
		rootDir = cwd
	}

	realGit, err := realgit.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote: %v\n", err)
		return 1
	}

	realGitDir, realCommonDir, hasRealGit := resolveRealGitDirs(rootDir)
	if !hasRealGit {
		fmt.Fprintf(os.Stderr, "hgit promote: no real .git repository found in %s.\n", rootDir)
		fmt.Fprintf(os.Stderr, "Initialize one first with: git --real init\n")
		return 1
	}

	if includeWorktree && !squash {
		fmt.Fprintln(os.Stderr, "hgit promote: --include-worktree requires --squash")
		return 1
	}
	if err := ensureGitExclude(realCommonDir, config.ExcludeEntries()); err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote: cannot exclude HasuGit metadata: %v\n", err)
		return 1
	}
	if !squash {
		return previewPromote(realGit, rootDir, found && cfg.Mode == config.ModeShadow)
	}

	if !found || cfg.Mode != config.ModeShadow {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: requires an initialized HasuGit project in 'shadow' mode.\n")
		return 1
	}

	if !dryRun && !hasNonEmptyMessage(messages) {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: missing commit message.\n")
		fmt.Fprintf(os.Stderr, "Usage: hgit promote --squash -m \"feat: describe changes\"\n")
		return 1
	}

	if op := activeRealGitOperation(realGitDir); op != "" {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: real .git has a %s in progress; resolve it first.\n", op)
		return 1
	}

	shadowDir := config.ShadowGitDir(rootDir)
	if !config.IsShadowRepo(shadowDir) {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: missing or invalid shadow repository %s\n", shadowDir)
		return 1
	}
	if op := activeRealGitOperation(shadowDir); op != "" {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: shadow repo has a %s in progress. Resolve it first.\n", op)
		return 1
	}

	if err := checkMetadataIgnored(realGit, rootDir, realGitDir); err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote: %v\n", err)
		return 1
	}
	// Reserve Git's index lock and use it as a private candidate index. The
	// original index stays intact on every failure, including a rejected hook.
	indexPath := filepath.Join(realGitDir, "index")
	lockPath := indexPath + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: cannot lock real index: %v\n", err)
		return 1
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(lockPath)
		}
	}()
	if err := lock.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: %v\n", err)
		return 1
	}

	expectedTree, err := checkPromoteState(realGit, rootDir, shadowDir, includeWorktree)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: %v\n", err)
		return 1
	}

	porcelain, err := realgit.Output(realGit, rootDir, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: %v\n", err)
		return 1
	}
	if strings.TrimSpace(porcelain) == "" {
		if dryRun {
			fmt.Println("Nothing to promote: working tree already matches real .git HEAD.")
			return 0
		}
		fmt.Fprintln(os.Stderr, "hgit promote --squash: nothing to commit (working tree matches real .git HEAD).")
		return 1
	}

	env := []string{"GIT_INDEX_FILE=" + lockPath}
	if dryRun {
		// Compute the same tree as a real squash without writing any real objects.
		objects, err := os.MkdirTemp(realGitDir, "promote-objects-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "hgit promote --squash: %v\n", err)
			return 1
		}
		defer os.RemoveAll(objects)
		env = append(env, "GIT_OBJECT_DIRECTORY="+objects, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(realCommonDir, "objects"))
	}
	if err := copyFileAtomic(indexPath, lockPath); err != nil {
		if os.IsNotExist(err) {
			// An unborn real repo may have no index yet.
			err = runGitEnv(realGit, rootDir, env, "read-tree", "--empty").Err()
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "hgit promote --squash: prepare real index: %v\n", err)
			return 1
		}
	}
	if err := runGitEnv(realGit, rootDir, env, "add", "-A").Err(); err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: staging failed: %v\n", err)
		return 1
	}
	// Hooks may modify the candidate between this check and commit.
	tree := runGitEnv(realGit, rootDir, env, "write-tree")
	if err := tree.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: %v\n", err)
		return 1
	}
	candidate := strings.TrimSpace(tree.Stdout)
	if !includeWorktree && candidate != expectedTree {
		fmt.Fprintln(os.Stderr, "hgit promote --squash: real Git would commit a different tree from shadow HEAD. Review 'hgit promote' before using --include-worktree.")
		return 1
	}
	if dryRun {
		fmt.Printf("[dry-run] Would squash working-tree changes in %s into one real .git commit:\n", rootDir)
		printRealDiffPreview(realGit, rootDir)
		return 0
	}

	commitArgs := []string{"commit"}
	for _, m := range messages {
		commitArgs = append(commitArgs, "-m", m)
	}
	commitRes := runGitEnv(realGit, rootDir, env, commitArgs...)
	if commitRes.ExitCode != 0 {
		if commitRes.Stdout != "" {
			fmt.Fprint(os.Stderr, commitRes.Stdout)
		}
		if commitRes.Stderr != "" {
			fmt.Fprint(os.Stderr, commitRes.Stderr)
		}
		fmt.Fprintln(os.Stderr, "hgit promote --squash: real commit failed. The real .git index is unchanged.")
		return 1
	}

	committed = true
	if err := os.Rename(lockPath, indexPath); err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: real commit succeeded but index installation failed. Candidate retained at %s: %v\n", lockPath, err)
		return 1
	}
	newShortHead, _ := realgit.Output(realGit, rootDir, "rev-parse", "--short", "HEAD")

	actual, err := realgit.Output(realGit, rootDir, "rev-parse", "--verify", "HEAD^{tree}")
	if err != nil || actual != candidate {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: real commit %s succeeded, but its tree could not be verified against %s. Check hooks and inspect git --real show before proceeding. Shadow history was left unchanged. Do not retry the commit.\n", newShortHead, candidate)
		return 1
	}
	backupRef, syncErr := syncShadowToRealHead(realGit, rootDir, shadowDir)
	if syncErr != nil {
		fmt.Fprintf(os.Stderr, "hgit promote --squash: real commit %s succeeded, but failed to sync %s: %v\n",
			newShortHead, config.ShadowDirName, syncErr)
		return 1
	}

	fmt.Printf("Promoted working tree into real .git commit %s\n", newShortHead)
	if out := strings.TrimSpace(commitRes.Stdout); out != "" {
		fmt.Println(out)
	}
	fmt.Printf("Synced %s -> %s (metrics.jsonl preserved)\n", config.ShadowDirName, newShortHead)
	if backupRef != "" {
		fmt.Printf("Previous shadow history archived at: %s\n", backupRef)
	}
	return 0
}

// checkPromoteState rejects staged-only data that a squash or shadow sync
// could overwrite. Explicit worktree promotion only opts into unstaged files.
func checkPromoteState(realGit, rootDir, shadowDir string, includeWorktree bool) (string, error) {
	for _, repo := range []struct{ name, dir string }{
		{"real .git", filepath.Join(rootDir, ".git")},
		{"shadow", shadowDir},
	} {
		diff := realgit.Run(realGit, rootDir, "--git-dir="+repo.dir, "--work-tree="+rootDir, "diff", "--cached", "--quiet", "--ignore-submodules=none", "--")
		if diff.ExitCode == 1 {
			return "", fmt.Errorf("%s index has staged changes. Commit or unstage them first", repo.name)
		}
		if err := diff.Err(); err != nil {
			return "", err
		}
	}
	if includeWorktree {
		return "", nil
	}
	status, err := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "--work-tree="+rootDir, "status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return "", err
	}
	if status != "" {
		return "", fmt.Errorf("shadow working tree has uncommitted changes. Commit selected files in shadow first, or review 'hgit promote' before using --include-worktree")
	}
	return realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "rev-parse", "--verify", "HEAD^{tree}")
}

func previewPromote(realGit, rootDir string, isShadow bool) int {
	porcelain, err := realgit.Output(realGit, rootDir, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit promote: %v\n", err)
		return 1
	}
	if strings.TrimSpace(porcelain) == "" {
		fmt.Printf("Working tree in %s matches real .git HEAD — nothing to promote.\n", rootDir)
		return 0
	}

	fmt.Printf("Real git changes in %s:\n", rootDir)
	printRealDiffPreview(realGit, rootDir)

	if isShadow {
		fmt.Println("\nAfter reviewing the changes, promote a clean shadow commit with:")
		fmt.Println("  hgit promote --squash -m \"feat: ...\"")
		fmt.Println("Both indexes must be free of staged changes. Use --dry-run to check first.")
	}
	return 0
}

func printRealDiffPreview(realGit, rootDir string) {
	st := realgit.Run(realGit, rootDir, "status", "--short", "--untracked-files=all")
	if st.Stdout != "" {
		fmt.Print(st.Stdout)
	}
	if st.Stderr != "" {
		fmt.Fprint(os.Stderr, st.Stderr)
	}

	ds := realgit.Run(realGit, rootDir, "diff", "--stat")
	if ds.Stdout != "" {
		fmt.Print(ds.Stdout)
	}
	dsc := realgit.Run(realGit, rootDir, "diff", "--cached", "--stat")
	if dsc.Stdout != "" {
		fmt.Print(dsc.Stdout)
	}
}

func activeRealGitOperation(realGitDir string) string {
	checks := []struct {
		name  string
		label string
	}{
		{"MERGE_HEAD", "merge"},
		{"REBASE_HEAD", "rebase"},
		{"rebase-merge", "rebase"},
		{"rebase-apply", "rebase/am"},
		{"CHERRY_PICK_HEAD", "cherry-pick"},
		{"REVERT_HEAD", "revert"},
		{"BISECT_LOG", "bisect"},
	}
	for _, c := range checks {
		if _, err := os.Stat(filepath.Join(realGitDir, c.name)); err == nil {
			return c.label
		}
	}
	return ""
}

func hasNonEmptyMessage(msgs []string) bool {
	for _, m := range msgs {
		if strings.TrimSpace(m) != "" {
			return true
		}
	}
	return false
}

func printPromoteHelp() {
	fmt.Print(`Usage:
  hgit promote
      Preview working-tree changes against the real .git repository.
  hgit promote --squash -m "<message>" [--dry-run] [--include-worktree]
      Commit the clean shadow HEAD tree into real .git and sync .hasu-git.
      --include-worktree opts into all changes picked up by real git add -A,
      including untracked files. Both indexes must be free of staged changes.
`)
}
