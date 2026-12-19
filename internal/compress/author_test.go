package compress

import (
	"strings"
	"testing"

	"github.com/MaxDeffron/hasugit/internal/config"
)

func TestCompactAuthor(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"  Zoë  李 <zoe@example.test>", "[Zoë  李]"},
		{"dependabot[bot] <bot@example.test>", "[dependabot[bot]]"},
		{"@alice <alice@example.test>", "[@alice]"},
		{"Alice", "[Alice]"},
		{"Alice <malformed", "[Alice]"},
		{"", ""},
		{"<anonymous@example.test>", ""},
		{"alice@example.test", ""},
		{"alice@example.test <alice@example.test>", ""},
		{"Alice alice@example.test <other@example.test>", ""},
		{"A\tB\u2028C", `["A\tB\u2028C"]`},
		{"A\xffB", `["A\xffB"]`},
	} {
		if got := compactAuthor("Author: " + tc.value); got != tc.want {
			t.Errorf("author %q: got %q, want %q", tc.value, got, tc.want)
		}
	}
}

func TestCompactAuthorsInLogAndShow(t *testing.T) {
	first := `commit 1234567890abcdef (HEAD -> main)
Merge: abcdef0 9876543
Author: Ana María <ana@example.test>
Date:   Sun Nov 29 12:00:00 2026 +0500

    Refresh settings

    Author: message text
`
	next := "commit fedcba0987654321\nAuthor: robot[bot] <robot@example.test>\n\n    Rebuild\n"
	last := "commit 765432109abcdef0\n\n    No author\n"
	cfg := config.Default()
	cfg.MaxLogEntries = 1
	log := strings.ReplaceAll(first+"\n"+next+"\n"+last, "\n", "\r\n")
	want := "1234567 2026-11-29 (HEAD -> main) (Merge: abcdef0 9876543) [Ana María] Refresh settings\n" +
		"fedcba0 [robot[bot]] Rebuild\n7654321 No author\n"
	if got := Apply("log", []string{"-3"}, log, 0, cfg); got != want {
		t.Fatalf("compact log = %q, want %q", got, want)
	}

	patch := "diff --git a/x b/x\nindex 1234567..89abcde 100644\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+new\n"
	want = "commit 1234567 (2026-11-29) (HEAD -> main) (Merge: abcdef0 9876543) [Ana María] Refresh settings | Author: message text\n" +
		"=== M x (+1/-1) ===\n@@ -1 +1 @@\n-old\n+new\n"
	if got := Apply("show", []string{"HEAD"}, first+"\n"+patch, 0, cfg); got != want {
		t.Fatalf("compact show = %q, want %q", got, want)
	}
	if got := Apply("show", []string{"HEAD"}, next, 0, cfg); got != "commit fedcba0 [robot[bot]] Rebuild\n" {
		t.Fatalf("commit without a patch = %q", got)
	}
}

func TestAuthorFormatsPassThrough(t *testing.T) {
	raw := "commit 1234567890abcdef\nAuthor: Ada <ada@example.test>\n\n    Fix\n"
	for _, args := range [][]string{
		{"log", "--format=%an <%ae>"}, {"log", "--pretty=fuller"}, {"log", "--oneline"},
		{"show", "--format=full", "HEAD"}, {"show", "--patch", "HEAD"}, {"show", "HEAD:commit.txt"},
	} {
		if got := Apply(args[0], args[1:], raw, 0, config.Default()); got != raw {
			t.Errorf("%v changed explicit Git output to %q", args, got)
		}
	}
}
