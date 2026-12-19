// Package compress turns verbose human-facing git output into compact,
// LLM-friendly output while preserving machine-readable flags, valid unified
// patches when requested, explicit file paths, and all error messages.
package compress

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/MaxDeffron/hasugit/internal/config"
)

// Options controls a single compression pass.
type Options struct {
	Subcmd     string
	SubArgs    []string
	RawStdout  string
	ExitCode   int
	Config     config.Config
	StartDir   string // effective working directory (cwd or after -C)
	ChangedDir bool
	RootDir    string // repo root containing .hasugit.json
}

// Result is the output of ApplyWithOptions.
type Result struct {
	Stdout       string
	HasPathHints bool
}

// Apply is the concise helper for callers and tests that do not need subdir
// path resolution.
func Apply(subcmd string, subArgs []string, rawStdout string, exitCode int, cfg config.Config) string {
	res := ApplyWithOptions(Options{
		Subcmd:    subcmd,
		SubArgs:   subArgs,
		RawStdout: rawStdout,
		ExitCode:  exitCode,
		Config:    cfg,
	})
	return res.Stdout
}

// ApplyWithOptions compresses git stdout when safe and beneficial.
// It never alters output on non-zero exits or machine-readable/custom flags.
func ApplyWithOptions(opts Options) Result {
	raw := opts.RawStdout
	if opts.ExitCode != 0 || len(raw) == 0 {
		return Result{Stdout: raw}
	}
	if PreserveOutput(opts.Subcmd, opts.SubArgs, opts.Config) {
		return Result{Stdout: raw}
	}

	var res Result
	switch opts.Subcmd {
	case "diff":
		dopts := buildDiffOptions(opts)
		res = CompressDiffWithOptions(raw, opts.Config, dopts)
	case "show":
		dopts := buildDiffOptions(opts)
		res = CompressShowWithOptions(raw, opts.Config, dopts)
	case "status":
		res.Stdout = CompressStatus(raw)
	case "log":
		hasLimit := hasLogLimitFlag(opts.SubArgs)
		res.Stdout = CompressLog(raw, opts.Config.MaxLogEntries, hasLimit)
	case "commit", "checkout", "switch", "reset", "merge", "cherry-pick", "revert":
		res.Stdout = CompressMisc(raw)
	default:
		return Result{Stdout: raw}
	}

	// Never make output larger than raw git output.
	if len(res.Stdout) >= len(raw) {
		return Result{Stdout: raw}
	}
	return res
}

func buildDiffOptions(opts Options) DiffOptions {
	hint := "git --raw"
	if opts.ChangedDir || opts.StartDir != "" && opts.RootDir != "" && opts.StartDir != opts.RootDir {
		hint += " -C " + quoteForHint(opts.RootDir)
	}
	hint += " " + opts.Subcmd
	for _, arg := range opts.SubArgs {
		if arg == "--" {
			break
		}
		hint += " " + quoteForHint(arg)
	}
	return DiffOptions{
		Hint:          hint,
		ExplicitPaths: extractExplicitPaths(opts.SubArgs, opts.StartDir, opts.RootDir),
	}
}

// Only HEAD and its ancestors unambiguously name commits. A bare object
// ID, tag or ref can point to a blob whose bytes look exactly like a patch.
var headCommit = regexp.MustCompile(`^HEAD([~^][0-9]*)*$`)

// PreserveOutput keeps explicit exports, custom formats and unfamiliar
// argument combinations byte-for-byte intact, including their stderr.
func PreserveOutput(subcmd string, args []string, cfg config.Config) bool {
	if hasMachineOrCustomFormatFlag(subcmd, args) {
		return true
	}
	switch subcmd {
	case "diff", "show":
		if cfg.DiffFormat == config.DiffUnified {
			return true
		}
		for i, a := range args {
			if a == "--" {
				return i+1 < len(args)
			}
			if subcmd == "show" {
				if i != 0 || !headCommit.MatchString(a) {
					return true
				}
			} else if strings.HasPrefix(a, "-") && a != "--cached" && a != "--staged" && a != "-M" && a != "-C" {
				return true
			}
			if filepath.IsAbs(a) || strings.HasPrefix(filepath.ToSlash(a), "../") || strings.ContainsAny(a, ":*?[") {
				return true
			}
			// A directory selection such as "." cannot be replayed as a
			// revision before "--" in a per-file recovery command.
			if p := filepath.Clean(a); p == "." || p == ".." {
				return true
			}
		}
	case "log":
		for _, a := range args {
			if a == "--" {
				break
			}
			if strings.HasPrefix(a, "-") && !logFlag.MatchString(a) {
				return true
			}
		}
	}
	return false
}

var logFlag = regexp.MustCompile(`^(-[0-9]+|-n[0-9]*|--max-count(=[0-9]+)?|--all|--first-parent|--no-merges|--reverse|--decorate(=short)?)$`)

func hasMachineOrCustomFormatFlag(subcmd string, args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--porcelain" || strings.HasPrefix(a, "--porcelain=") ||
			a == "-z" || a == "--raw" || a == "--null" ||
			a == "--name-only" || a == "--name-status" ||
			a == "--numstat" || a == "--shortstat" || a == "--stat" ||
			strings.HasPrefix(a, "--stat=") ||
			a == "--dirstat" || strings.HasPrefix(a, "--dirstat=") ||
			a == "--summary" || a == "--check" ||
			a == "--output" || strings.HasPrefix(a, "--output=") ||
			strings.HasPrefix(a, "--format") || strings.HasPrefix(a, "--pretty") {
			return true
		}
		if subcmd == "status" {
			if strings.HasPrefix(a, "--ignored") || a == "--show-stash" || a == "--short" || a == "-v" || a == "--verbose" ||
				(strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsAny(a[1:], "sv")) {
				return true
			}
		}
	}
	return false
}

func hasLogLimitFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-n" || strings.HasPrefix(a, "-n") || strings.HasPrefix(a, "--max-count") {
			return true
		}
		if len(a) >= 2 && a[0] == '-' && a[1] >= '0' && a[1] <= '9' {
			return true
		}
	}
	return false
}

// extractExplicitPaths resolves positional paths in compact diff requests.
// Requests with an explicit "-- <path>" already pass through unchanged.
// When startDir is a subdirectory of rootDir, relative arguments are resolved
// both verbatim and relative to rootDir so `git diff foo.go` inside `src/`
// matches `src/foo.go`.
func extractExplicitPaths(args []string, startDir, rootDir string) map[string]bool {
	paths := make(map[string]bool)
	relPrefix := ""
	if startDir != "" && rootDir != "" {
		if rel, err := filepath.Rel(rootDir, startDir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			relPrefix = filepath.ToSlash(rel)
		}
	}

	addPath := func(raw string) {
		norm := normalizeRelPath(raw)
		if norm == "" {
			return
		}
		paths[norm] = true
		if relPrefix != "" {
			joined := path.Clean(relPrefix + "/" + norm)
			if !strings.HasPrefix(joined, "..") {
				paths[joined] = true
			}
		}
	}

	for _, a := range args {
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		// A real filename can contain ".." and a symlink may be dangling.
		// Check both before assuming this argument is a revision range.
		if startDir != "" {
			if _, err := os.Lstat(filepath.Join(startDir, a)); err == nil {
				addPath(a)
				continue
			}
		}
		if !strings.Contains(a, "..") && strings.ContainsAny(a, `/\.`) {
			addPath(a)
		}
	}
	return paths
}

func normalizeRelPath(p string) string {
	p = filepath.ToSlash(strings.TrimSpace(p))
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimSuffix(p, "/")
	if p == "" || p == "." {
		return ""
	}
	return path.Clean(p)
}

func matchesExplicitPath(filePath string, explicit map[string]bool) bool {
	if len(explicit) == 0 || filePath == "" {
		return false
	}
	norm := normalizeRelPath(filePath)
	if explicit[norm] {
		return true
	}
	for exp := range explicit {
		if strings.HasPrefix(norm, exp+"/") {
			return true
		}
	}
	return false
}

// matchesIgnore reports whether a repo-relative path matches any ignore pattern.
func matchesIgnore(relPath string, patterns []string) bool {
	norm := filepath.ToSlash(relPath)
	base := path.Base(norm)
	for _, pat := range patterns {
		p := filepath.ToSlash(strings.TrimSpace(pat))
		if p == "" {
			continue
		}
		if strings.HasSuffix(p, "/*") {
			prefix := strings.TrimSuffix(p, "*")
			if strings.HasPrefix(norm, prefix) || strings.Contains(norm, "/"+prefix) {
				return true
			}
		}
		if ok, _ := path.Match(p, base); ok {
			return true
		}
		if ok, _ := path.Match(p, norm); ok {
			return true
		}
	}
	return false
}
