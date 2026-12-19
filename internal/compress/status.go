package compress

import (
	"fmt"
	"strings"
)

// CompressStatus turns verbose human `git status` output into a concise,
// zero-tutorial-boilerplate summary that preserves branch, sync/divergence,
// rebase/merge/bisect state, staged, unstaged, unmerged, and untracked files.
func CompressStatus(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")

	var branch string
	var syncLines []string
	var stateBanners []string
	var staged []string
	var modified []string
	var untracked []string
	var unmerged []string
	noCommits := false

	section := ""
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		// Git indents paths with a tab. A filename can itself look exactly
		// like a section header, a branch banner, or a clean-tree message.
		if section != "" && strings.HasPrefix(rawLine, "\t") {
			switch section {
			case "staged":
				staged = append(staged, compactStatusEntry(line))
			case "modified":
				modified = append(modified, compactStatusEntry(line))
			case "untracked":
				untracked = append(untracked, strings.TrimPrefix(rawLine, "\t"))
			case "unmerged":
				unmerged = append(unmerged, compactStatusEntry(line))
			}
			continue
		}
		// Skip git tutorial hints
		if strings.HasPrefix(line, "(use \"git ") ||
			strings.HasPrefix(line, "(commit or discard the untracked or modified content in submodules)") ||
			strings.HasPrefix(line, "no changes added to commit") ||
			strings.HasPrefix(line, "nothing added to commit") ||
			strings.HasPrefix(line, "(all conflicts fixed") ||
			strings.HasPrefix(line, "(fix conflicts") {
			continue
		}

		switch {
		case strings.HasPrefix(line, "On branch "):
			branch = strings.TrimPrefix(line, "On branch ")
			continue
		case strings.HasPrefix(line, "HEAD detached"):
			branch = line
			continue
		case line == "No commits yet" || line == "Initial commit":
			noCommits = true
			continue
		case strings.HasPrefix(line, "Your branch is "):
			if !strings.Contains(line, "up to date") {
				syncLines = append(syncLines, line)
			}
			continue
		case strings.HasPrefix(line, "Your branch and ") && strings.Contains(line, "diverged"):
			syncLines = append(syncLines, line)
			continue
		case strings.HasPrefix(line, "and have ") && strings.Contains(line, "different commit"):
			syncLines = append(syncLines, line)
			continue
		case strings.Contains(line, "still merging") ||
			strings.HasPrefix(line, "You are currently ") ||
			strings.HasPrefix(line, "interactive rebase in progress") ||
			strings.HasPrefix(line, "rebase in progress") ||
			strings.HasPrefix(line, "You have unmerged paths"):
			stateBanners = append(stateBanners, line)
			continue
		case line == "Changes to be committed:":
			section = "staged"
			continue
		case line == "Changes not staged for commit:":
			section = "modified"
			continue
		case line == "Untracked files:":
			section = "untracked"
			continue
		case line == "Unmerged paths:":
			section = "unmerged"
			continue
		case strings.HasPrefix(rawLine, "nothing to commit"):
			continue
		}

		// Unrecognized trailers, including status.showStash and submodule
		// summaries, are not paths. Preserve them instead of inventing files.
		if section != "" || strings.HasPrefix(line, "Your stash currently has ") {
			return raw
		}
	}

	if branch == "" && len(staged) == 0 && len(modified) == 0 && len(untracked) == 0 && len(unmerged) == 0 && len(stateBanners) == 0 {
		return raw
	}

	var b strings.Builder
	if branch != "" {
		if noCommits {
			fmt.Fprintf(&b, "branch: %s (no commits yet)\n", branch)
		} else {
			fmt.Fprintf(&b, "branch: %s\n", branch)
		}
	}
	for _, s := range syncLines {
		fmt.Fprintf(&b, "sync: %s\n", s)
	}
	for _, st := range stateBanners {
		fmt.Fprintf(&b, "state: %s\n", st)
	}
	if len(unmerged) > 0 {
		fmt.Fprintf(&b, "unmerged(%d): %s\n", len(unmerged), strings.Join(unmerged, ", "))
	}
	if len(staged) > 0 {
		fmt.Fprintf(&b, "staged(%d): %s\n", len(staged), strings.Join(staged, ", "))
	}
	if len(modified) > 0 {
		fmt.Fprintf(&b, "modified(%d): %s\n", len(modified), strings.Join(modified, ", "))
	}
	if len(untracked) > 0 {
		const maxUntracked = 12
		if len(untracked) > maxUntracked {
			fmt.Fprintf(&b, "untracked(%d): %s ... (+%d more)\n",
				len(untracked), strings.Join(untracked[:maxUntracked], ", "), len(untracked)-maxUntracked)
		} else {
			fmt.Fprintf(&b, "untracked(%d): %s\n", len(untracked), strings.Join(untracked, ", "))
		}
	}
	if len(stateBanners) == 0 && len(unmerged) == 0 && len(staged) == 0 && len(modified) == 0 && len(untracked) == 0 {
		b.WriteString("clean\n")
	}
	return b.String()
}

func compactStatusEntry(line string) string {
	prefixes := []struct {
		prefix string
		code   string
	}{
		{"modified:", "M"},
		{"new file:", "A"},
		{"deleted:", "D"},
		{"renamed:", "R"},
		{"copied:", "C"},
		{"typechange:", "T"},
		{"both modified:", "UU"},
		{"both added:", "AA"},
		{"both deleted:", "DD"},
		{"added by us:", "AU"},
		{"added by them:", "UA"},
		{"deleted by us:", "DU"},
		{"deleted by them:", "UD"},
	}
	for _, p := range prefixes {
		if strings.HasPrefix(line, p.prefix) {
			path := strings.TrimSpace(strings.TrimPrefix(line, p.prefix))
			return p.code + " " + path
		}
	}
	return line
}
