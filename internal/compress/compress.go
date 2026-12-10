// Package compress turns verbose human-facing git output into compact,
// LLM-friendly output while preserving machine-readable flags, valid unified
// patches when requested, explicit file paths, and all error messages.
package compress

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/MaxDeffron/hasugit/internal/config"
)

// Options controls a single compression pass.
type Options struct {
	Subcmd    string
	SubArgs   []string
	RawStdout string
	ExitCode  int
	Config    config.Config
	StartDir  string // effective working directory (cwd or after -C)
	RootDir   string // repo root containing .hasugit.json
}

// Result is the output of ApplyWithOptions.
type Result struct {
	Stdout string
	// Notes holds non-patch diagnostic lines (e.g. omitted-file notices in
	// unified/patch mode) that must go to stderr so stdout stays valid for
	// `git apply`.
	Notes string
}

// Apply is the concise helper for callers and tests that do not need subdir
// path resolution or separate stderr notes.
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
	if hasMachineOrCustomFormatFlag(opts.Subcmd, opts.SubArgs) {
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

	// Never make output larger than raw git output (unless unified mode omitted
	// files to stderr, where stdout is already strictly smaller).
	if len(res.Stdout)+len(res.Notes) >= len(raw) && len(res.Notes) == 0 {
		return Result{Stdout: raw}
	}
	return res
}

func buildDiffOptions(opts Options) DiffOptions {
	patchFlag := hasPatchPreservingFlag(opts.SubArgs)
	return DiffOptions{
		Unified:         opts.Config.DiffFormat == config.DiffUnified || patchFlag,
		PatchFlag:       patchFlag,
		PreserveContext: hasExplicitContextFlag(opts.SubArgs),
		ExplicitPaths:   extractExplicitPaths(opts.SubArgs, opts.StartDir, opts.RootDir),
	}
}

// hasPatchPreservingFlag reports whether the caller asked for a patch-oriented
// diff format that must remain 100% valid `git apply` input.
func hasPatchPreservingFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--patch" || a == "-p" || a == "-u" ||
			a == "--binary" || a == "--full-index" {
			return true
		}
	}
	return false
}

// hasExplicitContextFlag reports whether the caller explicitly specified diff
// context lines (-U<N>, -U <N>, --unified[=<N>], -W, --function-context).
func hasExplicitContextFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-U" || a == "--unified" || strings.HasPrefix(a, "--unified=") ||
			a == "-W" || a == "--function-context" ||
			strings.HasPrefix(a, "--inter-hunk-context") {
			return true
		}
		if len(a) >= 3 && strings.HasPrefix(a, "-U") && isAllDigits(a[2:]) {
			return true
		}
	}
	return false
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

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
		switch subcmd {
		case "status":
			if a == "--short" || a == "-v" || a == "--verbose" ||
				(strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsAny(a[1:], "sv")) {
				return true
			}
		case "log":
			if a == "--oneline" || a == "-p" || a == "--patch" ||
				a == "--graph" || a == "--cc" || a == "--full-diff" {
				return true
			}
		case "diff", "show":
			if a == "--word-diff" || strings.HasPrefix(a, "--word-diff=") ||
				a == "--color-words" || strings.HasPrefix(a, "--color-words=") ||
				a == "--cc" || a == "-s" || a == "--no-patch" {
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

// diffValueFlags are diff/show flags that consume the next argument as a value
// (not a file path).
var diffValueFlags = map[string]bool{
	"-U":                   true,
	"-S":                   true,
	"-G":                   true,
	"-O":                   true,
	"-L":                   true,
	"--output":             true,
	"--diff-filter":        true,
	"--src-prefix":         true,
	"--dst-prefix":         true,
	"--line-prefix":        true,
	"--relative":           true,
	"--inter-hunk-context": true,
	"--find-renames":       true,
	"--find-copies":        true,
	"--abbrev":             true,
	"--color":              true,
	"--submodule":          true,
}

// extractExplicitPaths returns repo-relative file/dir paths explicitly requested
// by the caller (after "--", or as path-like positional arguments).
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

	afterDash := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			afterDash = true
			continue
		}
		if afterDash {
			addPath(a)
			continue
		}
		if diffValueFlags[a] {
			i++ // skip flag value
			continue
		}
		if strings.HasPrefix(a, "-") || strings.Contains(a, "..") {
			continue
		}
		// Positional arg before "--": treat as explicit path if it looks like
		// a path (has separator or dot) or exists on disk in startDir.
		if strings.Contains(a, "/") || strings.Contains(a, `\`) || strings.Contains(a, ".") {
			addPath(a)
			continue
		}
		if startDir != "" {
			if _, err := os.Stat(filepath.Join(startDir, a)); err == nil {
				addPath(a)
			}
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
