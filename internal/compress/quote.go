package compress

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func printablePath(name string) bool {
	return utf8.ValidString(name) && strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

// unquoteCPath decodes a git C-style quoted path ("a/t\303\251st \"x\".txt").
// If s is not quoted it is returned unchanged.
func unquoteCPath(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	s = s[1 : len(s)-1]
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b = append(b, c)
			continue
		}
		i++
		switch e := s[i]; e {
		case 'n':
			b = append(b, '\n')
		case 't':
			b = append(b, '\t')
		case 'r':
			b = append(b, '\r')
		case 'a':
			b = append(b, '\a')
		case 'b':
			b = append(b, '\b')
		case 'f':
			b = append(b, '\f')
		case 'v':
			b = append(b, '\v')
		case '\\', '"':
			b = append(b, e)
		default:
			if e >= '0' && e <= '7' && i+2 < len(s) {
				if v, err := strconv.ParseUint(s[i:i+3], 8, 8); err == nil {
					b = append(b, byte(v))
					i += 2
					continue
				}
			}
			b = append(b, '\\', e)
		}
	}
	return string(b)
}

// readQuotedToken reads one C-quoted token from the start of s and returns
// (token including quotes, rest).
func readQuotedToken(s string) (string, string, bool) {
	if !strings.HasPrefix(s, `"`) {
		return "", s, false
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '"' {
			return s[:i+1], s[i+1:], true
		}
	}
	return "", s, false
}

// stripPrefix removes a one-letter diff prefix ("a/", "b/", "i/", "w/", "c/", "o/").
func stripPrefix(p string) string {
	if len(p) >= 2 && p[1] == '/' && p[0] >= 'a' && p[0] <= 'z' {
		return p[2:]
	}
	return p
}

// parseDiffGitPaths extracts (oldPath, newPath) from a `diff --git` header.
// It handles C-quoted paths, spaces (including names containing " b/"),
// and diff.noprefix / diff.mnemonicPrefix configurations. For renames with
// unquoted spaces the header is ambiguous; callers refine the result with
// the `rename from/to` and `---/+++` lines.
func parseDiffGitPaths(line string) (string, string) {
	o, n, _ := parseDiffGitHeader(line)
	return o, n
}

// parseDiffGitHeader is parseDiffGitPaths plus whether paths carry a
// one-letter prefix (false under diff.noprefix).
func parseDiffGitHeader(line string) (oldPath, newPath string, prefixed bool) {
	rest := strings.TrimPrefix(line, "diff --git ")
	strip := func(p string) string { return stripPrefix(p) }
	if tok, after, ok := readQuotedToken(rest); ok {
		after = strings.TrimPrefix(after, " ")
		right := after
		if tok2, _, ok2 := readQuotedToken(after); ok2 {
			right = unquoteCPath(tok2)
			if tok == tok2 {
				return right, right, false // diff.noprefix, including paths under a/ or b/
			}
		}
		return strip(unquoteCPath(tok)), strip(right), true
	}
	if i := strings.LastIndex(rest, ` "`); i > 0 && strings.HasSuffix(rest, `"`) {
		return strip(rest[:i]), strip(unquoteCPath(rest[i+1:])), true
	}
	// Unquoted: the common, unambiguous case is "<p1>X <p2>X" with identical X.
	for i := 0; i < len(rest); i++ {
		if rest[i] != ' ' {
			continue
		}
		left, right := rest[:i], rest[i+1:]
		if sl, sr := strip(left), strip(right); sl == sr && sl != left && left != right {
			return sl, sr, true
		}
		if left == right {
			return left, right, false // diff.noprefix
		}
	}
	// Renamed / ambiguous: best effort on the " b/" separator.
	if idx := strings.Index(rest, " b/"); idx != -1 {
		return strip(rest[:idx]), rest[idx+3:], true
	}
	if f := strings.Fields(rest); len(f) >= 2 {
		return strip(f[0]), strip(f[len(f)-1]), true
	}
	return rest, rest, false
}

// parseMarkerPath parses the path from a `--- a/x` / `+++ b/x` line value.
// Returns "" for /dev/null.
func parseMarkerPath(v string, prefixed bool) string {
	// Git can append a tab even after a quoted path containing spaces.
	// A tab in the name itself is escaped inside the quotes.
	v, _, _ = strings.Cut(v, "\t")
	v = unquoteCPath(v)
	if v == "/dev/null" {
		return ""
	}
	if prefixed {
		return stripPrefix(v)
	}
	return v
}
