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
	var messages []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			printPromoteHelp()
			return 0
		case a == "--squash":
			squash = true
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

	// Always ensure HasuGit metadata is excluded from the real repository.
	_ = ensureGitExclude(realCommonDir, config.ExcludeEntries())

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

	porcelain, err := realgit.Output(realGit, rootDir, "status", "--porcelain")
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

	if dryRun {
		fmt.Printf("[dry-run] Would squash working-tree changes in %s into one real .git commit:\n", rootDir)
		printRealDiffPreview(realGit, rootDir)
		return 0
	}

	// Snapshot the real .git index so any failure during add/commit leaves the
	// real repository's index untouched (zero data loss).
	realIndexPath := filepath.Join(realGitDir, "index")
	origIndex, idxErr := os.ReadFile(realIndexPath)
	hadOrigIndex := idxErr == nil
	restoreIndex := func() {
		if hadOrigIndex {
			_ = os.WriteFile(realIndexPath, origIndex, 0o644)
		} else {
			_ = os.Remove(realIndexPath)
		}
	}

	if res := realgit.Run(realGit, rootDir, "add", "-A"); res.ExitCode != 0 {
		restoreIndex()
		fmt.Fprintf(os.Stderr, "hgit promote --squash: staging failed: %s\n", strings.TrimSpace(res.Stderr))
		return 1
	}

	commitArgs := []string{"commit"}
	for _, m := range messages {
		commitArgs = append(commitArgs, "-m", m)
	}
	commitRes := realgit.Run(realGit, rootDir, commitArgs...)
	if commitRes.ExitCode != 0 {
		restoreIndex()
		if commitRes.Stdout != "" {
			fmt.Fprint(os.Stderr, commitRes.Stdout)
		}
		if commitRes.Stderr != "" {
			fmt.Fprint(os.Stderr, commitRes.Stderr)
		}
		fmt.Fprintln(os.Stderr, "hgit promote --squash: real commit failed; restored real .git index without data loss.")
		return 1
	}

	newShortHead, _ := realgit.Output(realGit, rootDir, "rev-parse", "--short", "HEAD")

	shadowDir := config.ShadowGitDir(rootDir)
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

func previewPromote(realGit, rootDir string, isShadow bool) int {
	porcelain, err := realgit.Output(realGit, rootDir, "status", "--porcelain")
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

	fmt.Println("\nTo commit into your real repository:")
	if isShadow {
		fmt.Println("  hgit promote --squash -m \"feat: ...\"")
		fmt.Println("  # or manually:")
	}
	fmt.Println("  git --real add -A && git --real commit -m \"feat: ...\"")
	return 0
}

func printRealDiffPreview(realGit, rootDir string) {
	st := realgit.Run(realGit, rootDir, "status", "--short")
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
  hgit promote --squash -m "<message>" [--dry-run]
      Stage and squash-commit all working-tree changes into real .git as one
      clean commit, then sync .hasu-git to match the new real HEAD (preserving
      .hasu-git/metrics.jsonl and archiving prior shadow history).
`)
}
