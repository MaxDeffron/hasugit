package compress

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/MaxDeffron/hasugit/internal/config"
)

const replacement = "@@ -1 +1 @@\n-old\n+new\n"

func modification(path, body string) string {
	return fmt.Sprintf("diff --git a/%[1]s b/%[1]s\nindex 111..222 100644\n--- a/%[1]s\n+++ b/%[1]s\n%[2]s", path, body)
}

func TestRepeatedEditsKeepOrderAndExceptions(t *testing.T) {
	cfg := config.Default()
	var raw strings.Builder
	for i := 0; i < 7; i++ {
		// Only the omitted context differs within each group.
		body := fmt.Sprintf("@@ -1,4 +1,4 @@ section\n title %d\n before\n-old\n+new\n after\n", i)
		if i == 3 {
			body = strings.Replace(body, "+new", "+exception", 1)
		}
		raw.WriteString(modification(fmt.Sprintf("item-%d", i), body))
	}
	result := CompressDiffWithOptions(raw.String(), cfg, DiffOptions{})
	group := "=== 3 modified files (+1/-1 each) [identical compact hunks] ===\n"
	body := "@@ -2,3 +2,3 @@ section\n before\n-old\n+new\n after\n"
	want := group + "  item-0, item-1, item-2\n" + body +
		"=== M item-3 (+1/-1) ===\n" + strings.Replace(body, "+new", "+exception", 1) +
		group + "  item-4, item-5, item-6\n" + body
	if result.Stdout != want || result.HasPathHints {
		t.Fatalf("unexpected review:\n%s", result.Stdout)
	}
	cfg.ContextLines = math.MaxInt
	expanded := CompressDiff(raw.String(), cfg, nil)
	if strings.Contains(expanded, "identical") || strings.Count(expanded, " title ") != 7 || !strings.Contains(expanded, "+exception") {
		t.Fatalf("oversized context dropped changes:\n%s", expanded)
	}
	cfg = config.Default()
	cfg.GroupRepeatedEdits = false
	if got := CompressDiff(raw.String(), cfg, nil); strings.Count(got, "=== M ") != 7 {
		t.Fatalf("grouping opt-out failed:\n%s", got)
	}
}

func TestRepeatedEditsCompareCompleteHunks(t *testing.T) {
	for _, tc := range []struct{ name, body, different string }{
		{"coordinates", replacement, "@@ -2 +2 @@\n-old\n+new\n"},
		{"function", replacement, "@@ -1 +1 @@ other\n-old\n+new\n"},
		{"indentation", replacement, "@@ -1 +1 @@\n-old\n+ new\n"},
		{"line ending", replacement, "@@ -1 +1 @@\n-old\n+new\r\n"},
		{"context", "@@ -1,2 +1,2 @@\n-old\n+new\n context\n", "@@ -1,2 +1,2 @@\n-old\n+new\n other\n"},
		{"later edit", replacement + "@@ -9 +9 @@\n-x\n+y\n", replacement + "@@ -9 +9 @@\n-x\n+z\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := modification("a", tc.body) + modification("b", tc.body) + modification("c", tc.different)
			got := CompressDiff(raw, config.Default(), nil)
			if strings.Count(got, "=== M ") != 3 || !strings.HasSuffix(got, tc.different) {
				t.Fatalf("lost differing hunk:\n%q", got)
			}
		})
	}
}

func TestRepeatedEditsRequireOrdinaryModifications(t *testing.T) {
	cfg := config.Default()
	raw := modification("a", replacement) + modification("b", replacement) + modification("c", replacement)
	for _, tc := range []struct{ old, new string }{
		{"100644", "120000"}, {"100644", "160000"}, {"100644", "100755\nold mode 100644\nnew mode 100755"},
		{"100644", "100644\nnew file mode 100644"}, {"100644", "100644\ndeleted file mode 100644"},
		{"100644", "100644\nrename from old"}, {"100644", "100644\ncopy from old"},
		{"100644", "100644\nBinary files a and b differ"}, {"index 111..222 100644\n", ""},
		{"@@ -1 +1 @@", "@@ -1,2 +1 @@"}, {"@@ -1 +1 @@", "@@ invalid @@"},
		{"+new\n", "+new\n\\ No newline at end of file\n"},
	} {
		if got := CompressDiff(strings.ReplaceAll(raw, tc.old, tc.new), cfg, nil); strings.Contains(got, "identical") {
			t.Errorf("grouped %q:\n%s", tc.new, got)
		}
	}
	middle := modification("b", replacement)
	for _, path := range []string{"package-lock.json", "requested/file"} {
		input := strings.Replace(raw, middle, modification(path, replacement), 1) + modification("d", replacement)
		got := CompressDiff(input, cfg, map[string]bool{"requested": true})
		if strings.Contains(got, "identical") || !strings.Contains(got, path) {
			t.Errorf("group crossed %q:\n%s", path, got)
		}
	}
}

func TestRepeatedEditsRespectBudgets(t *testing.T) {
	cfg := config.Default()
	raw := modification("a", replacement) + modification("b", replacement) + modification("c", replacement)
	tail := modification(strings.Repeat("x", 95), replacement)
	cfg.MaxFileLines, cfg.MaxDiffLines = 3, 5
	exact := CompressDiffWithOptions(raw, cfg, DiffOptions{})
	if exact.HasPathHints || strings.Count(exact.Stdout, "\n") != 5 || !strings.HasSuffix(exact.Stdout, replacement) {
		t.Fatal(exact)
	}
	got := CompressDiffWithOptions(raw+tail, cfg, DiffOptions{})
	if !got.HasPathHints || !strings.HasPrefix(got.Stdout, exact.Stdout+"=== M ") || !strings.Contains(got.Stdout, "summary only") {
		t.Fatalf("path wrapping was not charged to the budget:\n%s", got.Stdout)
	}
	for _, limits := range [][2]int{{3, 4}, {2, 0}} {
		cfg.MaxFileLines, cfg.MaxDiffLines = limits[0], limits[1]
		got := CompressDiffWithOptions(raw, cfg, DiffOptions{})
		if !got.HasPathHints || strings.Contains(got.Stdout, "identical") || !strings.Contains(got.Stdout, "git --raw diff -- ") {
			t.Fatalf("partial group at limits %v:\n%s", limits, got.Stdout)
		}
	}
	cfg.MaxFileLines, cfg.MaxDiffLines = 0, 0
	if got := CompressDiff(raw+tail, cfg, nil); !strings.Contains(got, "4 modified files") || strings.Count(got, "\n") != 6 {
		t.Fatalf("unexpected unlimited output:\n%s", got)
	}
}

func TestRepeatedEditPathQuoting(t *testing.T) {
	raw := modification("one,two", replacement) + modification("two files", replacement) + modification("last", replacement)
	if got := CompressDiff(raw, config.Default(), nil); !strings.Contains(got, "  \"one,two\", \"two files\", last\n") {
		t.Fatal(got)
	}
	for _, name := range []string{"name\\n+fake", "name\\342\\200\\250+fake", "name\\377"} {
		input := raw + fmt.Sprintf("diff --git \"a/%s\" \"b/%s\"\nindex 111..222 100644\n", name, name) + replacement
		if got := CompressDiff(input, config.Default(), nil); got != input {
			t.Fatalf("decoded an unprintable filename:\n%s", got)
		}
	}
}
