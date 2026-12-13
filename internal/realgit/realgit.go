// Package realgit locates the real git executable, skipping any shim
// (including other HasuGit / ShadowGit shim copies earlier in PATH).
package realgit

import (
	"debug/buildinfo"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// EnvRealGit is exported to child processes so nested shims resolve instantly
// and can never bounce between each other.
const (
	EnvRealGit       = "HASUGIT_REAL_GIT"
	LegacyEnvRealGit = "SHADOWGIT_REAL_GIT"
)

// Resolve locates the real system git executable.
//
// Candidates that are the running binary, or that are Go binaries at all
// (real git is C; every HasuGit/ShadowGit shim is Go), are skipped. This
// prevents infinite recursion when several shim generations sit in PATH.
func Resolve() (string, error) {
	selfPath, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(selfPath); err == nil && r != "" {
		selfPath = r
	}
	selfInfo, _ := os.Stat(selfPath)

	ok := func(candidate string) bool {
		if candidate == "" || !isExecutableFile(candidate) {
			return false
		}
		resolved := candidate
		if r, err := filepath.EvalSymlinks(candidate); err == nil && r != "" {
			resolved = r
		}
		if samePath(resolved, selfPath) {
			return false
		}
		if selfInfo != nil {
			if info, err := os.Stat(resolved); err == nil && os.SameFile(selfInfo, info) {
				return false
			}
		}
		return !IsGoBinary(resolved)
	}

	for _, env := range []string{EnvRealGit, LegacyEnvRealGit} {
		if p := strings.TrimSpace(os.Getenv(env)); p != "" && ok(p) {
			return p, nil
		}
	}

	// Only real executables. git.cmd / git.bat are deliberately NOT accepted:
	// passing untrusted arguments through cmd.exe is an argument-injection
	// hazard (cf. "BatBadBut").
	names := []string{"git"}
	if runtime.GOOS == "windows" {
		names = []string{"git.exe"}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" || dir == "." {
			continue // never resolve git from the current directory
		}
		for _, name := range names {
			if c := filepath.Join(dir, name); ok(c) {
				return c, nil
			}
		}
	}

	var fallbacks []string
	if runtime.GOOS == "windows" {
		fallbacks = []string{
			`C:\Program Files\Git\cmd\git.exe`,
			`C:\Program Files\Git\bin\git.exe`,
			`C:\Program Files (x86)\Git\cmd\git.exe`,
		}
	} else {
		fallbacks = []string{"/usr/bin/git", "/usr/local/bin/git", "/opt/homebrew/bin/git"}
	}
	for _, fb := range fallbacks {
		if ok(fb) {
			return fb, nil
		}
	}
	return "", errors.New("could not locate the real git executable (set HASUGIT_REAL_GIT)")
}

// IsGoBinary reports whether the file is a Go-built executable across ELF
// (Linux), Mach-O (macOS), and PE (Windows), including stripped `-s -w` builds.
func IsGoBinary(path string) bool {
	_, err := buildinfo.ReadFile(path)
	return err == nil
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}
