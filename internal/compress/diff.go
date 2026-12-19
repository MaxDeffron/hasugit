package compress

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/MaxDeffron/hasugit/internal/config"
)

// DiffOptions configures diff/show compression behavior.
type DiffOptions struct {
	Hint          string
	ExplicitPaths map[string]bool
}

type diffFile struct {
	path        string
	oldPath     string
	status      string // M, A, D, R, C
	isBinary    bool
	regularMode string // unchanged file mode from the index line, when known
	added       int
	deleted     int
	modes       []string
	hunks       []diffHunk
}

type diffHunk struct {
	header string
	lines  []string
}

// With diff.suppressBlankEmpty Git emits empty context lines without
// their leading space. Count them as context while preserving the bytes.
func hunkLineKind(line string) byte {
	if line == "" || line == "\r" {
		return ' '
	}
	return line[0]
}

// CompressShow compresses `git show` output using compact defaults.
func CompressShow(raw string, cfg config.Config, explicitPaths map[string]bool) string {
	return CompressShowWithOptions(raw, cfg, DiffOptions{
		ExplicitPaths: explicitPaths,
	}).Stdout
}

// CompressShowWithOptions compresses `git show` output (commit header + diff).
func CompressShowWithOptions(raw string, cfg config.Config, opts DiffOptions) Result {
	if cfg.DiffFormat == config.DiffUnified || !strings.HasPrefix(raw, "commit ") || strings.Contains(raw, "\ncommit ") || unusualDiff(raw) {
		return Result{Stdout: raw}
	}
	idx := strings.Index(raw, "\ndiff --git ")
	if idx == -1 {
		return Result{Stdout: compressCommitHeader(raw) + "\n"}
	}
	if opts.Hint == "" {
		opts.Hint = "git --raw show"
	}
	headerPart := raw[:idx]
	diffRes := CompressDiffWithOptions(raw[idx+1:], cfg, opts)
	compactHeader := compressCommitHeader(headerPart)
	if compactHeader == "" {
		return diffRes
	}
	diffRes.Stdout = compactHeader + "\n" + diffRes.Stdout
	return diffRes
}

func compressCommitHeader(header string) string {
	lines := strings.Split(strings.ReplaceAll(header, "\r\n", "\n"), "\n")
	var hash, refs, dateStr, merge, author string
	var msgLines []string
	inMsg := false
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "commit "):
			rest := strings.TrimSpace(strings.TrimPrefix(line, "commit "))
			h := rest
			if sp := strings.IndexByte(rest, ' '); sp > 0 {
				h = rest[:sp]
				refs = strings.TrimSpace(rest[sp+1:])
			}
			if len(h) > 7 {
				h = h[:7]
			}
			hash = h
		case strings.HasPrefix(line, "Merge:"):
			merge = line
		case !inMsg && strings.HasPrefix(line, "Author:"):
			author = compactAuthor(line)
		case strings.HasPrefix(line, "Date:"):
			dateStr = compactDate(strings.TrimSpace(strings.TrimPrefix(line, "Date:")))
		case line == "":
			if hash != "" {
				inMsg = true
			}
		default:
			if inMsg {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" {
					msgLines = append(msgLines, trimmed)
				}
			}
		}
	}
	if hash == "" {
		return header
	}
	subject := strings.Join(msgLines, " | ")
	parts := []string{"commit", hash}
	if dateStr != "" {
		parts = append(parts, "("+dateStr+")")
	}
	if refs != "" {
		parts = append(parts, refs)
	}
	if merge != "" {
		parts = append(parts, "("+merge+")")
	}
	if author != "" {
		parts = append(parts, author)
	}
	if subject != "" {
		parts = append(parts, subject)
	}
	return strings.Join(parts, " ")
}

// CompressDiff compresses unified git diff output using compact/configured defaults.
func CompressDiff(raw string, cfg config.Config, explicitPaths map[string]bool) string {
	return CompressDiffWithOptions(raw, cfg, DiffOptions{
		ExplicitPaths: explicitPaths,
	}).Stdout
}

func unusualDiff(raw string) bool {
	// A cached diff may interleave ordinary hunks with unresolved paths.
	// These notices are outside the hunks and would be lost as context.
	for _, prefix := range []string{"diff --cc ", "diff --combined ", "* Unmerged path ", "Submodule ", "GIT binary patch"} {
		if strings.HasPrefix(raw, prefix) || strings.Contains(raw, "\n"+prefix) {
			return true
		}
	}
	return false
}

// CompressDiffWithOptions renders only ordinary compact review output.
// Unified output never passes through the parser or file/line budgets.
func CompressDiffWithOptions(raw string, cfg config.Config, opts DiffOptions) Result {
	if cfg.DiffFormat == config.DiffUnified || !strings.HasPrefix(raw, "diff --git ") || unusualDiff(raw) {
		return Result{Stdout: raw}
	}
	if opts.Hint == "" {
		opts.Hint = "git --raw diff"
	}
	// A CR immediately before LF in a hunk can be part of the edit.
	files := parseUnifiedDiff(raw)
	for _, f := range files {
		// Keep Git's escaping when decoding a path would insert a control
		// character into a header, a path list or a recovery command.
		if !printableText(f.path) || (f.oldPath != f.path && !printableText(f.oldPath)) {
			return Result{Stdout: raw}
		}
	}
	return renderCompactDiff(files, cfg, opts)
}

func renderCompactDiff(files []diffFile, cfg config.Config, opts DiffOptions) Result {
	var out strings.Builder
	var omittedNoisy, omittedPaths []string
	totalLinesWritten := 0
	budgetHit := false
	hasTruncation := false
	summaries := 0

	for i := 0; i < len(files); i++ {
		f := files[i]
		isExplicit := f.explicit(opts)
		change := formatFileChange(f)
		metadata := f.metadata()

		if !isExplicit && matchesIgnore(f.path, cfg.IgnorePatterns) {
			omittedPaths = append(omittedPaths, f.pathsForHint())
			omittedNoisy = append(omittedNoisy, strings.TrimPrefix(change, "M ")+metadata)
			continue
		}

		header := "=== " + change + " ===" + metadata
		// Mode-only edits, empty files and pure renames have no hidden
		// hunks, even after the review budget has been exhausted.
		if f.isBinary || len(f.hunks) == 0 {
			out.WriteString(header + "\n")
			totalLinesWritten++
			continue
		}

		if !isExplicit && (budgetHit || (cfg.MaxDiffLines > 0 && totalLinesWritten >= cfg.MaxDiffLines)) {
			budgetHit = true
			count := writeSummaries(&out, files[i:], cfg, opts, summaries == 0)
			summaries += count
			i += count - 1
			continue
		}

		fileLines := f.compactLines(cfg.ContextLines)
		if cfg.GroupRepeatedEdits && !isExplicit {
			if count, rows := repeatedEdits(files[i:], fileLines, cfg, opts, totalLinesWritten); count > 0 {
				fmt.Fprintf(&out, "=== %d modified files (+%d/-%d each) [identical compact hunks] ===\n", count, f.added, f.deleted)
				for _, row := range rows {
					out.WriteString(row + "\n")
				}
				for _, line := range fileLines {
					out.WriteString(line + "\n")
				}
				totalLinesWritten += 1 + len(rows) + len(fileLines)
				i += count - 1
				continue
			}
		}

		out.WriteString(header + "\n")
		totalLinesWritten++

		limit := len(fileLines)
		if !isExplicit {
			if cfg.MaxFileLines > 0 && limit > cfg.MaxFileLines {
				limit = cfg.MaxFileLines
			}
			if cfg.MaxDiffLines > 0 {
				remainingGlobal := cfg.MaxDiffLines - totalLinesWritten
				if remainingGlobal < 0 {
					remainingGlobal = 0
				}
				if limit > remainingGlobal {
					limit = remainingGlobal
					budgetHit = true
				}
			}
		}

		for i := 0; i < limit; i++ {
			out.WriteString(fileLines[i] + "\n")
			totalLinesWritten++
		}
		if limit < len(fileLines) {
			hasTruncation = true
			truncated := len(fileLines) - limit
			fmt.Fprintf(&out, "[... +%d lines truncated in %s — run '%s -- %s']\n",
				truncated, f.path, opts.Hint, f.pathsForHint())
			totalLinesWritten++
		}
	}

	if len(omittedNoisy) > 0 {
		fmt.Fprintf(&out, "[hasugit: omitted %d noisy file(s): %s — run '%s -- %s' to inspect]\n",
			len(omittedNoisy), strings.Join(omittedNoisy, ", "), opts.Hint, strings.Join(omittedPaths, " "))
	}

	return Result{Stdout: out.String(), HasPathHints: hasTruncation || summaries > 0 || len(omittedPaths) > 0}
}

func (f diffFile) metadata() string {
	var s string
	if len(f.modes) > 0 {
		s = " [" + strings.Join(f.modes, ", ") + "]"
	}
	if f.isBinary {
		s += " [binary]"
	}
	return s
}

func (f diffFile) explicit(opts DiffOptions) bool {
	return matchesExplicitPath(f.path, opts.ExplicitPaths) ||
		(f.oldPath != f.path && matchesExplicitPath(f.oldPath, opts.ExplicitPaths))
}

func (f diffFile) compactLines(context int) []string {
	var lines []string
	for _, h := range f.hunks {
		for _, sh := range tightenHunkValid(h, context) {
			lines = append(lines, sh.header)
			lines = append(lines, sh.lines...)
		}
	}
	return lines
}

func (f diffFile) pathsForHint() string {
	// Selecting only the destination makes Git show a whole-file addition.
	if (f.status == "R" || f.status == "C") && f.oldPath != "" {
		return quotePathForHint(f.oldPath) + " " + quotePathForHint(f.path)
	}
	return quotePathForHint(f.path)
}

func quotePathForHint(p string) string {
	if strings.ContainsAny(p, ":*?[") {
		p = ":(literal)" + p
	}
	return quoteForHint(p)
}

func quoteForHint(p string) string {
	// A leading tilde can expand to a home directory in the shell.
	needsQuote := strings.HasPrefix(p, "~")
	for _, c := range p {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._/@+-~^", c)) {
			needsQuote = true
			break
		}
	}
	if needsQuote {
		return "'" + strings.ReplaceAll(p, "'", "'\\''") + "'"
	}
	return p
}

func formatFileChange(f diffFile) string {
	switch f.status {
	case "A":
		return fmt.Sprintf("A %s (+%d)", f.path, f.added)
	case "D":
		return fmt.Sprintf("D %s (-%d)", f.path, f.deleted)
	case "R", "C":
		return fmt.Sprintf("%s %s -> %s (+%d/-%d)", f.status, f.oldPath, f.path, f.added, f.deleted)
	default:
		return fmt.Sprintf("M %s (+%d/-%d)", f.path, f.added, f.deleted)
	}
}

func parseUnifiedDiff(raw string) []diffFile {
	raw = strings.TrimSuffix(raw, "\n")
	if raw == "" {
		return nil
	}
	lines := strings.Split(raw, "\n")
	var files []diffFile
	var cur *diffFile
	var curHunk *diffHunk
	prefixed := true

	flushHunk := func() {
		if cur != nil && curHunk != nil {
			cur.hunks = append(cur.hunks, *curHunk)
			curHunk = nil
		}
	}
	flushFile := func() {
		flushHunk()
		if cur != nil {
			files = append(files, *cur)
			cur = nil
		}
	}

	for _, line := range lines {
		// Ignore a trailing CR when matching metadata.
		clean := strings.TrimSuffix(line, "\r")

		if strings.HasPrefix(clean, "diff --git ") {
			flushFile()
			oldP, newP, isPrefixed := parseDiffGitHeader(clean)
			prefixed = isPrefixed
			cur = &diffFile{
				path:    newP,
				oldPath: oldP,
				status:  "M",
			}
			continue
		}
		if cur == nil {
			continue
		}

		// Once marked binary, all remaining lines until the next `diff --git`
		// belong to the binary patch header/body.
		if cur.isBinary {
			continue
		}

		// File metadata lines before the first hunk.
		if curHunk == nil && !strings.HasPrefix(clean, "@@ ") {
			switch {
			case strings.HasPrefix(clean, "new file mode"):
				cur.status = "A"
				cur.modes = append(cur.modes, clean)
			case strings.HasPrefix(clean, "deleted file mode"):
				cur.status = "D"
				cur.modes = append(cur.modes, clean)
			case strings.HasPrefix(clean, "old mode "), strings.HasPrefix(clean, "new mode "):
				cur.modes = append(cur.modes, clean)
			case strings.HasPrefix(clean, "index ") && (strings.HasSuffix(clean, " 120000") || strings.HasSuffix(clean, " 160000")):
				cur.modes = append(cur.modes, "mode "+clean[len(clean)-6:])
			case strings.HasPrefix(clean, "index ") && (strings.HasSuffix(clean, " 100644") || strings.HasSuffix(clean, " 100755")):
				cur.regularMode = clean[len(clean)-6:]
			case strings.HasPrefix(clean, "rename from "):
				cur.status = "R"
				cur.oldPath = unquoteCPath(strings.TrimPrefix(clean, "rename from "))
			case strings.HasPrefix(clean, "rename to "):
				cur.status = "R"
				cur.path = unquoteCPath(strings.TrimPrefix(clean, "rename to "))
			case strings.HasPrefix(clean, "copy from "):
				cur.status = "C"
				cur.oldPath = unquoteCPath(strings.TrimPrefix(clean, "copy from "))
			case strings.HasPrefix(clean, "copy to "):
				cur.status = "C"
				cur.path = unquoteCPath(strings.TrimPrefix(clean, "copy to "))
			case strings.HasPrefix(clean, "Binary files ") || strings.HasPrefix(clean, "GIT binary patch"):
				cur.isBinary = true
			case strings.HasPrefix(clean, "--- "):
				if mp := parseMarkerPath(strings.TrimPrefix(clean, "--- "), prefixed); mp != "" {
					if cur.status != "R" && cur.status != "C" {
						cur.oldPath = mp
						if cur.status == "D" {
							cur.path = mp
						}
					}
				}
			case strings.HasPrefix(clean, "+++ "):
				if mp := parseMarkerPath(strings.TrimPrefix(clean, "+++ "), prefixed); mp != "" {
					if cur.status != "R" && cur.status != "C" {
						cur.path = mp
					}
				}
			}
			continue
		}

		if strings.HasPrefix(clean, "@@ ") {
			flushHunk()
			curHunk = &diffHunk{header: line}
			continue
		}

		if curHunk != nil {
			// Inside a hunk, every leading '+' is an added line (even '+++'),
			// and every leading '-' is a deleted line (even '---').
			if strings.HasPrefix(clean, "+") {
				cur.added++
			} else if strings.HasPrefix(clean, "-") {
				cur.deleted++
			}
			curHunk.lines = append(curHunk.lines, line)
		}
	}

	flushFile()
	return files
}

// tightenHunkValid narrows unchanged context lines around edits to ctxLines
// and re-splits any resulting gaps into self-contained, mathematically valid
// unified sub-hunks with accurate `@@ -oldStart,oldCount +newStart,newCount @@`
// headers that `git apply` accepts cleanly.
func tightenHunkValid(h diffHunk, ctxLines int) []diffHunk {
	n := len(h.lines)
	if n == 0 || ctxLines < 0 || ctxLines >= n {
		return []diffHunk{h}
	}

	cleanHdr := strings.TrimSuffix(h.header, "\r")
	hdrCR := ""
	if strings.HasSuffix(h.header, "\r") {
		hdrCR = "\r"
	}
	oldStart, oldCount, newStart, newCount, tail, ok := parseHunkHeader(cleanHdr)
	if !ok || oldCount == 0 || newCount == 0 {
		return []diffHunk{h}
	}

	keep := make([]bool, n)
	hasChange := false
	next := 0
	for i, line := range h.lines {
		if strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") {
			hasChange = true
			// Consecutive edits can have long overlapping context windows.
			end := min(i+ctxLines+1, n)
			for j := max(i-ctxLines, next); j < end; j++ {
				keep[j] = true
			}
			next = end
		}
	}
	if !hasChange {
		return []diffHunk{h}
	}

	// Ensure `\ No newline at end of file` stays attached to its preceding kept line.
	for i := 1; i < n; i++ {
		if strings.HasPrefix(h.lines[i], `\`) && keep[i-1] {
			keep[i] = true
		}
	}

	// Fast path: nothing dropped -> keep original hunk verbatim.
	allKept := true
	for _, k := range keep {
		if !k {
			allKept = false
			break
		}
	}
	if allKept {
		return []diffHunk{h}
	}

	// Compute old/new line numbers before each hunk line.
	lineOld := make([]int, n)
	lineNew := make([]int, n)
	curOld, curNew := oldStart, newStart
	for i, l := range h.lines {
		lineOld[i] = curOld
		lineNew[i] = curNew
		switch {
		case strings.HasPrefix(l, "+"):
			curNew++
		case strings.HasPrefix(l, "-"):
			curOld++
		case strings.HasPrefix(l, `\`):
			// does not advance line numbers
		default:
			curOld++
			curNew++
		}
	}

	var result []diffHunk
	i := 0
	for i < n {
		if !keep[i] {
			i++
			continue
		}
		s := i
		for i < n && keep[i] {
			i++
		}
		e := i // exclusive

		oc, nc := 0, 0
		for k := s; k < e; k++ {
			l := h.lines[k]
			switch {
			case strings.HasPrefix(l, "+"):
				nc++
			case strings.HasPrefix(l, "-"):
				oc++
			case strings.HasPrefix(l, `\`):
				// neither
			default:
				oc++
				nc++
			}
		}
		os := lineOld[s]
		if oc == 0 {
			os--
		}
		ns := lineNew[s]
		if nc == 0 {
			ns--
		}

		subTail := ""
		if len(result) == 0 {
			subTail = tail
		}
		subHdr := fmt.Sprintf("@@ -%s +%s @@%s%s", formatRange(os, oc), formatRange(ns, nc), subTail, hdrCR)
		subLines := make([]string, e-s)
		copy(subLines, h.lines[s:e])
		result = append(result, diffHunk{header: subHdr, lines: subLines})
	}
	return result
}

func parseHunkHeader(hdr string) (oldStart, oldCount, newStart, newCount int, tail string, ok bool) {
	if !strings.HasPrefix(hdr, "@@ -") {
		return 0, 0, 0, 0, "", false
	}
	endIdx := strings.Index(hdr[4:], " @@")
	if endIdx < 0 {
		return 0, 0, 0, 0, "", false
	}
	spec := hdr[4 : 4+endIdx]
	tail = hdr[4+endIdx+3:]
	parts := strings.SplitN(spec, " +", 2)
	if len(parts) != 2 {
		return 0, 0, 0, 0, "", false
	}
	var err1, err2 error
	oldStart, oldCount, err1 = parseRange(parts[0])
	newStart, newCount, err2 = parseRange(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, 0, 0, "", false
	}
	return oldStart, oldCount, newStart, newCount, tail, true
}

func parseRange(s string) (int, int, error) {
	if idx := strings.IndexByte(s, ','); idx >= 0 {
		start, err := strconv.Atoi(s[:idx])
		if err != nil {
			return 0, 0, err
		}
		count, err := strconv.Atoi(s[idx+1:])
		if err != nil {
			return 0, 0, err
		}
		return start, count, nil
	}
	start, err := strconv.Atoi(s)
	if err != nil {
		return 0, 0, err
	}
	return start, 1, nil
}

func formatRange(start, count int) string {
	if count == 1 {
		return strconv.Itoa(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}
