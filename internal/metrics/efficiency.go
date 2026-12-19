package metrics

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Delivery describes stdout. Raw means the shim's explicit --raw override,
// even in passthrough-log mode. Ordinary unmodified output is Unchanged.
const (
	Raw       = "raw"
	Unchanged = "unchanged"
	Compact   = "compact"
	Partial   = "partial"

	windowCalls = 8
	windowAge   = 5 * time.Minute
)

// LabelRead fingerprints only successful reads with stdout. Args is truncated
// and space-joined, so it cannot identify a selection. The argument count and
// NUL separators preserve boundaries even when stdout contains arbitrary bytes.
func (ev *Event) LabelRead(dir string, argv, args []string, stdout []byte) {
	if ev.ExitCode != 0 || len(stdout) == 0 {
		return
	}
	switch ev.Subcommand {
	case "diff", "show":
		ev.ReviewScope = reviewScope(args)
	case "status", "log":
	default:
		return
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d\x00%s\x00", len(argv), dir)
	for _, arg := range argv {
		fmt.Fprintf(h, "%s\x00", arg)
	}
	h.Write(stdout)
	ev.ReadID = fmt.Sprintf("%x", h.Sum(nil)[:16])
}

// A positional argument may be a filename. Recognize a small set of common
// revisions when Git's explicit path separator is absent. Unknown options
// may themselves consume "--" as a value.
var headRange = regexp.MustCompile(`^HEAD([~^][0-9]*)*(\.\.\.?HEAD([~^][0-9]*)*)?$`)
var contextOption = regexp.MustCompile(`^(-U|--unified=)[0-9]+$`)

func reviewScope(args []string) string {
	broad := true
	for i, a := range args {
		switch a {
		case "--":
			if i+1 < len(args) {
				return "paths"
			}
			return "broad"
		case "--cached", "--staged", "-M", "-C":
		case "-p", "-u", "--patch", "--binary", "--full-index", "--stat", "--shortstat",
			"--numstat", "--name-only", "--name-status", "--raw", "--no-color", "-z":
			// These formats still allow an explicit "-- paths" selection.
			// Avoid inferring a broad review from the format alone.
			broad = false
		default:
			if contextOption.MatchString(a) {
				broad = false
				continue
			}
			if strings.HasPrefix(a, "-") {
				return ""
			}
			broad = broad && headRange.MatchString(a)
		}
	}
	if broad {
		return "broad"
	}
	return ""
}

type ReadStats struct {
	Count           int `json:"count"`
	DeliveredTokens int `json:"delivered_tokens"`
}

func (s *ReadStats) add(ev *Event) {
	s.Count++
	s.DeliveredTokens += ev.CompressedTokens
}

type Efficiency struct {
	CompactReviews       ReadStats `json:"compact_reviews"`
	PartialReviews       ReadStats `json:"partial_reviews"`
	TargetedReads        ReadStats `json:"targeted_reads"`
	BroadRawRereads      ReadStats `json:"broad_raw_rereads"`
	OtherRawReads        ReadStats `json:"other_raw_reads"`
	RepeatedReads        ReadStats `json:"repeated_reads"`
	NegativeSavingsCalls int       `json:"negative_savings_calls"`
	ExtraTokens          int       `json:"extra_tokens"`
	UnlabelledCalls      int       `json:"unlabelled_calls"`
	Note                 string    `json:"note"`
}

var efficiencyNote = fmt.Sprintf("Git output tokens are estimates. Counts can overlap. Matches look back %d calls within %.0f minutes and may include concurrent sessions.", windowCalls, windowAge.Minutes())

func (s *Efficiency) observe(events []Event, i int) {
	ev := &events[i]
	if ev.Delivery == "" {
		s.UnlabelledCalls++
	}
	if ev.ExitCode != 0 {
		return
	}
	if extra := ev.CompressedTokens - ev.RawTokens; extra > 0 {
		s.NegativeSavingsCalls++
		s.ExtraTokens += extra
	}
	if ev.Delivery == "" || ev.ReadID == "" {
		return
	}

	prev := previousRead(events, i)
	if prev != nil && prev.Delivery == ev.Delivery && prev.CompressedBytes == ev.CompressedBytes && prev.CompressedTokens == ev.CompressedTokens {
		s.RepeatedReads.add(ev)
	}
	switch {
	case ev.ReviewScope == "paths":
		s.TargetedReads.add(ev)
	case ev.Delivery == Raw:
		// A delivered path hint confirms filtering even when a positional
		// selection could otherwise have named a single file.
		if prev != nil && (prev.Delivery == Partial || (prev.Delivery == Compact && ev.ReviewScope == "broad")) {
			s.BroadRawRereads.add(ev)
		} else {
			s.OtherRawReads.add(ev)
		}
	case (ev.Subcommand == "diff" || ev.Subcommand == "show") && (ev.Delivery == Compact || ev.Delivery == Partial):
		s.CompactReviews.add(ev)
		if ev.Delivery == Partial {
			s.PartialReviews.add(ev)
		}
	}
}

// Match only the closest prior read with identical inputs and Git stdout.
// A targeted follow-up can intervene. Two successive raw reads do not both
// pair with the same compact review. Skip reversed or overlapping times.
func previousRead(events []Event, i int) *Event {
	ev := &events[i]
	for j := i - 1; j >= 0 && i-j <= windowCalls; j-- {
		prev := &events[j]
		if prev.Mode != ev.Mode {
			break
		}
		if prev.ReadID != ev.ReadID || prev.Subcommand != ev.Subcommand {
			continue
		}
		now, err := time.Parse(time.RFC3339Nano, ev.Timestamp)
		then, prevErr := time.Parse(time.RFC3339Nano, prev.Timestamp)
		age := now.Sub(then)
		if err != nil || prevErr != nil || age <= 0 || age > windowAge || age.Milliseconds() < ev.DurationMs || prev.ExitCode != 0 {
			break
		}
		return prev
	}
	return nil
}

func (s Efficiency) format() string {
	var b strings.Builder
	fmt.Fprintln(&b, "\nLocal Git output efficiency")
	fmt.Fprintf(&b, "%-27s %5s %10s\n", "READ", "CALLS", "OUT_TOK")
	row := func(label string, reads ReadStats) {
		fmt.Fprintf(&b, "%-27s %5d %10d\n", label, reads.Count, reads.DeliveredTokens)
	}
	row("Compact diff/show", s.CompactReviews)
	row("  with path hints", s.PartialReviews)
	row("Targeted diff/show -- paths", s.TargetedReads)
	row("Broad --raw rereads", s.BroadRawRereads)
	row("Other --raw reads", s.OtherRawReads)
	row("Repeated reads", s.RepeatedReads)
	fmt.Fprintf(&b, "\n%-27s %5d  ~%d extra tokens\n", "Calls with negative savings", s.NegativeSavingsCalls, s.ExtraTokens)
	if s.UnlabelledCalls > 0 {
		fmt.Fprintf(&b, "%-27s %5d  (excluded from read counts)\n", "Calls without labels", s.UnlabelledCalls)
	}
	fmt.Fprintln(&b, s.Note)
	return b.String()
}

type Diagnosis struct {
	TotalCalls      int        `json:"total_calls"`
	RawTokens       int        `json:"raw_tokens"`
	DeliveredTokens int        `json:"delivered_tokens"`
	SavedTokens     int        `json:"saved_tokens"`
	Efficiency      Efficiency `json:"efficiency"`
	Suggestions     []string   `json:"suggestions"`
}

func Diagnose(s Summary) Diagnosis {
	e := s.Efficiency
	d := Diagnosis{
		TotalCalls: s.TotalCalls, RawTokens: s.RawTokens, DeliveredTokens: s.CompressedTokens,
		SavedTokens: s.SavedTokens, Efficiency: e, Suggestions: []string{},
	}
	suggest := func(message string) { d.Suggestions = append(d.Suggestions, message) }
	if s.TotalCalls == 0 {
		suggest("Run git status or git diff with the shim enabled to collect local metrics.")
	} else if e.UnlabelledCalls == s.TotalCalls {
		suggest("Run the current shim to collect read labels for future calls.")
	}
	if e.BroadRawRereads.Count > 0 {
		suggest("When only a few files need detail, keep the same options and revisions and append -- <paths> to git --raw diff or git --raw show.")
	} else if e.PartialReviews.Count > 0 {
		suggest("Follow the path hints to inspect omitted or shortened changes when needed.")
	}
	if e.RepeatedReads.Count > 0 {
		suggest("If the repository state is known to be unchanged, consider reusing recent status, log, diff or show output.")
	}
	if e.NegativeSavingsCalls > 0 {
		suggest("Shorter output can use more estimated tokens. Check hgit stats for the breakdown by command.")
	}
	return d
}

func (d Diagnosis) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "HasuGit doctor — %d calls | ~%d raw tokens | ~%d delivered | ~%d saved\n", d.TotalCalls, d.RawTokens, d.DeliveredTokens, d.SavedTokens)
	if d.TotalCalls > 0 {
		fmt.Fprint(&b, d.Efficiency.format())
	}
	for _, suggestion := range d.Suggestions {
		fmt.Fprintln(&b, "-", suggestion)
	}
	return b.String()
}
