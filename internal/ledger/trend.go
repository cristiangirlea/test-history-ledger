package ledger

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// TrendSchema identifies the trend report layout emitted by this version.
const TrendSchema = "test-history-ledger/trend/v2"

const (
	// DefaultTrendRuns is the default size of the trend window.
	DefaultTrendRuns = 20
	// MaxTrendRuns is the largest accepted trend window.
	MaxTrendRuns = 1000
)

// Trend classifies one test across the independent runs of a window.
type Trend string

// Trends, in classification priority order: the first matching rule wins.
const (
	// TrendRecurringFailure: two or more failed runs.
	TrendRecurringFailure Trend = "recurring_failure"
	// TrendRecurringRecovery: the test was recovered on retry in two or more runs.
	TrendRecurringRecovery Trend = "recurring_recovery"
	// TrendFailedOnce: exactly one failed run.
	TrendFailedOnce Trend = "failed_once"
	// TrendRecoveredOnce: the test was recovered on retry in exactly one run.
	TrendRecoveredOnce Trend = "recovered_once"
	// TrendStablePass: at least one passed run, and no failed or recovered run.
	TrendStablePass Trend = "stable_pass"
	// TrendNoSignal: only skipped or unknown runs in the window.
	TrendNoSignal Trend = "no_signal"
)

// TrendWindow describes which runs a trend report covers.
type TrendWindow struct {
	MaxRuns        int      `json:"max_runs"`
	RunsAvailable  int      `json:"runs_available"`
	RunsConsidered int      `json:"runs_considered"`
	Runs           []string `json:"runs"`
	// Incomplete covers the considered runs only.
	Incomplete IncompleteEvidence `json:"incomplete_evidence"`
	Filter     *TrendFilter       `json:"filter,omitempty"`
}

// TrendTotals counts tests per trend.
type TrendTotals struct {
	Tests             int `json:"tests"`
	RecurringFailure  int `json:"recurring_failure"`
	RecurringRecovery int `json:"recurring_recovery"`
	FailedOnce        int `json:"failed_once"`
	RecoveredOnce     int `json:"recovered_once"`
	StablePass        int `json:"stable_pass"`
	NoSignal          int `json:"no_signal"`
}

// TestTrend is the trend of one test inside the window.
type TestTrend struct {
	Fingerprint string `json:"fingerprint"`
	Suite       string `json:"suite"`
	Class       string `json:"class"`
	Case        string `json:"case"`
	Params      string `json:"params"`
	Trend       Trend  `json:"trend"`
	RunTally
}

// TrendReport summarises every test across a bounded window of runs.
type TrendReport struct {
	Schema string      `json:"schema"`
	Window TrendWindow `json:"window"`
	Totals TrendTotals `json:"totals"`
	Tests  []TestTrend `json:"tests"`
}

// BuildTrend derives a trend report from a ledger.
//
// The window is the last maxRuns runs in run id order (byte order); the tool
// has no notion of time, so run ids should sort in the order the runs
// happened. Each run counts once per test, whatever its number of attempts:
//
//   - recovered: an attempt failed and the last passed or failed attempt passed
//   - failed:    the last passed or failed attempt failed
//   - passed, skipped, unknown: the last recorded attempt, with no failed attempt
//
// A skipped attempt after a failed one therefore never hides the failure.
//
// A failure in one run followed by a pass in another run is one failed run
// and one passed run; it is never counted as a recovery. Tests with no result
// in the window are omitted.
func BuildTrend(l *Ledger, maxRuns int) (*TrendReport, error) {
	return BuildTrendWithOptions(l, TrendOptions{MaxRuns: maxRuns})
}

// BuildTrendWithOptions is BuildTrend with run id and time filters. Filters
// are applied first; the window is then the last MaxRuns matching runs. With
// only MaxRuns set the result is identical to BuildTrend.
func BuildTrendWithOptions(l *Ledger, opt TrendOptions) (*TrendReport, error) {
	if opt.MaxRuns < 1 || opt.MaxRuns > MaxTrendRuns {
		return nil, fmt.Errorf("%w: trend window must be between 1 and %d runs", ErrInvalidInput, MaxTrendRuns)
	}
	matched, filter, err := selectRuns(l.Runs, opt)
	if err != nil {
		return nil, err
	}

	first := 0
	if len(matched) > opt.MaxRuns {
		first = len(matched) - opt.MaxRuns
	}
	window := matched[first:]
	pos := positions(window)

	tr := &TrendReport{
		Schema: TrendSchema,
		Window: TrendWindow{
			MaxRuns:        opt.MaxRuns,
			RunsAvailable:  len(l.Runs),
			RunsConsidered: len(window),
			Runs:           append([]string{}, window...),
			Incomplete:     incompleteEvidence(l.Runs, pos),
			Filter:         filter,
		},
		Tests: []TestTrend{},
	}

	for _, t := range l.Tests {
		tt := TestTrend{
			Fingerprint: t.Fingerprint,
			Suite:       t.Suite,
			Class:       t.Class,
			Case:        t.Case,
			Params:      t.Params,
			RunTally:    tallyRuns(t, pos),
		}
		if tt.RunsPresent == 0 {
			continue
		}
		tt.Trend = classifyTrend(tt.RunsFailed, tt.RunsRecovered, tt.RunsPassed)
		tr.Totals.add(tt.Trend)
		tr.Tests = append(tr.Tests, tt)
	}
	tr.Totals.Tests = len(tr.Tests)
	return tr, nil
}

func classifyTrend(failed, recovered, passed int) Trend {
	switch {
	case failed >= 2:
		return TrendRecurringFailure
	case recovered >= 2:
		return TrendRecurringRecovery
	case failed == 1:
		return TrendFailedOnce
	case recovered == 1:
		return TrendRecoveredOnce
	case passed >= 1:
		return TrendStablePass
	default:
		return TrendNoSignal
	}
}

func (t *TrendTotals) add(trend Trend) {
	switch trend {
	case TrendRecurringFailure:
		t.RecurringFailure++
	case TrendRecurringRecovery:
		t.RecurringRecovery++
	case TrendFailedOnce:
		t.FailedOnce++
	case TrendRecoveredOnce:
		t.RecoveredOnce++
	case TrendStablePass:
		t.StablePass++
	default:
		t.NoSignal++
	}
}

// WriteTrendJSON writes the trend report as indented JSON with a fixed key order.
func WriteTrendJSON(w io.Writer, tr *TrendReport) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(tr)
}

var trendCSVHeader = []string{
	"fingerprint", "suite", "class", "case", "params",
	"trend", "sequence", "runs_present", "runs_passed", "runs_recovered",
	"runs_failed", "runs_skipped", "runs_unknown",
}

// WriteTrendCSV writes one row per test with LF line endings.
func WriteTrendCSV(w io.Writer, tr *TrendReport) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(trendCSVHeader); err != nil {
		return err
	}
	n := strconv.Itoa
	for _, t := range tr.Tests {
		rec := []string{
			t.Fingerprint,
			csvSafe(t.Suite),
			csvSafe(t.Class),
			csvSafe(t.Case),
			csvSafe(t.Params),
			string(t.Trend),
			t.Sequence,
			n(t.RunsPresent),
			n(t.RunsPassed),
			n(t.RunsRecovered),
			n(t.RunsFailed),
			n(t.RunsSkipped),
			n(t.RunsUnknown),
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func mdFilterValue(v string) string {
	if v == "" {
		return "any"
	}
	return mdEscape(v)
}

const trendLegend = "Sequence shows one character per considered run, in run order: " +
	"P passed, R recovered on retry, F failed, S skipped, U unknown, . not present."

// WriteTrendMarkdown writes the trend report as GitHub-flavoured Markdown tables.
func WriteTrendMarkdown(w io.Writer, tr *TrendReport) error {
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

	runs := make([]string, len(tr.Window.Runs))
	for i, r := range tr.Window.Runs {
		runs[i] = mdEscape(r)
	}

	b.WriteString("# Test History Trend\n\n## Window\n\n")
	header("Metric", "Value")
	row("Maximum runs", n(tr.Window.MaxRuns))
	row("Runs available", n(tr.Window.RunsAvailable))
	row("Runs considered", n(tr.Window.RunsConsidered))
	row("Run order", strings.Join(runs, ", "))
	row("Runs with incomplete evidence", n(tr.Window.Incomplete.RunsAffected))
	row("Unreadable files", n(tr.Window.Incomplete.FilesUnreadable))
	row("Missing attempts", n(tr.Window.Incomplete.AttemptsMissing))
	if f := tr.Window.Filter; f != nil {
		row("Filter: from run", mdFilterValue(f.FromRun))
		row("Filter: to run", mdFilterValue(f.ToRun))
		row("Filter: since", mdFilterValue(f.Since))
		row("Filter: until", mdFilterValue(f.Until))
		row("Runs matching filter", n(f.RunsMatched))
		row("Runs without a time record", n(f.RunsWithoutTime))
	}

	b.WriteString("\n## Summary\n\n")
	header("Trend", "Tests")
	row(mdEscape(string(TrendRecurringFailure)), n(tr.Totals.RecurringFailure))
	row(mdEscape(string(TrendRecurringRecovery)), n(tr.Totals.RecurringRecovery))
	row(mdEscape(string(TrendFailedOnce)), n(tr.Totals.FailedOnce))
	row(mdEscape(string(TrendRecoveredOnce)), n(tr.Totals.RecoveredOnce))
	row(mdEscape(string(TrendStablePass)), n(tr.Totals.StablePass))
	row(mdEscape(string(TrendNoSignal)), n(tr.Totals.NoSignal))

	b.WriteString("\n## Tests\n\n")
	b.WriteString(trendLegend)
	b.WriteString("\n\n")
	header("Fingerprint", "Suite", "Class", "Case", "Params", "Trend", "Sequence",
		"Runs present", "Passed", "Recovered", "Failed", "Skipped", "Unknown")
	for _, t := range tr.Tests {
		row(t.Fingerprint, mdEscape(t.Suite), mdEscape(t.Class), mdEscape(t.Case), mdEscape(t.Params),
			mdEscape(string(t.Trend)), t.Sequence,
			n(t.RunsPresent), n(t.RunsPassed), n(t.RunsRecovered), n(t.RunsFailed), n(t.RunsSkipped), n(t.RunsUnknown))
	}

	_, err := io.WriteString(w, b.String())
	return err
}
