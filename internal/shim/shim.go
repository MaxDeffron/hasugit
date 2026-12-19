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
	dirErr            error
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

	if parsed.dirErr != nil {
		fmt.Fprintf(os.Stderr, "hasugit: cannot resolve Git working directory: %v\n", parsed.dirErr)
		return 1
	}
	startDir := parsed.targetDir

	rootDir, cfg, found, cfgErr := config.Find(startDir)
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "hasugit: cannot load project configuration: %v\n", cfgErr)
		return 1
	}
	if !found || !cfg.Enabled {
		return execPassthrough(realGit, parsed.cleanArgs)
	}

	// Ignored paths include the entire shadow history. Even --raw must
	// protect them. Allow previews, but never run a destructive -x/-X.
	if parsed.subcmd == "clean" && unsafeClean(parsed.subArgs) {
		fmt.Fprintln(os.Stderr, "hasugit: blocked git clean that could remove .hasu-git and .hasugit.json. Use a dry run and clean specific build outputs instead.")
		return 2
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

	if parsed.subcmd == "clean" {
		// Command-line excludes outrank project .gitignore negations.
		at := len(execArgs) - len(parsed.subArgs)
		execArgs = append(execArgs[:at:at], "-e", "/"+config.ShadowDirName+"/", "-e", "/"+config.ConfigFileName, "-e", "/.git")
		execArgs = append(execArgs, parsed.subArgs...)
	}

	if parsed.subcmd == "stash" {
		// Stash cleans up internally, without going through the shim again.
		// Check before Git creates the stash or removes any files.
		cleanup, all := stashCleanup(parsed.subArgs)
		if all {
			fmt.Fprintln(os.Stderr, "hasugit: blocked git stash --all because it can remove .hasu-git and .hasugit.json. Use git stash push -u to leave ignored files in place.")
			return 2
		}
		if cleanup {
			// Even a plain stash resets staged paths. An ignore negation
			// or git add -f may have put our metadata in the index.
			// Keep the same global Git arguments, including -C and --git-dir.
			n := len(execArgs) - len(parsed.subArgs) - 1
			for _, path := range []string{shadowDir + "/", filepath.Join(rootDir, config.ConfigFileName)} {
				check := append(execArgs[:n:n], "check-ignore", "-q", "--", path)
				if realgit.Run(realGit, "", check...).ExitCode != 0 {
					fmt.Fprintf(os.Stderr, "hasugit: blocked git stash. Cannot confirm %s is ignored. Check the index, .gitignore and info/exclude.\n", path)
					return 2
				}
			}
		}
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
	if doCompress && !compress.PreserveOutput(subcmd, subArgs, cfg) {
		cwd, _ := os.Getwd()
		// Compare physical paths on both sides. Windows can spell the
		// current directory differently from its resolved long path.
		if cwd != startDir {
			cwd, _ = filepath.EvalSymlinks(cwd)
		}
		res := compress.ApplyWithOptions(compress.Options{
			Subcmd:     subcmd,
			SubArgs:    subArgs,
			RawStdout:  rawStdout,
			ExitCode:   exitCode,
			Config:     cfg,
			StartDir:   startDir,
			RootDir:    rootDir,
			ChangedDir: cwd != startDir,
		})
		outStdout = res.Stdout
		outStderr = compress.CompressStderr(rawStderr, exitCode)
		if res.HasPathHints && startDir != rootDir {
			// A relative diff can display a path identical to a different
			// file at the project root. Only query config when the compact
			// output would actually tell the user to rerun from that root.
			n := len(execArgs) - len(subArgs) - 1
			check := append(execArgs[:n:n], "config", "--bool", "--get", "diff.relative")
			relative := realgit.Run(realGit, "", check...)
			if relative.ExitCode != 1 && (relative.ExitCode != 0 || strings.TrimSpace(relative.Stdout) != "false") {
				outStdout, outStderr = rawStdout, rawStderr
			}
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
	ev := metrics.MakeEvent(string(cfg.Mode), subcmd, subArgs, exitCode, rawCombined, outCombined, time.Since(start).Milliseconds())
	_ = metrics.Record(shadowDir, ev)

	return exitCode
}

func parseGitArgs(args []string) parsedGitArgs {
	res := parsedGitArgs{subcmdIdx: -1}
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" {
		res.hasExplicitGitDir = true
	}

	curDir, err := os.Getwd()
	if err == nil {
		curDir, err = filepath.EvalSymlinks(curDir)
	}
	res.dirErr = err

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
		if res.dirErr != nil || p == "" {
			return
		}
		// Join would collapse alias/.. before following the symlink.
		// Resolve each -C as Git does when it changes directories.
		if !filepath.IsAbs(p) {
			p = curDir + string(filepath.Separator) + p
		}
		curDir, res.dirErr = filepath.EvalSymlinks(p)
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

// Only stash push (the default) and save reset the stashed files. Accept
// clustered short options and Git's long-option abbreviations. A message
// or pathspec file can itself be named "--", "-a" or "--all".
func stashCleanup(args []string) (cleanup, all bool) {
	if len(args) > 0 {
		switch args[0] {
		case "show", "list", "drop", "apply", "pop", "branch", "clear", "create", "store", "export", "import":
			return false, false
		}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return true, false
		case strings.HasPrefix(a, "--"):
			switch {
			case strings.HasPrefix("--all", a):
				return true, true
			case strings.HasPrefix("--message", a), strings.HasPrefix("--pathspec-from-file", a):
				i++
			}
		case strings.HasPrefix(a, "-"):
			flags, msg, hasMessage := strings.Cut(a[1:], "m")
			if strings.Contains(flags, "a") {
				return true, true
			}
			if hasMessage && msg == "" {
				i++
			}
		}
	}
	return true, false
}

// Git clean accepts clustered short flags and -e consumes its argument.
// An exclude with a negation can also re-include HasuGit's own files.
func unsafeClean(args []string) bool {
	dangerous, preview := false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		var pattern string
		switch {
		case a == "--dry-run":
			preview = true
		case strings.HasPrefix(a, "--no-"):
			// Git accepts abbreviated negations, including --no-dry-run.
			preview = false
		case strings.HasPrefix(a, "--"):
			name, value, attached := strings.Cut(a, "=")
			if strings.HasPrefix("--exclude", name) {
				if !attached && i+1 < len(args) {
					i++
					value = args[i]
				}
				pattern = value
			}
		case strings.HasPrefix(a, "-"):
		flags:
			for j := 1; j < len(a); j++ {
				switch a[j] {
				case 'x', 'X':
					dangerous = true
				case 'n':
					preview = true
				case 'e':
					pattern = a[j+1:]
					if pattern == "" && i+1 < len(args) {
						i++
						pattern = args[i]
					}
					break flags
				}
			}
		}
		if strings.HasPrefix(pattern, "!") {
			dangerous = true
		}
	}
	return dangerous && !preview
}
