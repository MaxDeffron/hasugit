package metrics

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func testRead(second int, command, delivery string, args ...string) Event {
	raw, output := "Git output line one\nGit output line two\n", "short\n"
	if delivery == Unchanged || delivery == Raw {
		output = raw
	}
	ev := MakeEvent("shadow", command, args, 0, raw, output, 1)
	ev.Timestamp = time.Unix(int64(second), 0).UTC().Format(time.RFC3339Nano)
	ev.Delivery = delivery
	ev.LabelRead("/project", append([]string{command}, args...), args, []byte(raw))
	return ev
}

func TestEfficiencyCounts(t *testing.T) {
	events := []Event{
		testRead(1, "diff", Partial, "--cached"),
		testRead(2, "diff", Raw, "--cached", "--", "some file"),
		testRead(3, "diff", Unchanged, "--cached", "--", "other"),
		testRead(4, "diff", Raw, "--cached"),
		testRead(5, "diff", Raw, "--cached"),
		testRead(6, "show", Raw, "HEAD"),
		testRead(7, "status", Compact),
		testRead(8, "status", Compact),
		testRead(9, "log", Unchanged, "--oneline"),
		testRead(10, "log", Unchanged, "--oneline"),
		// Older records have no delivery information. Use their real
		// token deltas even if their saved_tokens field is missing.
		{Mode: "shadow", Subcommand: "diff", RawTokens: 5, CompressedTokens: 8},
	}
	s := Summarize(events)
	e := s.Efficiency
	raw, short := events[0].RawTokens, events[0].CompressedTokens
	if e.CompactReviews != (ReadStats{1, short}) || e.PartialReviews != e.CompactReviews ||
		e.TargetedReads != (ReadStats{2, 2 * raw}) || e.BroadRawRereads != (ReadStats{1, raw}) ||
		e.OtherRawReads != (ReadStats{2, 2 * raw}) || e.RepeatedReads != (ReadStats{3, 2*raw + short}) ||
		e.UnlabelledCalls != 1 || e.NegativeSavingsCalls != 1 || e.ExtraTokens != 3 {
		t.Fatalf("bad totals: %+v", e)
	}
	if s.TotalCalls != len(events) || s.SavedTokens != 3*(raw-short)-3 {
		t.Fatalf("read counts changed the aggregate: %+v", s)
	}
	d := Diagnose(s)
	if len(d.Suggestions) != 3 || !strings.Contains(d.String(), "estimated tokens") || strings.Contains(d.String(), "some file") {
		t.Fatalf("unexpected diagnosis: %s", d)
	}
}

func TestReadIdentityAndScope(t *testing.T) {
	for _, tt := range []struct {
		args  []string
		scope string
	}{
		{nil, "broad"},
		{[]string{"--cached", "-M", "HEAD~2"}, "broad"},
		{[]string{"HEAD^..HEAD"}, "broad"},
		{[]string{"topic", "--"}, "broad"},
		{[]string{"--", "--raw", "a b"}, "paths"},
		{[]string{"topic", "--", "fixture"}, "paths"},
		{[]string{"--cached", "--stat", "--", "a"}, "paths"},
		{[]string{"--patch", "HEAD", "--", "b"}, "paths"},
		{[]string{"-U0", "--", "b"}, "paths"},
		{[]string{"--unified=20", "--", "b"}, "paths"},
		{[]string{"--raw", "--", "a"}, "paths"},
		{[]string{"-S", "--", "a"}, ""},
		{[]string{"file..txt"}, ""},
		{[]string{"--output", "--", "file"}, ""},
		{[]string{"--raw"}, ""},
	} {
		if got := reviewScope(tt.args); got != tt.scope {
			t.Errorf("%q: scope %q, want %q", tt.args, got, tt.scope)
		}
	}

	long := strings.Repeat("x", maxArgsLen+1)
	for _, pair := range [][2]Event{
		{testRead(1, "diff", Raw, "--", "a b"), testRead(2, "diff", Raw, "--", "a", "b")},
		{testRead(1, "diff", Raw, long+"X"), testRead(2, "diff", Raw, long+"Y")},
	} {
		if pair[0].Args != pair[1].Args || pair[0].ReadID == pair[1].ReadID {
			t.Fatalf("argument boundaries or truncated tail lost: %+v", pair)
		}
	}
	ev := testRead(1, "diff", Compact)
	for _, change := range []struct {
		dir, output string
		argv        []string
	}{
		{"/other", "Git output line one\nGit output line two\n", []string{"diff"}},
		{"/project", "Git output line one\nGit output line two\n", []string{"-c", "private=value", "diff"}},
		{"/project", "Git output line one\nGit output line six\n", []string{"diff"}},
	} {
		other := ev
		other.LabelRead(change.dir, change.argv, nil, []byte(change.output))
		data, err := json.Marshal(other)
		if err != nil || other.ReadID == ev.ReadID || strings.Contains(string(data), change.dir) ||
			strings.Contains(string(data), "private") || strings.Contains(string(data), "Git output") {
			t.Fatalf("read identity or privacy failure: %s, %v", data, err)
		}
	}
}

func TestReadMatchingBounds(t *testing.T) {
	compact := testRead(1, "diff", Compact)
	raw := testRead(2, "diff", Raw)
	failed := compact
	failed.ExitCode = 1
	otherMode := raw
	otherMode.Mode = "compress-only"
	overlap := raw
	overlap.DurationMs = 1500
	legacy := compact
	legacy.Delivery, legacy.ReadID = "", ""
	invalid := raw
	invalid.Timestamp = "invalid"
	for _, events := range [][]Event{
		{failed, raw}, {compact, otherMode}, {compact, overlap}, {legacy, raw}, {compact, invalid},
		{raw, raw}, {compact, testRead(0, "diff", Raw)}, {compact, testRead(302, "diff", Raw)},
		{compact, testRead(2, "diff", Raw, "--cached")}, {compact, testRead(2, "show", Raw)},
		{testRead(1, "diff", Unchanged), raw},
		{testRead(1, "diff", Compact, "file"), testRead(2, "diff", Raw, "file")},
		{testRead(1, "diff", Compact, "file...txt"), testRead(2, "diff", Raw, "file...txt")},
		{testRead(1, "diff", Partial, "base...head"), testRead(2, "diff", Raw, "other...head")},
	} {
		e := Summarize(events).Efficiency
		if e.BroadRawRereads.Count != 0 || e.RepeatedReads.Count != 0 {
			t.Errorf("false match for %+v: %+v", events, e)
		}
	}
	events := []Event{compact}
	for i := 1; i < windowCalls; i++ {
		events = append(events, testRead(i+1, "status", Unchanged))
	}
	last := testRead(301, "diff", Raw)
	if Summarize(append(events, last)).Efficiency.BroadRawRereads.Count != 1 {
		t.Error("missing match at the inclusive window limit")
	}
	events = append(events, testRead(10, "log", Unchanged), last)
	if Summarize(events).Efficiency.BroadRawRereads.Count != 0 {
		t.Error("match outside the call window")
	}
}
