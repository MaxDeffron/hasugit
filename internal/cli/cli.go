// Package cli implements the `hgit` management CLI.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/MaxDeffron/hasugit/internal/config"
	"github.com/MaxDeffron/hasugit/internal/metrics"
	"github.com/MaxDeffron/hasugit/internal/realgit"
)

const Version = "0.3.0-dev"

func Run(args []string) int {
	if len(args) == 0 {
		printHelp()
		return 0
	}

	// These commands operate on fixed repository and index paths. An inherited
	// override can make Git inspect one index and HasuGit replace another.
	switch args[0] {
	case "init", "mode", "checkpoint", "cp", "rollback", "promote":
		for _, name := range []string{"GIT_INDEX_FILE", "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY"} {
			if _, set := os.LookupEnv(name); set {
				fmt.Fprintf(os.Stderr, "hgit %s: unset %s before managing this project\n", args[0], name)
				return 1
			}
		}
	}

	switch args[0] {
	case "help", "-h", "--help":
		printHelp()
		return 0
	case "version", "-v", "--version":
		fmt.Printf("hasugit (hgit) %s\n", Version)
		return 0
	case "init":
		return cmdInit(args[1:])
	case "on":
		return cmdToggle(true)
	case "off":
		return cmdToggle(false)
	case "mode":
		return cmdMode(args[1:])
	case "status":
		return cmdStatus()
	case "checkpoint", "cp":
		return cmdCheckpoint(args[1:])
	case "rollback":
		return cmdRollback(args[1:])
	case "promote":
		return cmdPromote(args[1:])
	case "stats", "doctor":
		return cmdMetrics(args[0], args[1:])
	case "shim":
		return cmdShim(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "hgit: unknown command %q (run 'hgit help')\n", args[0])
		return 1
	}
}

func printHelp() {
	fmt.Print(`HasuGit (hgit) — per-directory shadow git sandbox & LLM token-saving git shim

Usage:
  hgit init [--mode shadow|compress-only|passthrough-log] [--diff-format compact|unified] [--no-seed] [--allow-push]
      Initialize HasuGit in the current directory.
      In 'shadow' mode, creates an isolated .hasu-git/ repo (seeded from
      existing .git history if present; also works in brand-new folders).
  hgit on | off
      Enable or disable HasuGit for the current project directory.
  hgit mode <shadow|compress-only|passthrough-log>
      Switch operating mode for the current project.
  hgit status
      Show HasuGit status, active mode, diff format, real git path, and token savings.
  hgit checkpoint [message]   (alias: cp)
      Create a quick snapshot commit in the shadow repo.
  hgit rollback [ref]
      Reset working tree to a shadow ref (defaults to HEAD; saves a safety backup ref first).
  hgit promote [--squash -m "<msg>"] [--dry-run] [--include-worktree]
      Preview changes, or commit the clean shadow HEAD tree into real .git.
      --include-worktree opts into all files picked up by real git add -A.
  hgit stats [--json] [--reset]
      Show local Git output savings and read patterns, or reset the metrics.
  hgit doctor [--json]
      Check local metrics for repeated reads and opportunities to reduce Git output.
  hgit shim install [--dir <path>]
      Install the transparent 'git' shim binary in an isolated shim folder.
  hgit shim env [--dir <path>]
      Print PowerShell / bash commands to enable the shim in your shell PATH.

Bypass in any project:
  git --real <args...>         Bypass shadow repo & compression (real system git)
  git --raw <args...>          Keep active repo, disable output compression
  HASUGIT_OFF=1 git ...        Temporarily disable shim via env var
`)
}

func cmdInit(args []string) int {
	cwd, err := os.Getwd()
	if err == nil {
		cwd, err = filepath.EvalSymlinks(cwd)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit init: %v\n", err)
		return 1
	}

	cfgPath := filepath.Join(cwd, config.ConfigFileName)
	alreadyHasConfig := false
	cfg := config.Default()
	if _, statErr := os.Lstat(cfgPath); statErr == nil {
		cfg, err = config.Load(cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "hgit init: %v\n", err)
			return 1
		}
		alreadyHasConfig = true
	} else if !os.IsNotExist(statErr) {
		fmt.Fprintf(os.Stderr, "hgit init: %v\n", statErr)
		return 1
	}
	seedFromGit := true

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--mode":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "hgit init: --mode requires a value")
				return 1
			}
			cfg.Mode = config.Mode(args[i+1])
			i++
		case "--diff-format":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "hgit init: --diff-format requires 'compact' or 'unified'")
				return 1
			}
			df := args[i+1]
			if df != config.DiffCompact && df != config.DiffUnified {
				fmt.Fprintf(os.Stderr, "hgit init: invalid --diff-format %q (use compact or unified)\n", df)
				return 1
			}
			cfg.DiffFormat = df
			i++
		case "--no-seed":
			seedFromGit = false
		case "--allow-push":
			cfg.BlockRemotePush = false
		default:
			fmt.Fprintf(os.Stderr, "hgit init: unknown flag %q\n", args[i])
			return 1
		}
	}

	if !config.ValidMode(cfg.Mode) {
		fmt.Fprintf(os.Stderr, "hgit init: invalid mode %q (use shadow, compress-only, or passthrough-log)\n", cfg.Mode)
		return 1
	}

	realGit, err := realgit.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit init: %v\n", err)
		return 1
	}

	shadowDir := config.ShadowGitDir(cwd)
	alreadyHadShadow := config.IsShadowRepo(shadowDir)
	_, realCommonDir, hasRealGit := resolveRealGitDirs(cwd)
	if !hasRealGit {
		if parent := filepath.Dir(cwd); parent != cwd {
			if _, _, found, err := config.Find(parent); found || err != nil {
				fmt.Fprintln(os.Stderr, "hgit init: cannot initialize inside another HasuGit project without a separate Git worktree")
				return 1
			}
		}
		// A parent repository would stage our metadata from its root.
		if _, err := os.Lstat(filepath.Join(cwd, ".git")); !os.IsNotExist(err) ||
			realgit.Run(realGit, cwd, "rev-parse", "--git-dir").ExitCode == 0 {
			fmt.Fprintln(os.Stderr, "hgit init: run from the root of a valid Git worktree")
			return 1
		}
	} else {
		if err := ensureGitExclude(realCommonDir, config.ExcludeEntries()); err != nil {
			fmt.Fprintf(os.Stderr, "hgit init: cannot protect metadata: %v\n", err)
			return 1
		}
		if err := checkMetadataIgnored(realGit, cwd, filepath.Join(cwd, ".git")); err != nil {
			fmt.Fprintf(os.Stderr, "hgit init: %v\n", err)
			return 1
		}
	}
	if cfg.Mode == config.ModeShadow {
		if err := initShadowRepo(realGit, cwd, shadowDir, hasRealGit && seedFromGit); err != nil {
			fmt.Fprintf(os.Stderr, "hgit init: failed to initialize shadow repo: %v\n", err)
			return 1
		}
	} else {
		if err := os.MkdirAll(shadowDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "hgit init: %v\n", err)
			return 1
		}
	}

	if err := config.Save(cwd, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "hgit init: %v\n", err)
		return 1
	}

	if alreadyHasConfig || alreadyHadShadow {
		fmt.Printf("HasuGit already initialized in %s (existing config & shadow history preserved)\n", cwd)
	} else {
		fmt.Printf("HasuGit initialized in %s\n", cwd)
	}
	fmt.Printf("  mode:        %s\n", cfg.Mode)
	fmt.Printf("  diff_format: %s\n", cfg.DiffFormat)
	fmt.Printf("  config:      %s\n", cfgPath)
	if cfg.Mode == config.ModeShadow {
		fmt.Printf("  shadow:      %s\n", shadowDir)
	}
	return 0
}

func cmdToggle(enabled bool) int {
	cwd, _ := os.Getwd()
	rootDir, cfg, found, err := config.Find(cwd)
	if err != nil || !found {
		fmt.Fprintf(os.Stderr, "hgit: no %s found in current directory tree (run 'hgit init' first)\n", config.ConfigFileName)
		return 1
	}
	cfg.Enabled = enabled
	if err := config.Save(rootDir, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "hgit: %v\n", err)
		return 1
	}
	state := "disabled (transparent passthrough to real git)"
	if enabled {
		state = fmt.Sprintf("enabled (mode: %s)", cfg.Mode)
	}
	fmt.Printf("HasuGit %s in %s\n", state, rootDir)
	return 0
}

func cmdMode(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: hgit mode <shadow|compress-only|passthrough-log>")
		return 1
	}
	m := config.Mode(args[0])
	if !config.ValidMode(m) {
		fmt.Fprintf(os.Stderr, "hgit mode: invalid mode %q\n", m)
		return 1
	}
	cwd, _ := os.Getwd()
	rootDir, cfg, found, err := config.Find(cwd)
	if err != nil || !found {
		fmt.Fprintf(os.Stderr, "hgit: no %s found (run 'hgit init' first)\n", config.ConfigFileName)
		return 1
	}
	// If switching into shadow mode for the first time, initialize .hasu-git/.
	if m == config.ModeShadow {
		shadowDir := config.ShadowGitDir(rootDir)
		if !config.IsShadowRepo(shadowDir) {
			realGit, err := realgit.Resolve()
			if err != nil {
				fmt.Fprintf(os.Stderr, "hgit mode: %v\n", err)
				return 1
			}
			_, realCommonDir, hasRealGit := resolveRealGitDirs(rootDir)
			if err := initShadowRepo(realGit, rootDir, shadowDir, hasRealGit); err != nil {
				fmt.Fprintf(os.Stderr, "hgit mode: failed to initialize shadow repo: %v\n", err)
				return 1
			}
			if hasRealGit {
				_ = ensureGitExclude(realCommonDir, config.ExcludeEntries())
			}
		}
	}
	cfg.Mode = m
	if err := config.Save(rootDir, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "hgit: %v\n", err)
		return 1
	}
	fmt.Printf("HasuGit mode set to %s in %s\n", m, rootDir)
	return 0
}

func cmdStatus() int {
	cwd, _ := os.Getwd()
	realGit, _ := realgit.Resolve()
	rootDir, cfg, found, err := config.Find(cwd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit status: %v\n", err)
		return 1
	}
	if !found {
		fmt.Printf("HasuGit:   NOT initialized in %s\n", cwd)
		fmt.Printf("Real git:  %s\n", realGit)
		return 0
	}
	state := "OFF"
	if cfg.Enabled {
		state = "ON"
	}
	fmt.Printf("HasuGit:   %s\n", state)
	fmt.Printf("Root:      %s\n", rootDir)
	fmt.Printf("Mode:      %s\n", cfg.Mode)
	fmt.Printf("Format:    %s\n", cfg.DiffFormat)
	if cfg.DiffFormat == config.DiffCompact {
		fmt.Printf("Grouping:  %t\n", cfg.GroupRepeatedEdits)
	}
	fmt.Printf("Real git:  %s\n", realGit)
	fmt.Printf("Limits:    context=%d, max_diff_lines=%d, max_file_lines=%d, max_log=%d\n",
		cfg.ContextLines, cfg.MaxDiffLines, cfg.MaxFileLines, cfg.MaxLogEntries)

	events, _ := metrics.LoadAll(config.ShadowGitDir(rootDir))
	if len(events) > 0 {
		sum := metrics.Summarize(events)
		fmt.Printf("Metrology: %d calls | ~%d raw tok -> ~%d out tok | saved ~%d tok (%.1f%%)\n",
			sum.TotalCalls, sum.RawTokens, sum.CompressedTokens, sum.SavedTokens, sum.SavedPercent)
	}
	return 0
}

func shadowProject() (rootDir, shadowDir string, err error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	rootDir, cfg, found, err := config.Find(cwd)
	if err != nil {
		return "", "", err
	}
	if !found || cfg.Mode != config.ModeShadow {
		return "", "", errors.New("requires an initialized HasuGit project in 'shadow' mode")
	}
	shadowDir = config.ShadowGitDir(rootDir)
	if !config.IsShadowRepo(shadowDir) {
		return "", "", fmt.Errorf("missing or invalid shadow repository %s", shadowDir)
	}
	return rootDir, shadowDir, nil
}

func cmdCheckpoint(args []string) int {
	rootDir, shadowDir, err := shadowProject()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit checkpoint: %v\n", err)
		return 1
	}
	realGit, err := realgit.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit checkpoint: %v\n", err)
		return 1
	}

	if err := checkMetadataIgnored(realGit, rootDir, shadowDir); err != nil {
		fmt.Fprintf(os.Stderr, "hgit checkpoint: %v\n", err)
		return 1
	}
	msg := strings.TrimSpace(strings.Join(args, " "))
	if msg == "" {
		msg = "checkpoint " + time.Now().Format("2006-01-02 15:04:05")
	}

	gitArgs := []string{"--git-dir=" + shadowDir, "--work-tree=" + rootDir}
	lock, err := reserveGitIndex(shadowDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit checkpoint: cannot lock shadow index: %v\n", err)
		return 1
	}
	defer lock.discard()
	if err := lock.prepare(realGit, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, "hgit checkpoint: prepare shadow index: %v\n", err)
		return 1
	}
	env := []string{"GIT_INDEX_FILE=" + lock.path}
	if err := stageCheckpoint(realGit, rootDir, env, gitArgs); err != nil {
		fmt.Fprintf(os.Stderr, "hgit checkpoint: %v\n", err)
		return 1
	}

	res := runGitEnv(realGit, rootDir, env, append(gitArgs, "commit", "-m", msg)...)
	if res.ExitCode != 0 {
		if res.Stdout != "" {
			fmt.Fprint(os.Stderr, res.Stdout)
		}
		if res.Stderr != "" {
			fmt.Fprint(os.Stderr, res.Stderr)
		}
		return res.ExitCode
	}
	if err := lock.install(); err != nil {
		fmt.Fprintf(os.Stderr, "hgit checkpoint: commit succeeded but %v\n", err)
		return 1
	}
	fmt.Print(res.Stdout)
	return 0
}

// Only reject paths with a staged version that add -A would replace. Comparing
// the two trees also handles staged deletions, renames and Git clean filters.
func stageCheckpoint(git, root string, env, repo []string) error {
	run := func(args ...string) realgit.Result {
		return runGitEnv(git, root, env, append(repo, args...)...)
	}
	diff := []string{"diff", "--cached", "--name-only", "-z", "--no-renames", "--ignore-submodules=none"}
	staged := run(append(diff, "--")...)
	if err := staged.Err(); err != nil {
		return err
	}
	if staged.Stdout == "" {
		return run("add", "-A").Err()
	}

	before := run("write-tree")
	if err := before.Err(); err != nil {
		return err
	}
	if err := run("add", "-A").Err(); err != nil {
		return err
	}
	changed := run(append(diff, strings.TrimSpace(before.Stdout), "--")...)
	if err := changed.Err(); err != nil {
		return err
	}
	paths := make(map[string]bool)
	for _, name := range strings.Split(staged.Stdout, "\x00") {
		paths[name] = true
	}
	for _, name := range strings.Split(changed.Stdout, "\x00") {
		if name != "" && paths[name] {
			return fmt.Errorf("would replace staged changes to %q. Commit the staged version first or unstage it before retrying", name)
		}
	}
	return nil
}

func cmdRollback(args []string) int {
	rootDir, shadowDir, err := shadowProject()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit rollback: %v\n", err)
		return 1
	}
	realGit, err := realgit.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit rollback: %v\n", err)
		return 1
	}

	ref := "HEAD"
	if len(args) > 0 {
		ref = args[0]
	}

	target, err := realgit.Output(realGit, rootDir, "--git-dir="+shadowDir, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit rollback: invalid target %q: %v\n", ref, err)
		return 1
	}
	if err := checkMetadataIgnored(realGit, rootDir, shadowDir); err != nil {
		fmt.Fprintf(os.Stderr, "hgit rollback: %v\n", err)
		return 1
	}
	backupRef, err := saveRollbackBackup(realGit, rootDir, shadowDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit rollback: safety backup failed, skipping reset: %v\n", err)
		return 1
	}
	fmt.Printf("Saved pre-rollback snapshot at %s\n", backupRef)

	if err := checkRollbackPaths(realGit, rootDir, shadowDir, target); err != nil {
		fmt.Fprintf(os.Stderr, "hgit rollback: skipping reset: %v\n", err)
		return 1
	}
	res := realgit.Run(realGit, rootDir, "--git-dir="+shadowDir, "--work-tree="+rootDir, "reset", "--hard", "--no-recurse-submodules", target)
	if res.ExitCode != 0 {
		if res.Stdout != "" {
			fmt.Fprint(os.Stderr, res.Stdout)
		}
		if res.Stderr != "" {
			fmt.Fprint(os.Stderr, res.Stderr)
		}
		return res.ExitCode
	}
	fmt.Print(res.Stdout)
	return 0
}

func cmdMetrics(command string, args []string) int {
	asJSON := false
	doReset := false
	for _, a := range args {
		switch {
		case a == "--json" && !asJSON:
			asJSON = true
		case a == "--reset" && command == "stats" && !doReset:
			doReset = true
		default:
			fmt.Fprintf(os.Stderr, "hgit %s: unexpected argument %q\n", command, a)
			return 1
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit %s: %v\n", command, err)
		return 1
	}
	rootDir, _, found, err := config.Find(cwd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit %s: %v\n", command, err)
		return 1
	}
	if !found {
		fmt.Fprintf(os.Stderr, "hgit %s: no %s found in current directory tree\n", command, config.ConfigFileName)
		return 1
	}
	shadowDir := config.ShadowGitDir(rootDir)

	if doReset {
		if err := metrics.Reset(shadowDir); err != nil {
			fmt.Fprintf(os.Stderr, "hgit stats --reset: %v\n", err)
			return 1
		}
		fmt.Println("HasuGit local metrics reset.")
		return 0
	}

	events, err := metrics.LoadAll(shadowDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit %s: %v\n", command, err)
		return 1
	}
	sum := metrics.Summarize(events)
	var report any = sum
	if command == "doctor" {
		report = metrics.Diagnose(sum)
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(os.Stderr, "hgit %s: %v\n", command, err)
			return 1
		}
	} else if command == "doctor" {
		fmt.Print(report)
	} else {
		fmt.Print(metrics.FormatTable(sum))
	}
	return 0
}

func cmdShim(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: hgit shim <install|env> [--dir <path>]")
		return 1
	}

	selfExe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hgit shim: %v\n", err)
		return 1
	}
	shimDir := filepath.Join(filepath.Dir(selfExe), "shim")
	for i := 1; i < len(args); i++ {
		if args[i] == "--dir" && i+1 < len(args) {
			shimDir = args[i+1]
			i++
		}
	}
	shimDir, _ = filepath.Abs(shimDir)

	switch args[0] {
	case "install":
		if err := os.MkdirAll(shimDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "hgit shim install: %v\n", err)
			return 1
		}
		targetName := "git"
		if runtime.GOOS == "windows" {
			targetName = "git.exe"
		}
		targetPath := filepath.Join(shimDir, targetName)
		if err := copyFileAtomic(selfExe, targetPath); err != nil {
			fmt.Fprintf(os.Stderr, "hgit shim install: %v\n", err)
			return 1
		}
		fmt.Printf("Installed transparent git shim at: %s\n", targetPath)
		printShimActivation(shimDir)
		return 0
	case "env":
		printShimActivation(shimDir)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "hgit shim: unknown subcommand %q\n", args[0])
		return 1
	}
}

func printShimActivation(shimDir string) {
	if runtime.GOOS == "windows" {
		fmt.Printf("\nEnable for current PowerShell session:\n  $env:PATH = \"%s;$env:PATH\"\n", shimDir)
		fmt.Printf("Only folders containing %s with \"enabled\": true are affected.\n", config.ConfigFileName)
	} else {
		fmt.Printf("\nEnable for current shell session:\n  export PATH=\"%s:$PATH\"\n", shimDir)
		fmt.Printf("Only folders containing %s with \"enabled\": true are affected.\n", config.ConfigFileName)
	}
}

func runGitEnv(realGit, dir string, extraEnv []string, args ...string) realgit.Result {
	cmd := exec.Command(realGit, args...)
	cmd.Dir = dir
	env := realgit.ShimEnv(realGit, "GIT_PAGER=cat", "PAGER=cat", "GIT_TERMINAL_PROMPT=0")
	cmd.Env = append(env, extraEnv...)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	res := realgit.Result{Stdout: so.String(), Stderr: se.String()}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode = 127
			res.Stderr += err.Error()
		}
	}
	return res
}
