package shim_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MaxDeffron/hasugit/internal/config"
	"github.com/MaxDeffron/hasugit/internal/metrics"
	"github.com/MaxDeffron/hasugit/internal/realgit"
)

func buildTestBinaries(t *testing.T) (hgitBin, shimDir, gitShim, realGit string) {
	t.Helper()
	var err error
	realGit, err = realgit.Resolve()
	if err != nil {
		t.Fatalf("failed to resolve real git: %v", err)
	}

	tmp := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	hgitBin = filepath.Join(tmp, "hgit"+ext)
	cmd := exec.Command("go", "build", "-o", hgitBin, "../../cmd/hgit")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build hgit: %v\n%s", err, string(out))
	}

	shimDir = filepath.Join(tmp, "shim")
	installCmd := exec.Command(hgitBin, "shim", "install", "--dir", shimDir)
	if out, err := installCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to install shim: %v\n%s", err, string(out))
	}
	gitShim = filepath.Join(shimDir, "git"+ext)
	return hgitBin, shimDir, gitShim, realGit
}

func runCmdSep(t *testing.T, dir string, envExtra []string, name string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	// Strip inherited shim env vars from dogfooding shells so tests run cleanly.
	var baseEnv []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "HASUGIT_") || strings.HasPrefix(kv, "SHADOWGIT_") {
			continue
		}
		baseEnv = append(baseEnv, kv)
	}
	cmd.Env = append(baseEnv, envExtra...)
	var so, se bytes.Buffer
	cmd.Stdout = &so
	cmd.Stderr = &se
	err := cmd.Run()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("command %s %v failed to start: %v", name, args, err)
		}
	}
	return so.String(), se.String(), code
}

func runCmd(t *testing.T, dir string, envExtra []string, name string, args ...string) (string, int) {
	t.Helper()
	so, se, code := runCmdSep(t, dir, envExtra, name, args...)
	return so + se, code
}

func initRealRepo(t *testing.T, realGit, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runCmd(t, dir, nil, realGit, "init", "-q")
	runCmd(t, dir, nil, realGit, "config", "user.name", "Test User")
	runCmd(t, dir, nil, realGit, "config", "user.email", "test@local")
	runCmd(t, dir, nil, realGit, "config", "core.autocrlf", "false")
}

func TestPerDirectoryShadowIsolationOffOnAndBypass(t *testing.T) {
	hgitBin, shimDir, gitShim, realGit := buildTestBinaries(t)
	shimEnv := []string{
		"PATH=" + shimDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HASUGIT_REAL_GIT=" + realGit,
	}

	// 1. Real git repo A with initial commit
	repoA := filepath.Join(t.TempDir(), "repoA")
	initRealRepo(t, realGit, repoA)
	_ = os.WriteFile(filepath.Join(repoA, "app.js"), []byte("const a=1;\nconst b=2;\nconst c=3;\nconst x=4;\nconst d=5;\nconst e=6;\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repoA, "package-lock.json"), []byte("{\"v\":1}\n"), 0o644)
	runCmd(t, repoA, nil, realGit, "add", "-A")
	runCmd(t, repoA, nil, realGit, "commit", "-q", "-m", "init: real commit")

	// 2. Repo B without .hasugit.json -> untouched raw git
	repoB := filepath.Join(t.TempDir(), "repoB")
	initRealRepo(t, realGit, repoB)
	outB, codeB := runCmd(t, repoB, shimEnv, gitShim, "status")
	if codeB != 0 || !strings.Contains(outB, "On branch") {
		t.Fatalf("expected repoB without .hasugit.json to get raw git status, got code=%d out=%s", codeB, outB)
	}

	// 3. Initialize HasuGit in repoA
	outInit, codeInit := runCmd(t, repoA, shimEnv, hgitBin, "init", "--mode", "shadow")
	if codeInit != 0 {
		t.Fatalf("hgit init failed: %s", outInit)
	}

	// Real git status must NOT show .hasugit.json or .hasu-git/
	realSt, _ := runCmd(t, repoA, shimEnv, gitShim, "--real", "status", "--porcelain")
	if strings.TrimSpace(realSt) != "" {
		t.Fatalf("expected real git status clean after hgit init, got:\n%s", realSt)
	}

	// 4. Modify app.js & package-lock.json -> check status, diff, --raw diff
	_ = os.WriteFile(filepath.Join(repoA, "app.js"), []byte("const a=1;\nconst b=2;\nconst c=3;\nconst x=999;\nconst d=5;\nconst e=6;\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repoA, "package-lock.json"), []byte("{\"v\":2,\"big\":true}\n"), 0o644)

	statusOut, codeS := runCmd(t, repoA, shimEnv, gitShim, "status")
	if codeS != 0 || !strings.Contains(statusOut, "modified(2):") {
		t.Fatalf("expected compressed status, got code=%d:\n%s", codeS, statusOut)
	}

	diffOut, codeD := runCmd(t, repoA, shimEnv, gitShim, "diff")
	if codeD != 0 || !strings.Contains(diffOut, "=== M app.js (+1/-1) ===") ||
		!strings.Contains(diffOut, "[hasugit: omitted 1 noisy file(s): package-lock.json") {
		t.Fatalf("unexpected compressed diff (code=%d):\n%s", codeD, diffOut)
	}

	rawDiffOut, codeRaw := runCmd(t, repoA, shimEnv, gitShim, "--raw", "diff")
	if codeRaw != 0 || !strings.Contains(rawDiffOut, "diff --git a/package-lock.json b/package-lock.json") {
		t.Fatalf("expected git --raw diff to return full unfiltered diff, got code=%d:\n%s", codeRaw, rawDiffOut)
	}

	// 5. Commit inside shadow repo -> real .git stays untouched
	runCmd(t, repoA, shimEnv, gitShim, "add", "-A")
	_, codeC := runCmd(t, repoA, shimEnv, gitShim, "commit", "-m", "shadow: experimental edit")
	if codeC != 0 {
		t.Fatalf("shadow commit failed")
	}

	shadowLog, _ := runCmd(t, repoA, shimEnv, gitShim, "log")
	if !strings.Contains(shadowLog, "shadow: experimental edit") {
		t.Fatalf("expected shadow commit in shadow log, got:\n%s", shadowLog)
	}

	realLog, _ := runCmd(t, repoA, shimEnv, gitShim, "--real", "log", "--oneline")
	if strings.Contains(realLog, "shadow: experimental edit") || !strings.Contains(realLog, "init: real commit") {
		t.Fatalf("real .git history was polluted! got:\n%s", realLog)
	}

	// 6. Push blocked in shadow mode
	pushOut, pushCode := runCmd(t, repoA, shimEnv, gitShim, "push")
	if pushCode != 2 || !strings.Contains(pushOut, "blocked 'git push'") {
		t.Fatalf("expected push blocked (exit 2), got code=%d out=%s", pushCode, pushOut)
	}

	// 7. Stats (table, json, reset)
	statsOut, statsCode := runCmd(t, repoA, shimEnv, hgitBin, "stats")
	if statsCode != 0 || !strings.Contains(statsOut, "Total git calls:") {
		t.Fatalf("expected hgit stats table, got code=%d out=%s", statsCode, statsOut)
	}
	statsJSON, jsonCode := runCmd(t, repoA, shimEnv, hgitBin, "stats", "--json")
	if jsonCode != 0 {
		t.Fatalf("hgit stats --json failed: %s", statsJSON)
	}
	var sum metrics.Summary
	if err := json.Unmarshal([]byte(statsJSON), &sum); err != nil || sum.TotalCalls == 0 {
		t.Fatalf("invalid stats json (err=%v): %s", err, statsJSON)
	}

	// 8. Env overrides: HASUGIT_OFF=1 and legacy SHADOWGIT_OFF=1
	offEnv1 := append(append([]string{}, shimEnv...), "HASUGIT_OFF=1")
	if out, _ := runCmd(t, repoA, offEnv1, gitShim, "status"); !strings.Contains(out, "On branch") {
		t.Fatalf("expected HASUGIT_OFF=1 to bypass shim, got:\n%s", out)
	}
	offEnv2 := append(append([]string{}, shimEnv...), "SHADOWGIT_OFF=1")
	if out, _ := runCmd(t, repoA, offEnv2, gitShim, "status"); !strings.Contains(out, "On branch") {
		t.Fatalf("expected legacy SHADOWGIT_OFF=1 to bypass shim, got:\n%s", out)
	}

	// 9. hgit off & hgit on
	runCmd(t, repoA, shimEnv, hgitBin, "off")
	if out, _ := runCmd(t, repoA, shimEnv, gitShim, "status"); !strings.Contains(out, "On branch") {
		t.Fatalf("expected raw git status after hgit off, got:\n%s", out)
	}
	runCmd(t, repoA, shimEnv, hgitBin, "on")
	if out, _ := runCmd(t, repoA, shimEnv, gitShim, "status"); !strings.Contains(out, "branch:") {
		t.Fatalf("expected compressed status after hgit on, got:\n%s", out)
	}
}

func TestPromotePreviewSquashAndFailureRecovery(t *testing.T) {
	hgitBin, shimDir, gitShim, realGit := buildTestBinaries(t)
	shimEnv := []string{
		"PATH=" + shimDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HASUGIT_REAL_GIT=" + realGit,
	}

	repo := filepath.Join(t.TempDir(), "promo")
	initRealRepo(t, realGit, repo)
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "del.txt"), []byte("bye\n"), 0o644)
	runCmd(t, repo, nil, realGit, "add", "-A")
	runCmd(t, repo, nil, realGit, "commit", "-q", "-m", "init")

	if out, code := runCmd(t, repo, shimEnv, hgitBin, "init"); code != 0 {
		t.Fatalf("hgit init failed: %s", out)
	}

	// Make a shadow commit, then edit, delete and create files in the worktree.
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v2\n"), 0o644)
	runCmd(t, repo, shimEnv, gitShim, "add", "-A")
	runCmd(t, repo, shimEnv, gitShim, "commit", "-m", "wip 1")

	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v3\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "new.txt"), []byte("brand new\n"), 0o644)
	_ = os.Remove(filepath.Join(repo, "del.txt"))
	runCmd(t, repo, shimEnv, gitShim, "status") // record metrics events

	metricsPath := metrics.MetricsPath(config.ShadowGitDir(repo))
	metricsBefore, err := os.ReadFile(metricsPath)
	if err != nil || len(metricsBefore) == 0 {
		t.Fatalf("expected metrics.jsonl before promote, err=%v", err)
	}

	// 1. Preview promote (without --squash)
	prevOut, prevCode := runCmd(t, repo, shimEnv, hgitBin, "promote")
	if prevCode != 0 || !strings.Contains(prevOut, "a.txt") || !strings.Contains(prevOut, "hgit promote --squash") || strings.Contains(prevOut, "add -A") {
		t.Fatalf("unexpected promote preview (code=%d):\n%s", prevCode, prevOut)
	}

	// 2. Missing -m must fail safely
	if _, code := runCmd(t, repo, shimEnv, hgitBin, "promote", "--squash"); code == 0 {
		t.Fatalf("expected promote --squash without -m to fail")
	}

	// 3. Including uncommitted files requires an explicit opt-in, even for a dry-run.
	if out, code := runCmd(t, repo, shimEnv, hgitBin, "promote", "--squash", "--dry-run"); code == 0 || !strings.Contains(out, "--include-worktree") {
		t.Fatalf("expected dirty shadow refusal, got code=%d out=%s", code, out)
	}
	dryOut, dryCode := runCmd(t, repo, shimEnv, hgitBin, "promote", "--squash", "--include-worktree", "--dry-run", "-m", "dry")
	if dryCode != 0 || !strings.Contains(dryOut, "[dry-run]") {
		t.Fatalf("unexpected dry-run output (code=%d):\n%s", dryCode, dryOut)
	}
	realCountBefore, _ := runCmd(t, repo, nil, realGit, "rev-list", "--count", "HEAD")
	if strings.TrimSpace(realCountBefore) != "1" {
		t.Fatalf("expected 1 real commit before squash, got %s", realCountBefore)
	}

	// 4. Real squash promote!
	sqOut, sqCode := runCmd(t, repo, shimEnv, hgitBin, "promote", "--squash", "--include-worktree", "-m", "feat: clean squashed feature")
	if sqCode != 0 || !strings.Contains(sqOut, "Promoted working tree") || !strings.Contains(sqOut, "metrics.jsonl preserved") {
		t.Fatalf("promote --squash failed (code=%d):\n%s", sqCode, sqOut)
	}

	// Real .git should now have exactly 2 commits, clean status, and NO .hasugit.json/.hasu-git tracked
	realCountAfter, _ := runCmd(t, repo, nil, realGit, "rev-list", "--count", "HEAD")
	if strings.TrimSpace(realCountAfter) != "2" {
		t.Fatalf("expected 2 real commits after squash, got %s", realCountAfter)
	}
	realFiles, _ := runCmd(t, repo, nil, realGit, "ls-tree", "-r", "--name-only", "HEAD")
	if strings.Contains(realFiles, ".hasugit") || strings.Contains(realFiles, ".hasu-git") {
		t.Fatalf("HasuGit files leaked into real commit:\n%s", realFiles)
	}
	if !strings.Contains(realFiles, "new.txt") || strings.Contains(realFiles, "del.txt") {
		t.Fatalf("unexpected files in squashed commit:\n%s", realFiles)
	}

	// Shadow HEAD must match real HEAD and shadow status must be clean
	realHead, _ := runCmd(t, repo, nil, realGit, "rev-parse", "HEAD")
	shadowHead, _ := runCmd(t, repo, nil, realGit, "--git-dir="+config.ShadowGitDir(repo), "rev-parse", "HEAD")
	if strings.TrimSpace(realHead) != strings.TrimSpace(shadowHead) {
		t.Fatalf("shadow HEAD %q != real HEAD %q after promote", shadowHead, realHead)
	}
	shStatus, _ := runCmd(t, repo, shimEnv, gitShim, "status")
	if !strings.Contains(shStatus, "clean") {
		t.Fatalf("expected clean shadow status after promote, got:\n%s", shStatus)
	}

	// metrics.jsonl preserved!
	metricsAfter, err := os.ReadFile(metricsPath)
	if err != nil || !bytes.Contains(metricsAfter, metricsBefore) {
		t.Fatalf("metrics.jsonl was not preserved across promote --squash")
	}

	// Prior shadow history archived under refs/hasugit/pre-promote/
	refsOut, _ := runCmd(t, repo, nil, realGit, "--git-dir="+config.ShadowGitDir(repo), "for-each-ref", "refs/hasugit/pre-promote/")
	if strings.TrimSpace(refsOut) == "" {
		t.Fatalf("expected pre-promote archive ref in .hasu-git")
	}

	// 5. Clean-tree promote --squash must fail cleanly without creating empty commit
	cleanOut, cleanCode := runCmd(t, repo, shimEnv, hgitBin, "promote", "--squash", "-m", "nothing")
	if cleanCode == 0 || !strings.Contains(cleanOut, "nothing to commit") {
		t.Fatalf("expected clean promote --squash to report nothing to commit, got code=%d out=%s", cleanCode, cleanOut)
	}

	// 6. Failed commit (pre-commit hook fails) restores real .git index without data loss
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v4-unsquashed\n"), 0o644)
	hookDir := filepath.Join(repo, ".git", "hooks")
	_ = os.MkdirAll(hookDir, 0o755)
	_ = os.WriteFile(filepath.Join(hookDir, "pre-commit"), []byte("#!/bin/sh\necho 'hook blocked' >&2\nexit 1\n"), 0o755)
	failOut, failCode := runCmd(t, repo, shimEnv, hgitBin, "promote", "--squash", "--include-worktree", "-m", "should fail")
	if failCode == 0 || !strings.Contains(failOut, "hook blocked") || !strings.Contains(failOut, "index is unchanged") {
		t.Fatalf("expected failed pre-commit hook to leave index intact, got code=%d out=%s", failCode, failOut)
	}
	// Real staged diff should be empty (index restored to clean state!)
	cachedDiff, _ := runCmd(t, repo, nil, realGit, "diff", "--cached", "--name-only")
	if strings.TrimSpace(cachedDiff) != "" {
		t.Fatalf("expected real index restored (nothing staged), got:\n%s", cachedDiff)
	}
	// Working tree edit must still be intact!
	gotBody, _ := os.ReadFile(filepath.Join(repo, "a.txt"))
	if string(gotBody) != "v4-unsquashed\n" {
		t.Fatalf("working tree edit lost on failed promote: %q", string(gotBody))
	}
}

func TestExplicitContextAndValidGitApplyPatch(t *testing.T) {
	hgitBin, shimDir, gitShim, realGit := buildTestBinaries(t)
	shimEnv := []string{
		"PATH=" + shimDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HASUGIT_REAL_GIT=" + realGit,
	}

	repo := filepath.Join(t.TempDir(), "patchrepo")
	initRealRepo(t, realGit, repo)

	origLines := []string{
		"L01", "L02", "L03", "L04", "L05", "L06",
		"L07-change1",
		"L08", "L09", "L10", "L11", "L12", "L13", "L14", "L15",
		"L16-change2",
		"L17", "L18", "L19", "L20", "L21", "L22",
	}
	origContent := strings.Join(origLines, "\n") + "\n"
	modLines := append([]string{}, origLines...)
	modLines[6] = "L07-MODIFIED"
	modLines[15] = "L16-MODIFIED"
	modContent := strings.Join(modLines, "\n") + "\n"

	// Also add a CRLF file to prove unified patch preserves CRLF cleanly for git apply!
	origCRLF := "c1\r\nc2\r\nc3\r\nc4\r\nc5\r\n"
	modCRLF := "c1\r\nc2\r\nC3-MOD\r\nc4\r\nc5\r\n"

	_ = os.WriteFile(filepath.Join(repo, "code.txt"), []byte(origContent), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "crlf.txt"), []byte(origCRLF), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "package-lock.json"), []byte("{\"v\":1}\n"), 0o644)
	runCmd(t, repo, nil, realGit, "add", "-A")
	runCmd(t, repo, nil, realGit, "commit", "-q", "-m", "base")

	runCmd(t, repo, shimEnv, hgitBin, "init")

	_ = os.WriteFile(filepath.Join(repo, "code.txt"), []byte(modContent), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "crlf.txt"), []byte(modCRLF), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "package-lock.json"), []byte("{\"v\":2}\n"), 0o644)

	// 1. Explicit -U5 must preserve all 5 context lines (L02..L06 and L17..L21)
	u5Out, _, u5Code := runCmdSep(t, repo, shimEnv, gitShim, "diff", "-U5")
	if u5Code != 0 || !strings.Contains(u5Out, " L02\n") || !strings.Contains(u5Out, " L21\n") {
		t.Fatalf("expected -U5 context preserved, got code=%d:\n%s", u5Code, u5Out)
	}

	// 2. Explicit --patch produces 100% valid `git apply` patch on stdout + omission note on stderr!
	patchStdout, patchStderr, patchCode := runCmdSep(t, repo, shimEnv, gitShim, "diff", "--patch")
	if patchCode != 0 {
		t.Fatalf("git diff --patch failed: %s", patchStderr)
	}
	if !strings.Contains(patchStderr, "omitted 1 noisy file(s): package-lock.json") {
		t.Fatalf("expected omission notice on stderr in patch mode, got stderr=%q", patchStderr)
	}
	if strings.Contains(patchStdout, "[hasugit:") || strings.Contains(patchStdout, "package-lock.json") {
		t.Fatalf("patch stdout polluted:\n%s", patchStdout)
	}

	// Verify REAL `git apply --check` accepts the generated patch cleanly on a fresh checkout!
	patchFile := filepath.Join(t.TempDir(), "test.patch")
	_ = os.WriteFile(patchFile, []byte(patchStdout), 0o644)

	// Revert code.txt and crlf.txt to HEAD, then apply our tightened patch!
	_ = os.WriteFile(filepath.Join(repo, "code.txt"), []byte(origContent), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "crlf.txt"), []byte(origCRLF), 0o644)
	applyOut, applyCode := runCmd(t, repo, nil, realGit, "apply", "--check", patchFile)
	if applyCode != 0 {
		t.Fatalf("REAL git apply --check FAILED on tightened unified patch (code=%d):\n%s\nPATCH:\n%s", applyCode, applyOut, patchStdout)
	}

	// 3. Test diff_format: "unified" in .hasugit.json + git show -U5
	_ = os.WriteFile(filepath.Join(repo, "code.txt"), []byte(modContent), 0o644)
	cfg, _ := config.Load(filepath.Join(repo, config.ConfigFileName))
	cfg.DiffFormat = config.DiffUnified
	_ = config.Save(repo, cfg)

	uniStdout, _, uniCode := runCmdSep(t, repo, shimEnv, gitShim, "diff")
	if uniCode != 0 || !strings.Contains(uniStdout, "diff --git a/code.txt b/code.txt") {
		t.Fatalf("expected unified diff format, got code=%d:\n%s", uniCode, uniStdout)
	}

	// Commit and verify git show -U5 preserves 5 lines of context
	runCmd(t, repo, shimEnv, gitShim, "add", "code.txt")
	runCmd(t, repo, shimEnv, gitShim, "commit", "-m", "mod code")
	showU5, _, showCode := runCmdSep(t, repo, shimEnv, gitShim, "show", "-U5", "HEAD")
	if showCode != 0 || !strings.Contains(showU5, " L02\n") || !strings.Contains(showU5, " L21\n") {
		t.Fatalf("expected git show -U5 to preserve 5 context lines, got code=%d:\n%s", showCode, showU5)
	}

	// 4. Test --output=<file> passes through cleanly
	outPatch := filepath.Join(t.TempDir(), "via-output.patch")
	_, _, outCode := runCmdSep(t, repo, shimEnv, gitShim, "show", "--output="+outPatch, "HEAD")
	if outCode != 0 {
		t.Fatalf("git show --output failed")
	}
	if data, err := os.ReadFile(outPatch); err != nil || !strings.Contains(string(data), "L07-MODIFIED") {
		t.Fatalf("expected --output patch file written cleanly, err=%v", err)
	}
}

func TestSpacesSubdirsMinusCWorktreeAndErrors(t *testing.T) {
	hgitBin, shimDir, gitShim, realGit := buildTestBinaries(t)
	shimEnv := []string{
		"PATH=" + shimDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HASUGIT_REAL_GIT=" + realGit,
	}

	repo := filepath.Join(t.TempDir(), "edge")
	initRealRepo(t, realGit, repo)

	sub := filepath.Join(repo, "sub dir")
	_ = os.MkdirAll(sub, 0o755)
	_ = os.WriteFile(filepath.Join(sub, "hello world.txt"), []byte("a\nb\nc\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "img.bin"), []byte{0x00, 0x01, 0x02, 0x03, 0xff}, 0o644)
	runCmd(t, repo, nil, realGit, "add", "-A")
	runCmd(t, repo, nil, realGit, "commit", "-q", "-m", "init edge")

	runCmd(t, repo, shimEnv, hgitBin, "init")

	// Modify file with spaces & binary file
	_ = os.WriteFile(filepath.Join(sub, "hello world.txt"), []byte("a\nB-MOD\nc\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "img.bin"), []byte{0x00, 0x09, 0x08, 0x07, 0xfe}, 0o644)

	// 1. Run from subdirectory directly
	subDiff, subCode := runCmd(t, sub, shimEnv, gitShim, "diff")
	if subCode != 0 || !strings.Contains(subDiff, "=== M sub dir/hello world.txt (+1/-1) ===") ||
		!strings.Contains(subDiff, "=== M img.bin (+0/-0) === [binary]") {
		t.Fatalf("unexpected subdir diff (code=%d):\n%s", subCode, subDiff)
	}

	// 2. Run from unrelated temp dir using `-C <subdir>` and chained `-C <repo> -C "sub dir"`
	outside := t.TempDir()
	mcDiff, mcCode := runCmd(t, outside, shimEnv, gitShim, "-C", sub, "diff", "hello world.txt")
	if mcCode != 0 || !strings.Contains(mcDiff, "=== M sub dir/hello world.txt (+1/-1) ===") {
		t.Fatalf("unexpected -C diff (code=%d):\n%s", mcCode, mcDiff)
	}
	mcChained, mcChainCode := runCmd(t, outside, shimEnv, gitShim, "-C", repo, "-C", "sub dir", "status")
	if mcChainCode != 0 || !strings.Contains(mcChained, "branch:") {
		t.Fatalf("unexpected chained -C status (code=%d):\n%s", mcChainCode, mcChained)
	}

	// 3. Non-zero exit must preserve real git stderr untouched
	_, errStderr, errCode := runCmdSep(t, repo, shimEnv, gitShim, "checkout", "nonexistent-branch-xyz")
	if errCode == 0 || !strings.Contains(errStderr, "nonexistent-branch-xyz") {
		t.Fatalf("expected real stderr on non-zero exit, got code=%d stderr=%q", errCode, errStderr)
	}

	// 4. Linked git worktree (.git is a file `gitdir: ...`)!
	wtDir := filepath.Join(t.TempDir(), "linked-wt")
	if out, code := runCmd(t, repo, nil, realGit, "worktree", "add", "-q", "-b", "wt-branch", wtDir); code != 0 {
		t.Fatalf("git worktree add failed: %s", out)
	}
	if out, code := runCmd(t, wtDir, shimEnv, hgitBin, "init"); code != 0 {
		t.Fatalf("hgit init in worktree failed: %s", out)
	}
	// Real git status in worktree must NOT show .hasugit.json or .hasu-git/ as untracked!
	wtRealSt, _ := runCmd(t, wtDir, nil, realGit, "status", "--porcelain")
	if strings.TrimSpace(wtRealSt) != "" {
		t.Fatalf("worktree real git status not clean after hgit init (info/exclude failed!):\n%s", wtRealSt)
	}
	// Edit inside worktree and promote --squash!
	_ = os.WriteFile(filepath.Join(wtDir, "wt-file.txt"), []byte("hello worktree\n"), 0o644)
	if out, code := runCmd(t, wtDir, shimEnv, hgitBin, "cp", "worktree change"); code != 0 {
		t.Fatalf("worktree checkpoint failed: %s", out)
	}
	if out, code := runCmd(t, wtDir, shimEnv, hgitBin, "promote", "--squash", "-m", "feat: worktree promote"); code != 0 {
		t.Fatalf("worktree promote --squash failed (code=%d):\n%s", code, out)
	}
	wtLog, _ := runCmd(t, wtDir, nil, realGit, "log", "-1", "--oneline")
	if !strings.Contains(wtLog, "feat: worktree promote") {
		t.Fatalf("expected promoted commit on worktree branch, got:\n%s", wtLog)
	}
}

func TestNoGitInitRollbackBackupPassthroughAndCRLF(t *testing.T) {
	hgitBin, shimDir, gitShim, realGit := buildTestBinaries(t)
	shimEnv := []string{
		"PATH=" + shimDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HASUGIT_REAL_GIT=" + realGit,
	}

	// 1. Brand-new folder WITHOUT .git
	fresh := filepath.Join(t.TempDir(), "no-git-dir")
	_ = os.MkdirAll(fresh, 0o755)
	_ = os.WriteFile(filepath.Join(fresh, "notes.txt"), []byte("v1\n"), 0o644)

	if out, code := runCmd(t, fresh, shimEnv, hgitBin, "init"); code != 0 {
		t.Fatalf("hgit init without .git failed: %s", out)
	}
	if _, err := os.Stat(filepath.Join(fresh, ".git")); !os.IsNotExist(err) {
		t.Fatalf("expected no .git created in brand-new folder")
	}

	// Immediately after `hgit init` in a fresh folder, status must be clean and
	// the baseline snapshot must NOT contain any .hasu-git-init-* temp files!
	freshSt, freshStCode := runCmd(t, fresh, shimEnv, gitShim, "status")
	if freshStCode != 0 || !strings.Contains(freshSt, "clean") {
		t.Fatalf("expected clean shadow status immediately after fresh hgit init, got code=%d:\n%s", freshStCode, freshSt)
	}
	freshDiff, _ := runCmd(t, fresh, shimEnv, gitShim, "diff")
	if strings.TrimSpace(freshDiff) != "" {
		t.Fatalf("expected empty diff immediately after fresh hgit init, got:\n%s", freshDiff)
	}
	tracked, _ := runCmd(t, fresh, nil, realGit, "--git-dir="+config.ShadowGitDir(fresh), "ls-tree", "-r", "--name-only", "HEAD")
	if strings.TrimSpace(tracked) != "notes.txt" {
		t.Fatalf("expected baseline snapshot to track only notes.txt, got:\n%s", tracked)
	}

	// Re-running `hgit init` must report already initialized and preserve existing config/history
	reinitOut, reinitCode := runCmd(t, fresh, shimEnv, hgitBin, "init")
	if reinitCode != 0 || !strings.Contains(reinitOut, "already initialized") {
		t.Fatalf("expected second hgit init to report already initialized, got code=%d:\n%s", reinitCode, reinitOut)
	}

	// Edit + checkpoint + edit + rollback (must create backup ref!)
	_ = os.WriteFile(filepath.Join(fresh, "notes.txt"), []byte("v2\n"), 0o644)
	if out, code := runCmd(t, fresh, shimEnv, hgitBin, "cp", "checkpoint v2"); code != 0 {
		t.Fatalf("hgit cp failed: %s", out)
	}
	_ = os.WriteFile(filepath.Join(fresh, "notes.txt"), []byte("v3-dirty\n"), 0o644)
	rbOut, rbCode := runCmd(t, fresh, shimEnv, hgitBin, "rollback")
	if rbCode != 0 || !strings.Contains(rbOut, "refs/hasugit/backups/") {
		t.Fatalf("expected rollback with backup ref, got code=%d out=%s", rbCode, rbOut)
	}
	body, _ := os.ReadFile(filepath.Join(fresh, "notes.txt"))
	if strings.TrimSpace(string(body)) != "v2" {
		t.Fatalf("expected rollback to restore v2, got %q", string(body))
	}

	// Brand-new completely empty folder without .git also initializes cleanly!
	emptyDir := filepath.Join(t.TempDir(), "completely-empty")
	_ = os.MkdirAll(emptyDir, 0o755)
	if out, code := runCmd(t, emptyDir, shimEnv, hgitBin, "init"); code != 0 {
		t.Fatalf("hgit init in empty folder failed: %s", out)
	}

	// 2. passthrough-log mode -> byte-identical output + metrology + switching to shadow preserves metrics
	ptRepo := filepath.Join(t.TempDir(), "passthrough")
	initRealRepo(t, realGit, ptRepo)
	_ = os.WriteFile(filepath.Join(ptRepo, "f.txt"), []byte("one\n"), 0o644)
	runCmd(t, ptRepo, nil, realGit, "add", "-A")
	runCmd(t, ptRepo, nil, realGit, "commit", "-q", "-m", "init pt")

	if out, code := runCmd(t, ptRepo, shimEnv, hgitBin, "init", "--mode", "passthrough-log"); code != 0 {
		t.Fatalf("passthrough-log init failed: %s", out)
	}
	rawSt, _ := runCmd(t, ptRepo, nil, realGit, "status")
	shimSt, _ := runCmd(t, ptRepo, shimEnv, gitShim, "status")
	if rawSt != shimSt {
		t.Fatalf("expected passthrough-log byte-identical to real git:\nraw=%q\nshim=%q", rawSt, shimSt)
	}
	// Switch mode to shadow -> must auto-init .hasu-git repo AND preserve metrics!
	if out, code := runCmd(t, ptRepo, shimEnv, hgitBin, "mode", "shadow"); code != 0 {
		t.Fatalf("hgit mode shadow failed: %s", out)
	}
	events, err := metrics.LoadAll(config.ShadowGitDir(ptRepo))
	if err != nil || len(events) == 0 {
		t.Fatalf("expected metrics preserved after switching to shadow mode, len=%d err=%v", len(events), err)
	}
	if st, code := runCmd(t, ptRepo, shimEnv, gitShim, "status"); code != 0 || !strings.Contains(st, "branch:") {
		t.Fatalf("expected working shadow repo after mode switch, got code=%d out=%s", code, st)
	}

	// 3. CRLF warning collapsing on exit 0
	crlfRepo := filepath.Join(t.TempDir(), "crlf")
	initRealRepo(t, realGit, crlfRepo)
	runCmd(t, crlfRepo, nil, realGit, "config", "core.autocrlf", "true")
	runCmd(t, crlfRepo, shimEnv, hgitBin, "init", "--mode", "compress-only")
	_ = os.WriteFile(filepath.Join(crlfRepo, "a.txt"), []byte("line1\nline2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(crlfRepo, "b.txt"), []byte("line1\nline2\n"), 0o644)
	_, addStderr, addCode := runCmdSep(t, crlfRepo, shimEnv, gitShim, "add", "-A")
	if addCode != 0 {
		t.Fatalf("git add failed: %s", addStderr)
	}
	if strings.Contains(addStderr, "LF will be replaced by CRLF") {
		t.Fatalf("expected CRLF warnings collapsed on exit 0, got stderr:\n%s", addStderr)
	}
	// On platforms where core.autocrlf=true emits CRLF warnings, check summary line
	if addStderr != "" && !strings.Contains(addStderr, "[hasugit: collapsed") {
		t.Fatalf("unexpected stderr after CRLF collapse: %q", addStderr)
	}
}
