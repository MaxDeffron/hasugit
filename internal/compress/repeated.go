package compress

import (
	"slices"
	"strconv"
	"strings"

	"github.com/MaxDeffron/hasugit/internal/config"
)

// repeatedEdits looks only at consecutive files. A different edit ends the
// run, so its path and body stay in Git order. Compare the complete compact
// hunks before applying either budget, never just the visible prefix.
func repeatedEdits(files []diffFile, body []string, cfg config.Config, opts DiffOptions, used int) (int, []string) {
	const minGroup = 3
	const rowWidth = 100
	if len(files) < minGroup || len(body) == 0 || (cfg.MaxFileLines > 0 && len(body) > cfg.MaxFileLines) {
		return 0, nil
	}
	// Reserve the header and the entire shared body before adding paths.
	maxRows := cfg.MaxDiffLines - used - 1 - len(body)
	if cfg.MaxDiffLines > 0 && maxRows < 1 {
		return 0, nil
	}
	first := files[0]
	var rows []string
	count := 0
	for i, f := range files {
		if f.regularMode != first.regularMode || f.added != first.added || f.deleted != first.deleted || !f.groupable() {
			break
		}
		// The caller already checked the first file.
		if i > 0 && (f.explicit(opts) || matchesIgnore(f.path, cfg.IgnorePatterns) ||
			!slices.Equal(body, f.compactLines(cfg.ContextLines))) {
			break
		}
		name := groupPath(f.path)
		last := len(rows) - 1
		if last < 0 || len(rows[last])+2+len(name) > rowWidth {
			if cfg.MaxDiffLines > 0 && len(rows) == maxRows {
				break
			}
			rows = append(rows, "  "+name)
		} else {
			rows[last] += ", " + name
		}
		count++
	}
	if count < minGroup {
		return 0, nil
	}
	return count, rows
}

func groupPath(name string) string {
	if strings.ContainsAny(name, " ,\"\\") {
		return strconv.Quote(name)
	}
	return name
}

// Only ordinary text modifications may share a header. Leave incomplete
// hunks, special file types and no-newline markers on the per-file path.
func (f diffFile) groupable() bool {
	if f.status != "M" || f.path == "" || f.oldPath != f.path || f.isBinary ||
		f.regularMode == "" || len(f.modes) != 0 || f.added+f.deleted == 0 {
		return false
	}
	for _, h := range f.hunks {
		oldStart, oldCount, newStart, newCount, _, ok := parseHunkHeader(h.header)
		if !ok || oldStart < 0 || newStart < 0 || (oldStart == 0 && oldCount > 0) || (newStart == 0 && newCount > 0) {
			return false
		}
		for _, line := range h.lines {
			if line == "" {
				return false
			}
			switch line[0] {
			case ' ':
				oldCount--
				newCount--
			case '-':
				oldCount--
			case '+':
				newCount--
			default:
				return false
			}
		}
		if oldCount != 0 || newCount != 0 {
			return false
		}
	}
	return true
}
