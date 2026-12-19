package shim_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/MaxDeffron/hasugit/internal/config"
	"github.com/MaxDeffron/hasugit/internal/metrics"
)

func TestDoctor(t *testing.T) {
	hgit, _, shim, git := buildTestBinaries(t)
	env := []string{"HASUGIT_REAL_GIT=" + git, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	dir, run, reject, write := safetyFixture(t, git, env)
	reject(hgit, "doctor")
	run(hgit, "init", "--mode", "compress-only")
	report := func() metrics.Diagnosis {
		t.Helper()
		out := run(hgit, "doctor", "--json")
		var d metrics.Diagnosis
		if err := json.Unmarshal([]byte(out), &d); err != nil || strings.Contains(out, "package-lock.json") || strings.Contains(out, "read_id") {
			t.Fatalf("unexpected doctor report: %s, %v", out, err)
		}
		return d
	}
	if d := report(); d.TotalCalls != 0 || len(d.Suggestions) != 1 {
		t.Fatalf("empty report: %+v", d)
	}
	path := metrics.MetricsPath(config.ShadowGitDir(dir))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("doctor should not create the metrics file")
	}

	const file = "sub/package-lock.json"
	write(file, "base\n")
	run(git, "add", file)
	run(git, "commit", "-qm", "fixture")
	run(shim, "--raw", "diff") // no output
	write("data", "change\n")
	write(file, strings.Repeat("private output\n", 100))
	if out := run(shim, "diff"); !strings.Contains(out, "git --raw diff -- "+file) {
		t.Fatalf("fixture needs a partial review, got %s", out)
	}
	run(shim, "--raw", "diff", "--", file)
	run(shim, "diff", "--", "data")
	run(shim, "--raw", "diff") // follows the compact review
	run(shim, "--raw", "diff") // follows the raw read
	run(shim, "diff", "--raw") // Git's own format
	relative := []string{"-C", "sub", "-c", "diff.relative=true", "diff"}
	if run(shim, relative...) != run(git, relative...) {
		t.Fatal("relative path fallback differs from Git")
	}
	run(shim, "--raw", "show", "HEAD")
	reject(shim, "--raw", "show", "HEAD:missing")
	run(hgit, "mode", "passthrough-log")
	run(shim, "diff")
	run(shim, "--raw", "diff")

	before, err := os.ReadFile(path)
	if err != nil || bytes.Contains(before, []byte("private output")) || bytes.Contains(before, []byte("diff.relative")) {
		t.Fatalf("unexpected metrics data: %v", err)
	}
	events, err := metrics.LoadAll(config.ShadowGitDir(dir))
	if err != nil || len(events) != 12 {
		t.Fatalf("recorded %d events, %v", len(events), err)
	}
	if events[0].ReadID != "" || events[1].Delivery != metrics.Partial || events[6].Delivery != metrics.Unchanged ||
		events[7].Delivery != metrics.Unchanged || events[9].ReadID != "" || events[10].Delivery != metrics.Unchanged {
		t.Fatalf("incorrect delivery or read labels: %+v", events)
	}
	d := report()
	e := d.Efficiency
	if d.TotalCalls != len(events) || e.CompactReviews.Count != 1 || e.PartialReviews.Count != 1 ||
		e.TargetedReads.Count != 2 || e.BroadRawRereads.Count != 1 || e.OtherRawReads.Count != 3 ||
		e.RepeatedReads.Count != 1 || e.UnlabelledCalls != 0 || e.BroadRawRereads.DeliveredTokens != events[4].CompressedTokens {
		t.Fatalf("unexpected report: %+v", d)
	}
	var s metrics.Summary
	out := run(hgit, "stats", "--json")
	if err := json.Unmarshal([]byte(out), &s); err != nil || s.Efficiency != e || s.ByCommand["diff"].Count != 10 ||
		s.SavedTokens != d.SavedTokens || s.CompressedTokens != d.DeliveredTokens || s.RawTokens != d.RawTokens {
		t.Fatalf("stats disagrees with doctor: %s, %v", out, err)
	}
	for _, command := range []string{"stats", "doctor"} {
		out := run(hgit, command)
		if !strings.Contains(out, "Broad --raw rereads") || !strings.Contains(out, "estimates") {
			t.Errorf("unexpected %s text: %s", command, out)
		}
	}
	reject(hgit, "doctor", "--reset")
	reject(hgit, "doctor", "--json", "--json")
	reject(hgit, "doctor", "arg")
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Fatal("reading metrics or rejecting options modified the log")
	}
	run(hgit, "stats", "--reset")
	if report().TotalCalls != 0 {
		t.Error("unexpected metrics after reset")
	}

	// The delivered path hint establishes that the diff was filtered,
	// even when the range syntax alone could also name a file.
	run(hgit, "mode", "compress-only")
	run(git, "branch", "pr-base", "HEAD")
	run(git, "commit", "-qam", "update")
	run(git, "branch", "pr-head", "HEAD")
	base, head := run(git, "rev-parse", "pr-base"), run(git, "rev-parse", "pr-head")
	for _, selection := range []string{"pr-base...pr-head", base + "..." + head} {
		run(shim, "diff", selection)
		run(shim, "--raw", "diff", selection)
	}
	if e := report().Efficiency; e.PartialReviews.Count != 2 || e.BroadRawRereads.Count != 2 || e.OtherRawReads.Count != 0 {
		t.Fatalf("missing matching full reads after partial range reviews: %+v", e)
	}

	// Formatting options preserve Git output but do not make a path read broad.
	run(hgit, "stats", "--reset")
	run(shim, "diff", "-U0", "pr-base...pr-head", "--", file)
	run(shim, "diff", "--stat", "pr-base...pr-head", "--", "data")
	run(shim, "--raw", "diff", "--patch", "pr-base...pr-head", "--", file)
	run(shim, "diff", "pr-base...pr-head", "--", "data")
	if e := report().Efficiency; e.TargetedReads.Count != 4 || e.OtherRawReads.Count != 0 {
		t.Fatalf("unexpected formatted path counts: %+v", e)
	}
}

func TestLinkedMetricsStayLocal(t *testing.T) {
	hgit, _, shim, git := buildTestBinaries(t)
	env := []string{"HASUGIT_REAL_GIT=" + git, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	other, runOther, _, _ := safetyFixture(t, git, env)
	runOther(hgit, "init", "--mode", "compress-only")
	runOther(shim, "status")
	otherDir := config.ShadowGitDir(other)
	log := metrics.MetricsPath(otherDir)
	before, err := os.ReadFile(log)
	if err != nil || len(before) == 0 {
		t.Fatalf("missing fixture data: %v", err)
	}
	for _, name := range []string{"file", "directory"} {
		t.Run(name, func(t *testing.T) {
			dir, run, reject, _ := safetyFixture(t, git, env)
			run(hgit, "init", "--mode", "passthrough-log")
			localDir := config.ShadowGitDir(dir)
			target, link := log, metrics.MetricsPath(localDir)
			if name == "directory" {
				if err := os.Remove(localDir); err != nil {
					t.Fatal(err)
				}
				target, link = otherDir, localDir
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skipf("cannot create symlink: %v", err)
			}
			if run(shim, "status") != run(git, "status") {
				t.Error("unavailable metrics changed Git output")
			}
			reject(hgit, "stats")
			reject(hgit, "doctor", "--json")
			reject(hgit, "stats", "--reset")
			if after, err := os.ReadFile(log); err != nil || !bytes.Equal(after, before) {
				t.Fatalf("other project log changed: %v", err)
			}
		})
	}
}
