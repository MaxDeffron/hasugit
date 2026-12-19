package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigDefaultsAndZeroBudgets(t *testing.T) {
	d := Default()
	if d.MaxFileLines != 90 || d.MaxDiffLines != 180 || d.ContextLines != 1 || d.DiffFormat != DiffCompact {
		t.Fatalf("unexpected defaults: %+v", d)
	}

	tmp := t.TempDir()
	// Explicit 0 values mean "unlimited" and must NOT be overwritten with defaults!
	// Also test UTF-8 BOM tolerance (Windows PowerShell Out-File).
	raw := "\ufeff{\"enabled\":true,\"mode\":\"shadow\",\"diff_format\":\"unified\",\"context_lines\":0,\"max_diff_lines\":0,\"max_file_lines\":0,\"max_log_entries\":0}\n"
	p := filepath.Join(tmp, ConfigFileName)
	if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.DiffFormat != DiffUnified || cfg.ContextLines != 0 || cfg.MaxDiffLines != 0 || cfg.MaxFileLines != 0 || cfg.MaxLogEntries != 0 {
		t.Fatalf("expected explicit 0 budgets and unified format preserved, got %+v", cfg)
	}
	if !cfg.GroupRepeatedEdits {
		t.Fatal("older configs should inherit grouping by default")
	}
	cfg.GroupRepeatedEdits = false
	if err := Save(tmp, cfg); err != nil {
		t.Fatal(err)
	}
	if saved, err := Load(p); err != nil || saved.GroupRepeatedEdits {
		t.Fatalf("grouping opt-out did not persist: %+v, %v", saved, err)
	}
}

func TestConfigFindStopsAtNestedGitBoundary(t *testing.T) {
	outer := t.TempDir()
	if err := Save(outer, Default()); err != nil {
		t.Fatal(err)
	}

	// Normal subdir inside outer SHOULD find outer config.
	sub := filepath.Join(outer, "pkg", "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	outer, err := filepath.EvalSymlinks(outer)
	if err != nil {
		t.Fatal(err)
	}
	root, _, found, err := Find(sub)
	if err != nil || !found || root != outer {
		t.Fatalf("expected subdir to find outer config, got root=%q found=%v err=%v", root, found, err)
	}

	// Nested repo with its own .git must NOT be hijacked by outer config.
	nested := filepath.Join(outer, "vendor-repo")
	nestedSub := filepath.Join(nested, "src")
	if err := os.MkdirAll(filepath.Join(nested, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(nestedSub, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, found, err := Find(nestedSub); err != nil || found {
		t.Fatalf("expected nested repo NOT hijacked by outer config, got found=%v err=%v", found, err)
	}
}
