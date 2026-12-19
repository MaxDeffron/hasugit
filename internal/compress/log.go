package compress

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type logEntry struct {
	hash       string
	refs       string
	date       string
	merge      string
	authorLine string
	subject    string
}

// CompressLog turns default multi-line `git log` output into compact 1-line
// entries (preserving refs/tags on every commit) and caps unconstrained logs
// to maxEntries.
func CompressLog(raw string, maxEntries int, hasExplicitLimit bool) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var entries []logEntry
	var cur *logEntry
	inBody := false

	flush := func() {
		if cur != nil {
			entries = append(entries, *cur)
			cur = nil
		}
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "commit ") {
			flush()
			rest := strings.TrimSpace(strings.TrimPrefix(line, "commit "))
			hash := rest
			refs := ""
			if idx := strings.IndexByte(rest, ' '); idx > 0 {
				hash = rest[:idx]
				refs = strings.TrimSpace(rest[idx+1:])
			}
			if len(hash) > 7 {
				hash = hash[:7]
			}
			cur = &logEntry{hash: hash, refs: refs}
			inBody = false
			continue
		}
		if cur == nil {
			continue
		}
		if !inBody {
			if strings.HasPrefix(line, "Merge:") {
				cur.merge = line
				continue
			}
			if strings.HasPrefix(line, "Author:") {
				cur.authorLine = line
				continue
			}
			if strings.HasPrefix(line, "Date:") {
				cur.date = compactDate(strings.TrimSpace(strings.TrimPrefix(line, "Date:")))
				continue
			}
			if strings.TrimSpace(line) == "" {
				inBody = true
				continue
			}
		} else {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && cur.subject == "" {
				cur.subject = trimmed
			}
		}
	}
	flush()

	if len(entries) == 0 {
		return raw
	}

	limit := len(entries)
	truncated := 0
	if !hasExplicitLimit && maxEntries > 0 && limit > maxEntries {
		truncated = limit - maxEntries
		limit = maxEntries
	}

	var b strings.Builder
	for i := 0; i < limit; i++ {
		e := entries[i]
		parts := []string{e.hash}
		if e.date != "" {
			parts = append(parts, e.date)
		}
		if e.refs != "" {
			parts = append(parts, e.refs)
		}
		if e.merge != "" {
			parts = append(parts, "("+e.merge+")")
		}
		if author := compactAuthor(e.authorLine); author != "" {
			parts = append(parts, author)
		}
		if e.subject != "" {
			parts = append(parts, e.subject)
		}
		b.WriteString(strings.Join(parts, " "))
		b.WriteByte('\n')
	}
	if truncated > 0 {
		fmt.Fprintf(&b, "[hasugit: showing %d of %d commits — pass -n <count> for more]\n", limit, len(entries))
	}
	return b.String()
}

// compactAuthor keeps Git's display name. Some commits also use an email
// address as the name, so dropping the angle-bracketed address alone is
// insufficient. Leave handles such as @alice intact.
func compactAuthor(line string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(line, "Author:"), "<")
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if strings.Contains(name, "@") {
		for _, word := range strings.Fields(name) {
			if strings.Contains(strings.TrimPrefix(word, "@"), "@") {
				return ""
			}
		}
	}
	if !printableText(name) {
		name = strconv.Quote(name)
	}
	return "[" + name + "]"
}

func compactDate(raw string) string {
	layouts := []string{
		"Mon Jan 2 15:04:05 2006 -0700",
		"Mon Jan _2 15:04:05 2006 -0700",
		time.RFC3339,
		"2006-01-02 15:04:05 -0700",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Format("2006-01-02")
		}
	}
	if len(raw) >= 10 {
		return raw[:10]
	}
	return raw
}
