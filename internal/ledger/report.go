package ledger

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"strconv"
	"strings"
)

// WriteJSON writes the ledger as indented JSON with a fixed key order.
func WriteJSON(w io.Writer, l *Ledger) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(l)
}

// csvHeader is the column layout of the CSV report: one row per test attempt.
var csvHeader = []string{
	"fingerprint", "suite", "class", "case", "params",
	"run", "attempt", "status", "duration_s", "occurrences",
	"run_final_status", "recovered_on_retry",
}

// WriteCSV writes one row per test, run and attempt, with LF line endings.
func WriteCSV(w io.Writer, l *Ledger) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(csvHeader); err != nil {
		return err
	}
	for _, t := range l.Tests {
		for _, r := range t.Runs {
			for _, a := range r.Attempts {
				rec := []string{
					t.Fingerprint,
					csvSafe(t.Suite),
					csvSafe(t.Class),
					csvSafe(t.Case),
					csvSafe(t.Params),
					r.Run,
					strconv.Itoa(a.Attempt),
					string(a.Status),
					a.DurationS,
					strconv.Itoa(a.Occurrences),
					string(r.FinalStatus),
					strconv.FormatBool(r.RecoveredOnRetry),
				}
				if err := cw.Write(rec); err != nil {
					return err
				}
			}
		}
	}
	cw.Flush()
	return cw.Error()
}

// csvSafe prefixes a single quote to values that a spreadsheet would
// otherwise evaluate as a formula. Test names come from untrusted XML.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteMarkdown writes the ledger as GitHub-flavoured Markdown tables.
func WriteMarkdown(w io.Writer, l *Ledger) error {
	var b strings.Builder
	row := func(cells ...string) {
		b.WriteString("| ")
		b.WriteString(strings.Join(cells, " | "))
		b.WriteString(" |\n")
	}
	header := func(cells ...string) {
		row(cells...)
		sep := make([]string, len(cells))
		for i := range sep {
			sep[i] = "---"
		}
		row(sep...)
	}
	n := strconv.Itoa
	tot := l.Totals

	b.WriteString("# Test History Ledger\n\n## Summary\n\n")
	header("Metric", "Value")
	row("Runs", n(tot.Runs))
	row("Attempts", n(tot.Attempts))
	row("Tests", n(tot.Tests))
	row("Files ingested", n(tot.FilesIngested))
	row("Duplicate files ignored", n(tot.FilesDuplicateIgnored))
	row("Unreadable files", n(tot.FilesUnreadable))
	row("Attempt results: failed", n(tot.Results.Failed))
	row("Attempt results: passed", n(tot.Results.Passed))
	row("Attempt results: skipped", n(tot.Results.Skipped))
	row("Attempt results: unknown", n(tot.Results.Unknown))
	row("Pass rate", mdRate(tot.PassRate))
	row("Recovered on retry", n(tot.RecoveredOnRetry))

	b.WriteString("\n## Attempts\n\n")
	header("Run", "Attempt", "Files ingested", "Duplicate files ignored", "Unreadable files",
		"Failed", "Passed", "Skipped", "Unknown")
	for _, r := range l.Runs {
		for _, a := range r.Attempts {
			row(mdEscape(r.Run), n(a.Attempt), n(a.FilesIngested), n(a.FilesDuplicateIgnored), n(a.FilesUnreadable),
				n(a.Results.Failed), n(a.Results.Passed), n(a.Results.Skipped), n(a.Results.Unknown))
		}
	}

	b.WriteString("\n## Tests\n\n")
	header("Fingerprint", "Suite", "Class", "Case", "Params",
		"Failed", "Passed", "Skipped", "Unknown", "Pass rate", "Runs recovered on retry")
	for _, t := range l.Tests {
		row(t.Fingerprint, mdEscape(t.Suite), mdEscape(t.Class), mdEscape(t.Case), mdEscape(t.Params),
			n(t.Results.Failed), n(t.Results.Passed), n(t.Results.Skipped), n(t.Results.Unknown),
			mdRate(t.PassRate), n(t.RunsRecoveredOnRetry))
	}

	b.WriteString("\n## Attempt history\n\n")
	header("Fingerprint", "Run", "Attempt", "Status", "Duration (s)", "Occurrences",
		"Run final status", "Recovered on retry")
	for _, t := range l.Tests {
		for _, r := range t.Runs {
			for _, a := range r.Attempts {
				row(t.Fingerprint, mdEscape(r.Run), n(a.Attempt), string(a.Status), a.DurationS, n(a.Occurrences),
					string(r.FinalStatus), yesNo(r.RecoveredOnRetry))
			}
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}

func mdRate(rate string) string {
	if rate == "" {
		return "n/a"
	}
	return rate
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// mdEscape neutralises Markdown and HTML syntax in untrusted identity text so
// a test name cannot break a table or inject markup.
func mdEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x20 || r == 0x7f:
			b.WriteByte(' ')
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case strings.ContainsRune("\\`*_[]|~", r):
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
