package metrics

import (
	"strings"
	"sync"
	"testing"
)

func TestRecordConcurrentAndSummarize(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ev := MakeEvent("shadow", "diff", []string{"--stat", strings.Repeat("a", 250)}, 0, "raw output line\nraw line 2\n", "short\n", 5)
			if err := Record(dir, ev); err != nil {
				t.Errorf("Record failed: %v", err)
			}
		}()
	}
	wg.Wait()

	events, err := LoadAll(dir)
	if err != nil {
		t.Fatalf("LoadAll failed: %v", err)
	}
	if len(events) != 12 {
		t.Fatalf("expected 12 events, got %d", len(events))
	}
	if len([]rune(events[0].Args)) > maxArgsLen+2 {
		t.Fatalf("expected long args truncated, got len=%d", len(events[0].Args))
	}

	sum := Summarize(events)
	if sum.TotalCalls != 12 || sum.SavedBytes <= 0 || sum.SavedTokens <= 0 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if !strings.Contains(FormatTable(sum), "HasuGit local metrology") {
		t.Fatalf("unexpected table header")
	}

	if err := Reset(dir); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	after, _ := LoadAll(dir)
	if len(after) != 0 {
		t.Fatalf("expected 0 events after Reset, got %d", len(after))
	}
}
