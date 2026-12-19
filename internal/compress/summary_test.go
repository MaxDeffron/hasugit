package compress

import (
	"strings"
	"testing"

	"github.com/MaxDeffron/hasugit/internal/config"
)

func TestSummaryLocationsAndRecovery(t *testing.T) {
	cfg := config.Default()
	cfg.MaxDiffLines = 4 // one complete file
	raw := modification("one", replacement) +
		modification("two files", "@@ -10,2 +15,3 @@\n before\n+added\n after\n@@ -42 +48 @@\n-remove\n+change\n") +
		modification("three?", "@@ -9,2 +14 @@\n before\n-gone\n") +
		modification("four", replacement)
	r := ApplyWithOptions(Options{Config: cfg, Subcmd: "diff", SubArgs: []string{"--cached"}, RawStdout: raw})
	for _, want := range []string{
		"summary only for 3 files", "git --raw diff --cached -- 'two files' ':(literal)three?'",
		"  M two files (+2/-1) @+16 [2 hunks]\n",
		"  M three? (+0/-1) @-10\n",
		"  M four (+1/-1) @-1\n",
	} {
		if !strings.Contains(r.Stdout, want) {
			t.Errorf("missing %q in %s", want, r.Stdout)
		}
	}
	if !r.HasPathHints || strings.Count(r.Stdout, "git --raw") != 1 || strings.Contains(r.Stdout, "+added") {
		t.Fatal(r)
	}
}

func TestSingleSummaryLocation(t *testing.T) {
	cfg := config.Default()
	cfg.MaxDiffLines = 4
	raw := modification("first", replacement) +
		modification("last", "@@ -10,2 +14 @@\n before\n-del\n@@ -80 +83 @@\n-old\n+new\n")
	got := Apply("diff", []string{"HEAD~2..HEAD"}, raw, 0, cfg)
	want := "=== M last (+1/-2) === @-11 [2 hunks] [summary only — run 'git --raw diff HEAD~2..HEAD -- last']"
	if !strings.Contains(got, want) {
		t.Fatalf("missing %q in %s", want, got)
	}
}

func TestSummaryBoundaries(t *testing.T) {
	cfg := config.Default()
	cfg.MaxDiffLines = 4
	raw := modification("one", replacement) +
		"diff --git a/a b/b\nsimilarity index 100%\nrename from a\nrename to b\n" +
		"diff --git a/run b/run\nold mode 100644\nnew mode 100755\n"
	result := CompressDiffWithOptions(raw, cfg, DiffOptions{})
	if result.HasPathHints || strings.Contains(result.Stdout, "summary only") ||
		!strings.Contains(result.Stdout, "R a -> b") || !strings.Contains(result.Stdout, "new mode 100755") {
		t.Fatalf("metadata incorrectly marked as partial: %+v", result)
	}
	raw += modification("c", replacement) + modification("d", replacement) +
		modification("package-lock.json", replacement) +
		modification("requested", "@@ -1 +1 @@\n-old\n+explicit\n") +
		"diff --git a/image b/image\nBinary files a/image and b/image differ\n" +
		modification("g", replacement) + modification("h", replacement)
	out := CompressDiff(raw, cfg, map[string]bool{"requested": true})
	if strings.Count(out, "summary only for 2 files") != 2 ||
		!strings.Contains(out, "git --raw diff -- c d") || !strings.Contains(out, "+explicit\n") ||
		!strings.Contains(out, "omitted 1 noisy file") || !strings.Contains(out, "=== M image (+0/-0) === [binary]") ||
		strings.Index(out, "+explicit") > strings.Index(out, "  M g (") {
		t.Fatal(out)
	}
}
