package metrics

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MetricsFileName = "metrics.jsonl"

type Event struct {
	Timestamp        string `json:"ts"`
	Mode             string `json:"mode"`
	Subcommand       string `json:"subcommand"`
	Args             string `json:"args"`
	ExitCode         int    `json:"exit_code"`
	RawBytes         int    `json:"raw_bytes"`
	CompressedBytes  int    `json:"compressed_bytes"`
	RawChars         int    `json:"raw_chars"`
	CompressedChars  int    `json:"compressed_chars"`
	RawTokens        int    `json:"raw_tokens"`
	CompressedTokens int    `json:"compressed_tokens"`
	SavedBytes       int    `json:"saved_bytes"`
	SavedTokens      int    `json:"saved_tokens"`
	DurationMs       int64  `json:"duration_ms"`
	Delivery         string `json:"delivery,omitempty"`
	ReviewScope      string `json:"review_scope,omitempty"`
	ReadID           string `json:"read_id,omitempty"`
}

type CommandStats struct {
	Count            int     `json:"count"`
	RawBytes         int     `json:"raw_bytes"`
	CompressedBytes  int     `json:"compressed_bytes"`
	RawTokens        int     `json:"raw_tokens"`
	CompressedTokens int     `json:"compressed_tokens"`
	SavedTokens      int     `json:"saved_tokens"`
	SavedPercent     float64 `json:"saved_percent"`
}

type Summary struct {
	TotalCalls       int                     `json:"total_calls"`
	RawBytes         int                     `json:"raw_bytes"`
	CompressedBytes  int                     `json:"compressed_bytes"`
	RawChars         int                     `json:"raw_chars"`
	CompressedChars  int                     `json:"compressed_chars"`
	RawTokens        int                     `json:"raw_tokens"`
	CompressedTokens int                     `json:"compressed_tokens"`
	SavedBytes       int                     `json:"saved_bytes"`
	SavedTokens      int                     `json:"saved_tokens"`
	SavedPercent     float64                 `json:"saved_percent"`
	TotalDurationMs  int64                   `json:"total_duration_ms"`
	ByCommand        map[string]CommandStats `json:"by_command"`
	Efficiency       Efficiency              `json:"efficiency"`
}

// EstimateTokens is a deterministic, dependency-free lexical heuristic that
// approximates BPE token counts for code, diffs and CLI output. It is NOT a
// real tokenizer; use it for relative (raw vs delivered) comparisons only.
func EstimateTokens(s string) int {
	if len(s) == 0 {
		return 0
	}
	// Hybrid lexical + char-length estimator:
	// - Splits into identifier chunks (max ~4 chars per token for code/hashes),
	//   numeric runs, punctuation clusters, and newlines.
	// This avoids under-counting dense hex hashes and punctuation in git diffs.
	tokens := 0
	runes := []rune(s)
	i := 0
	for i < len(runes) {
		r := runes[i]
		if r == '\n' {
			tokens++
			i++
			continue
		}
		if unicode.IsSpace(r) {
			// Leading indentation counts ~1 token per 4 spaces; single spaces fold into words
			start := i
			for i < len(runes) && runes[i] != '\n' && unicode.IsSpace(runes[i]) {
				i++
			}
			span := i - start
			if span > 1 {
				tokens += (span + 3) / 4
			}
			continue
		}
		if unicode.IsLetter(r) || r == '_' {
			start := i
			for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
				i++
			}
			span := i - start
			if span <= 6 {
				tokens++
			} else {
				tokens += (span + 4) / 5
			}
			continue
		}
		if unicode.IsDigit(r) {
			start := i
			for i < len(runes) && unicode.IsDigit(runes[i]) {
				i++
			}
			span := i - start
			tokens += (span + 2) / 3
			continue
		}
		// Punctuation / symbols: common 2-char operators fold into 1 token
		start := i
		for i < len(runes) && !unicode.IsSpace(runes[i]) && !unicode.IsLetter(runes[i]) && !unicode.IsDigit(runes[i]) && runes[i] != '_' {
			i++
		}
		span := i - start
		tokens += (span + 1) / 2
	}
	if tokens == 0 {
		return 1
	}
	return tokens
}

func MetricsPath(shadowDir string) string {
	return filepath.Join(shadowDir, MetricsFileName)
}

// Check both local metadata entries. Even removing a plain file can affect
// another project when .hasu-git itself is a symlink.
func checkMetricsPath(shadowDir string) error {
	dir, err := os.Lstat(shadowDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !dir.IsDir() {
		return fmt.Errorf("expected a local directory at %q", shadowDir)
	}
	path := MetricsPath(shadowDir)
	file, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !file.Mode().IsRegular() {
		return fmt.Errorf("expected a regular file at %q", path)
	}
	return nil
}

func Record(shadowDir string, ev Event) error {
	if err := checkMetricsPath(shadowDir); err != nil {
		return err
	}
	if err := os.MkdirAll(shadowDir, 0o755); err != nil {
		return err
	}
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	ev.SavedBytes = ev.RawBytes - ev.CompressedBytes
	ev.SavedTokens = ev.RawTokens - ev.CompressedTokens

	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	// One O_APPEND write per event: concurrent shims (parallel agents) never
	// interleave partial lines because each record is a single small write.
	f, err := os.OpenFile(MetricsPath(shadowDir), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

const maxArgsLen = 160

func truncateArgs(args []string) string {
	s := strings.Join(args, " ")
	if r := []rune(s); len(r) > maxArgsLen {
		return string(r[:maxArgsLen]) + "…"
	}
	return s
}

func MakeEvent(mode, subcmd string, args []string, exitCode int, raw, compressed string, durationMs int64) Event {
	rawTok := EstimateTokens(raw)
	compTok := EstimateTokens(compressed)
	return Event{
		Timestamp:        time.Now().UTC().Format(time.RFC3339Nano),
		Mode:             mode,
		Subcommand:       subcmd,
		Args:             truncateArgs(args),
		ExitCode:         exitCode,
		RawBytes:         len(raw),
		CompressedBytes:  len(compressed),
		RawChars:         utf8.RuneCountInString(raw),
		CompressedChars:  utf8.RuneCountInString(compressed),
		RawTokens:        rawTok,
		CompressedTokens: compTok,
		SavedBytes:       len(raw) - len(compressed),
		SavedTokens:      rawTok - compTok,
		DurationMs:       durationMs,
	}
}

func LoadAll(shadowDir string) ([]Event, error) {
	if err := checkMetricsPath(shadowDir); err != nil {
		return nil, err
	}
	f, err := os.Open(MetricsPath(shadowDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var events []Event
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err == nil {
			events = append(events, ev)
		}
	}
	return events, scanner.Err()
}

func Summarize(events []Event) Summary {
	s := Summary{
		ByCommand:  make(map[string]CommandStats),
		Efficiency: Efficiency{Note: efficiencyNote},
	}
	for i, ev := range events {
		s.Efficiency.observe(events, i)
		s.TotalCalls++
		s.RawBytes += ev.RawBytes
		s.CompressedBytes += ev.CompressedBytes
		s.RawChars += ev.RawChars
		s.CompressedChars += ev.CompressedChars
		s.RawTokens += ev.RawTokens
		s.CompressedTokens += ev.CompressedTokens
		s.TotalDurationMs += ev.DurationMs

		cs := s.ByCommand[ev.Subcommand]
		cs.Count++
		cs.RawBytes += ev.RawBytes
		cs.CompressedBytes += ev.CompressedBytes
		cs.RawTokens += ev.RawTokens
		cs.CompressedTokens += ev.CompressedTokens
		cs.SavedTokens = cs.RawTokens - cs.CompressedTokens
		if cs.RawTokens > 0 {
			cs.SavedPercent = float64(cs.SavedTokens) * 100.0 / float64(cs.RawTokens)
		}
		s.ByCommand[ev.Subcommand] = cs
	}
	s.SavedBytes = s.RawBytes - s.CompressedBytes
	s.SavedTokens = s.RawTokens - s.CompressedTokens
	if s.RawTokens > 0 {
		s.SavedPercent = float64(s.SavedTokens) * 100.0 / float64(s.RawTokens)
	}
	return s
}

func FormatTable(s Summary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "HasuGit local metrology (on-disk only, zero network)\n")
	fmt.Fprintf(&b, "====================================================\n")
	fmt.Fprintf(&b, "Total git calls:    %d\n", s.TotalCalls)
	fmt.Fprintf(&b, "Raw output:         %d bytes | %d chars | ~%d tokens\n", s.RawBytes, s.RawChars, s.RawTokens)
	fmt.Fprintf(&b, "Delivered output:   %d bytes | %d chars | ~%d tokens\n", s.CompressedBytes, s.CompressedChars, s.CompressedTokens)
	fmt.Fprintf(&b, "Total saved:        %d bytes | ~%d tokens (%.1f%%)\n", s.SavedBytes, s.SavedTokens, s.SavedPercent)
	fmt.Fprintf(&b, "Total git time:     %d ms\n", s.TotalDurationMs)

	if len(s.ByCommand) > 0 {
		fmt.Fprintf(&b, "\nBreakdown by subcommand:\n")
		fmt.Fprintf(&b, "%-12s %5s %10s %10s %10s %8s\n", "CMD", "CALLS", "RAW_TOK", "OUT_TOK", "SAVED_TOK", "SAVED_%")
		keys := make([]string, 0, len(s.ByCommand))
		for k := range s.ByCommand {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			cs := s.ByCommand[k]
			fmt.Fprintf(&b, "%-12s %5d %10d %10d %10d %7.1f%%\n",
				k, cs.Count, cs.RawTokens, cs.CompressedTokens, cs.SavedTokens, cs.SavedPercent)
		}
	}
	fmt.Fprint(&b, s.Efficiency.format())
	return b.String()
}

func Reset(shadowDir string) error {
	if err := checkMetricsPath(shadowDir); err != nil {
		return err
	}
	err := os.Remove(MetricsPath(shadowDir))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
