package compress

import (
	"fmt"
	"strings"
)

// CompressStderr collapses repetitive, harmless Git line-ending warnings
// (both modern single-line and legacy two-line forms) and `hint:` lines
// ONLY when exitCode == 0. Non-zero exit stderr is NEVER modified.
func CompressStderr(rawStderr string, exitCode int) string {
	if exitCode != 0 || len(rawStderr) == 0 {
		return rawStderr
	}

	lines := strings.Split(strings.ReplaceAll(rawStderr, "\r\n", "\n"), "\n")
	var kept []string
	crlfWarnings := 0
	lastWasCRLF := false
	changed := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if isLineEndingWarning(trimmed) {
			crlfWarnings++
			lastWasCRLF = true
			changed = true
			continue
		}
		if lastWasCRLF && isLineEndingContinuation(trimmed) {
			lastWasCRLF = false
			changed = true
			continue
		}
		lastWasCRLF = false
		if strings.HasPrefix(trimmed, "hint:") {
			changed = true
			continue
		}
		kept = append(kept, line)
	}

	if !changed {
		return rawStderr
	}

	var outLines []string
	for _, l := range kept {
		if strings.TrimSpace(l) != "" {
			outLines = append(outLines, l)
		}
	}
	if crlfWarnings > 0 {
		outLines = append(outLines, fmt.Sprintf("[hasugit: collapsed %d git CRLF/LF warning(s)]", crlfWarnings))
	}
	if len(outLines) == 0 {
		return ""
	}
	return strings.Join(outLines, "\n") + "\n"
}

func isLineEndingWarning(trimmed string) bool {
	if !strings.HasPrefix(trimmed, "warning:") {
		return false
	}
	return strings.Contains(trimmed, "LF will be replaced by CRLF") ||
		strings.Contains(trimmed, "CRLF will be replaced by LF")
}

func isLineEndingContinuation(trimmed string) bool {
	return strings.Contains(trimmed, "The file will have its original line endings in your working directory")
}
