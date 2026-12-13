// Package shim implements the transparent per-directory `git` shim.
package shim

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/MaxDeffron/hasugit/internal/compress"
	"github.com/MaxDeffron/hasugit/internal/config"
	"github.com/MaxDeffron/hasugit/internal/metrics"
	"github.com/MaxDeffron/hasugit/internal/realgit"
)

type parsedGitArgs struct {
	targetDir         string
	hasExplicitGitDir bool
	forceReal         bool
	forceRaw          bool
	subcmd            string
	subcmdIdx         int
	subArgs           []string
	cleanArgs         []string
}

// Subcommands that always target the real repository (or create a new repo),
// never the shadow repo.
var realOnlySubcommands = map[string]bool{
	"push":       true,
	"pull":       true,
	"fetch":      true,
	"remote":     true,
	"clone":      true,
	"submodule":  true,
	"worktree":   true,
	"ls-remote":  true,
	"init":       true,
	"daemon":     true,
	"send-email": true,
}

// Subcommands that may stream large or binary data and must never be buffered
// in memory. They still honor shadow routing when active.
var streamingSubcommands = map[string]bool{
	"archive":      true,
	"bundle":       true,
	"cat-file":     true,
	"fast-export":  true,
	"fast-import":  true,
	"hash-object":  true,
	"pack-objects": true,
	"upload-pack":  true,
	"receive-pack": true,
	"credential":   true,
	"verify-pack":  true,
	"difftool":     true,
	"mergetool":    true,
	"citool":       true,
	"gui":          true,
}

// Run executes the transparent per-directory git shim and returns the exit code.
func Run(args []string) int {
	realGit, err := realgit.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hasugit: %v\n", err)
		return 127
	}

	// Fast escape hatches: env override or recursion guard (new + legacy names).
	if envTrue("HASUGIT_OFF") || envTrue("SHADOWGIT_OFF") ||
		envTrue("HASUGIT_IN_SHIM") || envTrue("SHADOWGIT_IN_SHIM") {
		return execPassthrough(realGit, args)
	}

	parsed := parseGitArgs(args)
	if parsed.forceReal || parsed.subcmd == "" {
		return execPassthrough(realGit, parsed.cleanArgs)
	}

	startDir := parsed.targetDir
	if startDir == "" {
		startDir, _ = os.Getwd()
	}

	rootDir, cfg, found, cfgErr := config.Find(startDir)
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "hasugit: cannot load project configuration: %v\n", cfgErr)
		return 1
	}
	if !found || !cfg.Enabled {
		return execPassthrough(realGit, parsed.cleanArgs)
	}

	shadowDir := config.ShadowGitDir(rootDir)

	// In shadow mode, handle remote/init commands before injecting --git-dir.
	if cfg.Mode == config.ModeShadow && realOnlySubcommands[parsed.subcmd] {
		if parsed.subcmd == "push" && cfg.BlockRemotePush {
			fmt.Fprintf(os.Stderr, "hasugit: blocked 'git push' while shadow mode is active.\n"+
				"Run 'hgit promote --squash -m \"...\"' or 'git --real push' to publish from your real repository.\n")
			return 2
		}
		return execPassthrough(realGit, parsed.cleanArgs)
	}

	// Build effective args (inject shadow --git-dir/--work-tree in shadow mode).
	execArgs := parsed.cleanArgs
	if cfg.Mode == config.ModeShadow && !parsed.hasExplicitGitDir {
		if !config.IsShadowRepo(shadowDir) {
			fmt.Fprintf(os.Stderr, "hasugit: missing or invalid shadow repository %s. Check the directory before running 'hgit init', or use 'git --real' explicitly.\n", shadowDir)
			return 1
		}
		execArgs = append([]string{
			"--git-dir=" + shadowDir,
			"--work-tree=" + rootDir,
		}, parsed.cleanArgs...)
	}

	// Interactive or binary/streaming commands bypass buffering, while still
	// respecting shadow-repo routing computed above!
	if isInteractive(parsed.subcmd, parsed.subArgs) || isStreaming(parsed.subcmd) {
		return execPassthrough(realGit, execArgs)
	}

	// `git --raw <subcmd>` bypasses compression while keeping shadow routing.
	if parsed.forceRaw {
		return runCaptured(realGit, execArgs, parsed.subcmd, parsed.subArgs, startDir, rootDir, shadowDir, cfg, false)
	}

	// Mode: passthrough-log -> byte-identical output, local metrology only.
	if cfg.Mode == config.ModePassthroughLog {
		return runCaptured(realGit, execArgs, parsed.subcmd, parsed.subArgs, startDir, rootDir, shadowDir, cfg, false)
	}

	// Modes: shadow & compress-only -> compress output + record local metrology.
	return runCaptured(realGit, execArgs, parsed.subcmd, parsed.subArgs, startDir, rootDir, shadowDir, cfg, true)
}

func runCaptured(realGit string, execArgs []string, subcmd string, subArgs []string, startDir, rootDir, shadowDir string, cfg config.Config, doCompress bool) int {
	start := time.Now()
	cmd := exec.Command(realGit, execArgs...)
	cmd.Stdin = os.Stdin
	cmd.Env = realgit.ShimEnv(realGit, "GIT_PAGER=cat", "PAGER=cat")

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	err := cmd.Run()
	elapsedMs := time.Since(start).Milliseconds()

	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			fmt.Fprintf(os.Stderr, "hasugit: failed to run git: %v\n", err)
			return 1
		}
	}

	rawStdout := stdoutBuf.String()
	rawStderr := stderrBuf.String()

	outStdout := rawStdout
	outStderr := rawStderr
	if doCompress {
		res := compress.ApplyWithOptions(compress.Options{
			Subcmd:    subcmd,
			SubArgs:   subArgs,
			RawStdout: rawStdout,
			ExitCode:  exitCode,
			Config:    cfg,
			StartDir:  startDir,
			RootDir:   rootDir,
		})
		outStdout = res.Stdout
		outStderr = compress.CompressStderr(rawStderr, exitCode)
		if res.Notes != "" {
			if outStderr != "" && !strings.HasSuffix(outStderr, "\n") {
				outStderr += "\n"
			}
			outStderr += res.Notes
		}
	}

	if len(outStdout) > 0 {
		_, _ = os.Stdout.WriteString(outStdout)
	}
	if len(outStderr) > 0 {
		_, _ = os.Stderr.WriteString(outStderr)
	}

	rawCombined := rawStdout + rawStderr
	outCombined := outStdout + outStderr
	ev := metrics.MakeEvent(string(cfg.Mode), subcmd, subArgs, exitCode, rawCombined, outCombined, elapsedMs)
	_ = metrics.Record(shadowDir, ev)

	return exitCode
}

func parseGitArgs(args []string) parsedGitArgs {
	res := parsedGitArgs{subcmdIdx: -1}
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" {
		res.hasExplicitGitDir = true
	}

	cwd, _ := os.Getwd()
	curDir := cwd

	valueFlags := map[string]bool{
		"-C":             true,
		"-c":             true,
		"--git-dir":      true,
		"--work-tree":    true,
		"--namespace":    true,
		"--super-prefix": true,
		"--config-env":   true,
	}

	resolveDir := func(p string) {
		if filepath.IsAbs(p) {
			curDir = filepath.Clean(p)
		} else {
			curDir = filepath.Join(curDir, p)
		}
	}

	clean := make([]string, 0, len(args))
	for i := 0; i < len(args); {
		a := args[i]
		if res.subcmd == "" {
			if a == "--real" {
				res.forceReal = true
				i++
				continue
			}
			if a == "--raw" {
				res.forceRaw = true
				i++
				continue
			}
			if a == "--git-dir" || strings.HasPrefix(a, "--git-dir=") ||
				a == "--work-tree" || strings.HasPrefix(a, "--work-tree=") {
				res.hasExplicitGitDir = true
			}
			if a == "-C" && i+1 < len(args) {
				resolveDir(args[i+1])
				clean = append(clean, a, args[i+1])
				i += 2
				continue
			}
			if valueFlags[a] && i+1 < len(args) {
				clean = append(clean, a, args[i+1])
				i += 2
				continue
			}
			if strings.HasPrefix(a, "-") {
				clean = append(clean, a)
				i++
				continue
			}
			// First non-flag token is the git subcommand.
			res.subcmd = a
			res.subcmdIdx = len(clean)
			clean = append(clean, a)
			i++
			continue
		}

		clean = append(clean, a)
		i++
	}

	res.cleanArgs = clean
	res.targetDir = curDir
	if res.subcmdIdx >= 0 && res.subcmdIdx+1 < len(clean) {
		res.subArgs = clean[res.subcmdIdx+1:]
	}
	return res
}

func isStreaming(subcmd string) bool {
	if streamingSubcommands[subcmd] {
		return true
	}
	return strings.HasPrefix(subcmd, "credential-") ||
		strings.HasPrefix(subcmd, "remote-") ||
		strings.HasPrefix(subcmd, "http-")
}

func isInteractive(subcmd string, subArgs []string) bool {
	for _, a := range subArgs {
		if a == "--" {
			break
		}
		if a == "-i" || a == "--interactive" {
			return true
		}
		if (a == "-p" || a == "--patch") &&
			(subcmd == "add" || subcmd == "checkout" || subcmd == "restore" || subcmd == "reset" || subcmd == "stash") {
			return true
		}
		if (a == "-e" || a == "--edit") && subcmd == "add" {
			return true
		}
	}
	if subcmd == "commit" {
		hasMsg := false
		for _, a := range subArgs {
			if a == "--" {
				break
			}
			if a == "-m" || strings.HasPrefix(a, "-m") ||
				a == "--message" || strings.HasPrefix(a, "--message=") ||
				a == "-F" || strings.HasPrefix(a, "-F") ||
				a == "--file" || strings.HasPrefix(a, "--file=") ||
				a == "-C" || strings.HasPrefix(a, "-C") ||
				a == "--reuse-message" || strings.HasPrefix(a, "--reuse-message=") ||
				a == "--no-edit" || a == "--dry-run" {
				hasMsg = true
				break
			}
		}
		if !hasMsg {
			if fi, err := os.Stdin.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
				return true
			}
		}
	}
	return false
}

func envTrue(name string) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(name)))
	return v == "1" || v == "true" || v == "yes"
}
