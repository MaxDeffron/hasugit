package compress

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/MaxDeffron/hasugit/internal/config"
)

// writeSummaries lists consecutive files after the global limit. Stop at
// exceptions so a requested file, a mode change or a binary keeps its place.
func writeSummaries(out *strings.Builder, files []diffFile, cfg config.Config, opts DiffOptions, first bool) int {
	n := 1
	for n < len(files) {
		f := files[n]
		if len(f.hunks) == 0 || f.isBinary || f.explicit(opts) || matchesIgnore(f.path, cfg.IgnorePatterns) {
			break
		}
		n++
	}
	if n == 1 {
		f := files[0]
		fmt.Fprintf(out, "=== %s ===%s%s [summary only", formatFileChange(f), f.metadata(), f.locations())
		if first {
			fmt.Fprintf(out, " — run '%s -- %s'", opts.Hint, f.pathsForHint())
		}
		out.WriteString("]\n")
		return 1
	}

	fmt.Fprintf(out, "[hasugit: summary only for %d files", n)
	if first {
		fmt.Fprintf(out, " — read selected paths together, e.g. '%s -- %s %s'",
			opts.Hint, files[0].pathsForHint(), files[1].pathsForHint())
	}
	out.WriteString("]\n")
	for _, f := range files[:n] {
		fmt.Fprintf(out, "  %s%s%s\n", formatFileChange(f), f.metadata(), f.locations())
	}
	return n
}

func (f diffFile) locations() string {
	s := ""
	if len(f.hunks) > 0 && f.status != "A" && f.status != "D" {
		s = firstEdit(f.hunks[0])
	}
	if len(f.hunks) > 1 {
		s += fmt.Sprintf(" [%d hunks]", len(f.hunks))
	}
	return s
}

// The first changed line may be a deletion (old file) or an insertion (new
// file). Git's hunk start also includes unchanged leading context.
func firstEdit(h diffHunk) string {
	old, _, next, _, _, ok := parseHunkHeader(h.header)
	if !ok {
		return ""
	}
	for _, line := range h.lines {
		if line == "" {
			return ""
		}
		switch line[0] {
		case ' ':
			old++
			next++
		case '-':
			return " @-" + strconv.Itoa(old)
		case '+':
			return " @+" + strconv.Itoa(next)
		default:
			return ""
		}
	}
	return ""
}
