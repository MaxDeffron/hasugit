package compress

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/MaxDeffron/hasugit/internal/config"
)

// DiffOptions configures diff/show compression behavior.
type DiffOptions struct {
	Unified         bool // preserve valid git-apply unified diff headers & hunks
	PatchFlag       bool // explicit --patch/-p/--binary/--full-index (disable truncation)
	PreserveContext bool // explicit -U<N>/--unified/-W (never tighten context)
	ExplicitPaths   map[string]bool
}

type diffFile struct {
	path       string
	oldPath    string
	status     string // M, A, D, R, C
	isBinary   bool
	added      int
	deleted    int
	rawHeader  []string // exact lines before the first @@ (includes binary patch body)
	hunks      []diffHunk
	rawLines   int
}

type diffHunk struct {
	header string
	lines  []string
}

// CompressShow compresses `git show` output using compact defaults.
func CompressShow(raw string, cfg config.Config, explicitPaths map[string]bool) string {
	return CompressShowWithOptions(raw, cfg, DiffOptions{
		Unified:       cfg.DiffFormat == config.DiffUnified,
		ExplicitPaths: explicitPaths,
	}).Stdout
}

// CompressShowWithOptions compresses `git show` output (commit header + diff).
func CompressShowWithOptions(raw string, cfg config.Config, opts DiffOptions) Result {
	// Never alter combined merge diffs (`diff --cc` / `diff --combined`).
	if strings.Contains(raw, "\ndiff --cc ") || strings.HasPrefix(raw, "diff --cc ") ||
		strings.Contains(raw, "\ndiff --combined ") || strings.HasPrefix(raw, "diff --combined ") {
		return Result{Stdout: raw}
	}

	idx := strings.Index(raw, "\ndiff --git ")
	if idx == -1 {
		if strings.HasPrefix(raw, "diff --git ") {
			return CompressDiffWithOptions(raw, cfg, opts)
		}
		// Blob output (`git show HEAD:file`) has no `commit ` header -> return untouched.
		if !strings.HasPrefix(raw, "commit ") {
			return Result{Stdout: raw}
		}
		if opts.Unified {
			return Result{Stdout: raw}
		}
		return Result{Stdout: compressCommitHeader(raw) + "\n"}
	}

	headerPart := raw[:idx]
	diffPart := raw[idx+1:]
	diffRes := CompressDiffWithOptions(diffPart, cfg, opts)

	if opts.Unified {
		// Preserve full commit header in unified/patch mode.
		if diffRes.Stdout == "" {
			return Result{Stdout: headerPart + "\n", Notes: diffRes.Notes}
		}
		return Result{Stdout: headerPart + "\n" + diffRes.Stdout, Notes: diffRes.Notes}
	}

	compactHeader := compressCommitHeader(headerPart)
	if compactHeader == "" {
		return diffRes
	}
	return Result{Stdout: compactHeader + "\n" + diffRes.Stdout, Notes: diffRes.Notes}
}

func compressCommitHeader(header string) string {
	lines := strings.Split(strings.ReplaceAll(header, "\r\n", "\n"), "\n")
	var hash, refs, dateStr string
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
		case strings.HasPrefix(line, "Author:") || strings.HasPrefix(line, "Merge:"):
			continue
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
	if subject != "" {
		parts = append(parts, subject)
	}
	return strings.Join(parts, " ")
}

// CompressDiff compresses unified git diff output using compact/configured defaults.
func CompressDiff(raw string, cfg config.Config, explicitPaths map[string]bool) string {
	return CompressDiffWithOptions(raw, cfg, DiffOptions{
		Unified:       cfg.DiffFormat == config.DiffUnified,
		ExplicitPaths: explicitPaths,
	}).Stdout
}

// CompressDiffWithOptions parses unified git diff output and produces either:
//   - compact LLM-friendly output (default), or
//   - 100% valid `git apply`-compatible unified diff output (when opts.Unified is true).
func CompressDiffWithOptions(raw string, cfg config.Config, opts DiffOptions) Result {
	// Never alter combined merge-conflict diffs.
	if strings.Contains(raw, "\ndiff --cc ") || strings.HasPrefix(raw, "diff --cc ") ||
		strings.Contains(raw, "\ndiff --combined ") || strings.HasPrefix(raw, "diff --combined ") {
		return Result{Stdout: raw}
	}
	if !strings.Contains(raw, "diff --git ") {
		return Result{Stdout: raw}
	}

	input := raw
	if !opts.Unified {
		input = strings.ReplaceAll(raw, "\r\n", "\n")
	}

	files := parseUnifiedDiff(input)
	if len(files) == 0 {
		return Result{Stdout: raw}
	}

	if opts.Unified {
		return renderUnifiedDiff(files, cfg, opts)
	}
	return renderCompactDiff(files, cfg, opts)
}

func renderUnifiedDiff(files []diffFile, cfg config.Config, opts DiffOptions) Result {
	var out strings.Builder
	var omittedNoisy []string
	var omittedBudget []string
	totalLinesWritten := 0

	for _, f := range files {
		isExplicit := matchesExplicitPath(f.path, opts.ExplicitPaths) ||
			(f.oldPath != "" && matchesExplicitPath(f.oldPath, opts.ExplicitPaths))

		if !isExplicit && matchesIgnore(f.path, cfg.IgnorePatterns) {
			omittedNoisy = append(omittedNoisy, fmt.Sprintf("%s (+%d/-%d)", f.path, f.added, f.deleted))
			continue
		}

		// Render this file completely into a temporary buffer so we never
		// emit a half-truncated file that would break `git apply`.
		var fileBuf strings.Builder
		fileLineCount := 0
		for _, hdr := range f.rawHeader {
			fileBuf.WriteString(hdr)
			fileBuf.WriteByte('\n')
			fileLineCount++
		}
		if !f.isBinary {
			for _, h := range f.hunks {
				var subHunks []diffHunk
				if opts.PreserveContext {
					subHunks = []diffHunk{h}
				} else {
					subHunks = tightenHunkValid(h, cfg.ContextLines)
				}
				for _, sh := range subHunks {
					fileBuf.WriteString(sh.header)
					fileBuf.WriteByte('\n')
					fileLineCount++
					for _, l := range sh.lines {
						fileBuf.WriteString(l)
						fileBuf.WriteByte('\n')
						fileLineCount++
					}
				}
			}
		}

		// In unified mode (without explicit --patch/--binary/--full-index),
		// apply whole-file budget caps only after emitting at least one file,
		// so stdout stays a valid patch and never returns an empty patch when
		// one large file was modified.
		if !opts.PatchFlag && !isExplicit && cfg.MaxDiffLines > 0 &&
			totalLinesWritten > 0 && totalLinesWritten+fileLineCount > cfg.MaxDiffLines {
			omittedBudget = append(omittedBudget, fmt.Sprintf("%s (+%d/-%d)", f.path, f.added, f.deleted))
			continue
		}

		out.WriteString(fileBuf.String())
		totalLinesWritten += fileLineCount
	}

	var notes strings.Builder
	if len(omittedNoisy) > 0 {
		fmt.Fprintf(&notes, "[hasugit: omitted %d noisy file(s): %s — run 'git diff -- <file>' to inspect]\n",
			len(omittedNoisy), strings.Join(omittedNoisy, ", "))
	}
	if len(omittedBudget) > 0 {
		fmt.Fprintf(&notes, "[hasugit: omitted %d file(s) over unified diff budget: %s — run 'git diff -- <file>' or 'git diff --patch']\n",
			len(omittedBudget), strings.Join(omittedBudget, ", "))
	}
	return Result{
		Stdout: out.String(),
		Notes:  notes.String(),
	}
}

func renderCompactDiff(files []diffFile, cfg config.Config, opts DiffOptions) Result {
	var out strings.Builder
	var omittedNoisy []string
	totalLinesWritten := 0
	budgetHit := false

	for _, f := range files {
		isExplicit := matchesExplicitPath(f.path, opts.ExplicitPaths) ||
			(f.oldPath != "" && matchesExplicitPath(f.oldPath, opts.ExplicitPaths))

		if !isExplicit && matchesIgnore(f.path, cfg.IgnorePatterns) {
			omittedNoisy = append(omittedNoisy, fmt.Sprintf("%s (+%d/-%d)", f.path, f.added, f.deleted))
			continue
		}

		header := formatFileHeader(f)

		if f.isBinary {
			out.WriteString(header + " [binary]\n")
			totalLinesWritten++
			continue
		}

		if !isExplicit && (budgetHit || (cfg.MaxDiffLines > 0 && totalLinesWritten >= cfg.MaxDiffLines)) {
			budgetHit = true
			fmt.Fprintf(&out, "%s [summary only — run 'git diff -- %s']\n", header, quoteForHint(f.path))
			totalLinesWritten++
			continue
		}

		out.WriteString(header + "\n")
		totalLinesWritten++

		var fileLines []string
		for _, h := range f.hunks {
			var subHunks []diffHunk
			if opts.PreserveContext {
				subHunks = []diffHunk{h}
			} else {
				subHunks = tightenHunkValid(h, cfg.ContextLines)
			}
			for _, sh := range subHunks {
				fileLines = append(fileLines, sh.header)
				fileLines = append(fileLines, sh.lines...)
			}
		}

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
			truncated := len(fileLines) - limit
			fmt.Fprintf(&out, "[... +%d lines truncated in %s — run 'git diff -- %s']\n",
				truncated, f.path, quoteForHint(f.path))
			totalLinesWritten++
		}
	}

	if len(omittedNoisy) > 0 {
		fmt.Fprintf(&out, "[hasugit: omitted %d noisy file(s): %s — run 'git diff -- <file>' to inspect]\n",
			len(omittedNoisy), strings.Join(omittedNoisy, ", "))
	}

	return Result{Stdout: out.String()}
}

func quoteForHint(p string) string {
	if strings.ContainsAny(p, " \t'\"") {
		return fmt.Sprintf("%q", p)
	}
	return p
}

func formatFileHeader(f diffFile) string {
	switch f.status {
	case "A":
		return fmt.Sprintf("=== A %s (+%d) ===", f.path, f.added)
	case "D":
		return fmt.Sprintf("=== D %s (-%d) ===", f.path, f.deleted)
	case "R":
		return fmt.Sprintf("=== R %s -> %s (+%d/-%d) ===", f.oldPath, f.path, f.added, f.deleted)
	case "C":
		return fmt.Sprintf("=== C %s -> %s (+%d/-%d) ===", f.oldPath, f.path, f.added, f.deleted)
	default:
		return fmt.Sprintf("=== M %s (+%d/-%d) ===", f.path, f.added, f.deleted)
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
		// Trim trailing \r only for metadata inspection; keep original `line`
		// intact so CRLF file content survives unified patch output.
		clean := strings.TrimSuffix(line, "\r")

		if strings.HasPrefix(clean, "diff --git ") {
			flushFile()
			oldP, newP, isPrefixed := parseDiffGitHeader(clean)
			prefixed = isPrefixed
			cur = &diffFile{
				path:      newP,
				oldPath:   oldP,
				status:    "M",
				rawHeader: []string{line},
			}
			continue
		}
		if cur == nil {
			continue
		}

		// Once marked binary, all remaining lines until the next `diff --git`
		// belong to the binary patch header/body.
		if cur.isBinary {
			cur.rawHeader = append(cur.rawHeader, line)
			continue
		}

		// File metadata lines before the first hunk.
		if curHunk == nil && !strings.HasPrefix(clean, "@@ ") {
			cur.rawHeader = append(cur.rawHeader, line)
			switch {
			case strings.HasPrefix(clean, "new file mode"):
				cur.status = "A"
			case strings.HasPrefix(clean, "deleted file mode"):
				cur.status = "D"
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
			cur.rawLines++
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
	if n == 0 || ctxLines < 0 {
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
	for i, line := range h.lines {
		if strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") {
			hasChange = true
			start := i - ctxLines
			if start < 0 {
				start = 0
			}
			end := i + ctxLines
			if end >= n {
				end = n - 1
			}
			for j := start; j <= end; j++ {
				keep[j] = true
			}
		} else if strings.HasPrefix(line, `\`) && i > 0 && keep[i-1] {
			keep[i] = true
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
