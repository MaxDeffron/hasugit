// Package config loads and saves the per-directory .hasugit.json file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	ConfigFileName = ".hasugit.json"
	ShadowDirName  = ".hasu-git"

	// Legacy v0.1 (ShadowGit) names. Never read as config, but always excluded
	// from real repositories so the two generations can coexist.
	LegacyConfigFileName = ".shadowgit.json"
	LegacyShadowDirName  = ".shadow-git"
)

type Mode string

const (
	ModeShadow         Mode = "shadow"
	ModeCompressOnly   Mode = "compress-only"
	ModePassthroughLog Mode = "passthrough-log"
)

// Diff output formats.
const (
	DiffCompact = "compact"
	DiffUnified = "unified"
)

// Defaults. Budgets of 0 in the file mean "unlimited".
const (
	DefaultContextLines  = 1
	DefaultMaxDiffLines  = 180
	DefaultMaxFileLines  = 90
	DefaultMaxLogEntries = 15
)

type Config struct {
	Enabled            bool     `json:"enabled"`
	Mode               Mode     `json:"mode"`
	DiffFormat         string   `json:"diff_format"`
	GroupRepeatedEdits bool     `json:"group_repeated_edits"`
	ContextLines       int      `json:"context_lines"`
	MaxDiffLines       int      `json:"max_diff_lines"`
	MaxFileLines       int      `json:"max_file_lines"`
	MaxLogEntries      int      `json:"max_log_entries"`
	BlockRemotePush    bool     `json:"block_remote_push"`
	IgnorePatterns     []string `json:"ignore_patterns"`
}

func Default() Config {
	return Config{
		Enabled:            true,
		Mode:               ModeShadow,
		DiffFormat:         DiffCompact,
		GroupRepeatedEdits: true,
		ContextLines:       DefaultContextLines,
		MaxDiffLines:       DefaultMaxDiffLines,
		MaxFileLines:       DefaultMaxFileLines,
		MaxLogEntries:      DefaultMaxLogEntries,
		BlockRemotePush:    true,
		IgnorePatterns: []string{
			"package-lock.json",
			"npm-shrinkwrap.json",
			"pnpm-lock.yaml",
			"yarn.lock",
			"bun.lockb",
			"Cargo.lock",
			"go.sum",
			"poetry.lock",
			"uv.lock",
			"Pipfile.lock",
			"composer.lock",
			"Gemfile.lock",
			"*.min.js",
			"*.min.css",
			"*.min.json",
			"*.map",
			"*.snap",
			"*.generated.*",
			"*.pb.go",
			"dist/*",
			"build/*",
			"vendor/*",
			"node_modules/*",
		},
	}
}

// ValidMode reports whether m is a known mode.
func ValidMode(m Mode) bool {
	return m == ModeShadow || m == ModeCompressOnly || m == ModePassthroughLog
}

// Find walks upward from startDir looking for .hasugit.json and returns
// (rootDir, cfg, found, err).
//
// The walk stops at a repository boundary: if a directory below the config
// root contains its own .git (a nested repo, submodule or worktree checkout),
// it is NOT hijacked by an outer HasuGit root.
func Find(startDir string) (string, Config, bool, error) {
	dir, err := filepath.EvalSymlinks(startDir)
	if err != nil {
		return "", Config{}, false, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", Config{}, false, err
	}
	for {
		candidate := filepath.Join(dir, ConfigFileName)
		if _, statErr := os.Lstat(candidate); statErr == nil {
			cfg, loadErr := Load(candidate)
			return dir, cfg, true, loadErr
		} else if !os.IsNotExist(statErr) {
			return dir, Config{}, false, statErr
		}
		if _, statErr := os.Lstat(filepath.Join(dir, ".git")); statErr == nil {
			return "", Config{}, false, nil // nested repo boundary
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", Config{}, false, nil
		}
		dir = parent
	}
}

// Load reads a config file on top of Default(), so missing keys keep defaults.
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	data = []byte(strings.TrimPrefix(string(data), "\ufeff")) // tolerate BOM (PowerShell 5 Out-File)
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), fmt.Errorf("%s: %w", path, err)
	}
	normalize(&cfg)
	if !ValidMode(cfg.Mode) {
		return cfg, fmt.Errorf("%s: invalid mode %q", path, cfg.Mode)
	}
	return cfg, nil
}

func normalize(cfg *Config) {
	if cfg.Mode == "" {
		cfg.Mode = ModeShadow
	}
	if cfg.DiffFormat != DiffUnified {
		cfg.DiffFormat = DiffCompact
	}
	if cfg.ContextLines < 0 {
		cfg.ContextLines = DefaultContextLines
	}
	if cfg.MaxDiffLines < 0 {
		cfg.MaxDiffLines = DefaultMaxDiffLines
	}
	if cfg.MaxFileLines < 0 {
		cfg.MaxFileLines = DefaultMaxFileLines
	}
	if cfg.MaxLogEntries < 0 {
		cfg.MaxLogEntries = DefaultMaxLogEntries
	}
}

// Save writes the config atomically (temp file + rename).
func Save(rootDir string, cfg Config) error {
	if rootDir == "" {
		return errors.New("empty root directory")
	}
	normalize(&cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return WriteFileAtomic(filepath.Join(rootDir, ConfigFileName), data, 0o644)
}

// WriteFileAtomic writes data to a temp file in the same directory and renames it.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	_ = os.Chmod(tmpName, perm)
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func ShadowGitDir(rootDir string) string {
	return filepath.Join(rootDir, ShadowDirName)
}

// IsShadowRepo checks the layout created by hgit init. A symlink or gitfile
// at the shadow path could redirect writes into the real repository.
func IsShadowRepo(dir string) bool {
	for _, name := range []string{"", "objects", "refs"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.IsDir() {
			return false
		}
	}
	head, err := os.Lstat(filepath.Join(dir, "HEAD"))
	return err == nil && head.Mode().IsRegular()
}

// ExcludeEntries are the paths HasuGit adds to info/exclude files.
func ExcludeEntries() []string {
	return []string{
		"/" + ShadowDirName + "/",
		"/" + ShadowDirName + "-init-*/",
		"/" + ConfigFileName,
		"/" + LegacyShadowDirName + "/",
		"/" + LegacyConfigFileName,
	}
}
