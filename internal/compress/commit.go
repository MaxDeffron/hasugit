package compress

import "strings"

// CompressMisc strips noisy git `hint:` boilerplate lines while keeping
// commit hashes, file summaries, and status messages intact.
func CompressMisc(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var kept []string
	stripped := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "hint:") {
			stripped = true
			continue
		}
		kept = append(kept, line)
	}
	if !stripped {
		return raw
	}
	out := strings.Join(kept, "\n")
	if strings.HasSuffix(raw, "\n") && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}
