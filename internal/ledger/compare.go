package ledger

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// CompareSchema identifies the comparison report layout emitted by this version.
const CompareSchema = "test-history-ledger/compare/v2"

// DefaultCompareMinRuns is the default number of decisive runs a test needs
// in each window before its failure rates are compared.
const DefaultCompareMinRuns = 2

// Coverage says how much evidence one window holds for one test. A run is
// decisive for a test when the test passed, was recovered on retry or failed
// in it; skipped and unknown runs are not decisive.
type Coverage string

const (
	// CoverageSufficient: at least the minimum number of decisive runs.
	CoverageSufficient Coverage = "sufficient"
	// CoverageInsufficient: some decisive runs, but fewer than the minimum.
	CoverageInsufficient Coverage = "insufficient"
	// CoverageUnknown: present in the window, but only skipped or unknown.
	CoverageUnknown Coverage = "unknown"
	// CoverageAbsent: no result in any run of the window.
	CoverageAbsent Coverage = "absent"
)

// Change is the direction of a test's failure rate from baseline to candidate.
type Change string

const (
	// ChangeRegressed: a larger share of decisive runs failed.
	ChangeRegressed Change = "regressed"
	// ChangeImproved: a smaller share of decisive runs failed.
	ChangeImproved Change = "improved"
	// ChangeUnchanged: the same share of decisive runs failed.
	ChangeUnchanged Change = "unchanged"
	// ChangeInsufficientData: at least one window lacks sufficient coverage.
	ChangeInsufficientData Change = "insufficient_data"
)

// RecoveryChange is the direction of a test's recovered-on-retry rate.
type RecoveryChange string

const (
	RecoveryMore    RecoveryChange = "more"
	RecoveryFewer   RecoveryChange = "fewer"
	RecoverySame    RecoveryChange = "same"
	RecoveryUnknown RecoveryChange = "unknown"
)

// WindowSpec selects one comparison window explicitly, either by run id
// (FromRun and ToRun, both inclusive, byte order) or by time (Since
// inclusive, Until exclusive). Exactly one of the two pairs must be set, and
// both of its ends are required.
type WindowSpec struct {
	FromRun string
	ToRun   string
	Since   time.Time
	Until   time.Time
}

// CompareOptions configures BuildComparison.
type CompareOptions struct {
	Baseline  WindowSpec
	Candidate WindowSpec
	// MinRuns is the number of decisive runs a test needs in each window.
	MinRuns int
	// RunTimes maps run ids to explicitly recorded times, as returned by
	// ParseRunRecords. It is required by windows selected by time.
	RunTimes map[string]time.Time
}

// CompareWindow describes one resolved window.
type CompareWindow struct {
	// Kind is "runs" or "time".
	Kind string `json:"kind"`
	// From and To are run ids, or times normalised to UTC.
	From            string   `json:"from"`
	To              string   `json:"to"`
	Runs            []string `json:"runs"`
	RunsWithoutTime int      `json:"runs_without_time"`
	// Incomplete covers the runs of this window only.
	Incomplete IncompleteEvidence `json:"incomplete_evidence"`
}

// CompareSide is one test's evidence in one window.
type CompareSide struct {
	Coverage Coverage `json:"coverage"`
	RunTally
	// FailureRate is failed runs over decisive runs with four decimals, or
	// empty when the window has no decisive run for the test.
	FailureRate string `json:"failure_rate"`
}

// TestComparison compares one test between the two windows.
type TestComparison struct {
	Fingerprint    string         `json:"fingerprint"`
	Suite          string         `json:"suite"`
	Class          string         `json:"class"`
	Case           string         `json:"case"`
	Params         string         `json:"params"`
	Change         Change         `json:"change"`
	RecoveryChange RecoveryChange `json:"recovery_change"`
	Baseline       CompareSide    `json:"baseline"`
	Candidate      CompareSide    `json:"candidate"`
}

// CompareTotals counts tests per change.
type CompareTotals struct {
	Tests            int `json:"tests"`
	Regressed        int `json:"regressed"`
	Improved         int `json:"improved"`
	Unchanged        int `json:"unchanged"`
	InsufficientData int `json:"insufficient_data"`
}

// CompareReport compares every test between two non-overlapping windows.
type CompareReport struct {
	Schema    string           `json:"schema"`
	MinRuns   int              `json:"min_runs"`
	Baseline  CompareWindow    `json:"baseline"`
	Candidate CompareWindow    `json:"candidate"`
	Totals    CompareTotals    `json:"totals"`
	Tests     []TestComparison `json:"tests"`
}

// BuildComparison compares failure rates between two explicitly selected
// windows of runs.
//
// As in the trend report, each run counts once per test and a run is
// recovered, failed, passed, skipped or unknown as a whole. A recovered run
// is decisive but is not a failed run, so a test that starts to need retries
// keeps its failure rate and shows up under RecoveryChange instead.
//
// The failure rate of a window is failed runs over decisive runs. Rates are
// compared exactly, with integer arithmetic, and only when both windows have
// at least MinRuns decisive runs for the test; otherwise the change is
// insufficient_data and each side states its coverage. This is a plain rate
// comparison, not a statistical significance test.
//
// The windows must not overlap: two run id ranges or two time ranges that
// intersect are rejected, and so is any pair of windows that resolves to a
// shared run. Tests with no result in either window are omitted.
func BuildComparison(l *Ledger, opt CompareOptions) (*CompareReport, error) {
	if opt.MinRuns < 1 || opt.MinRuns > MaxTrendRuns {
		return nil, fmt.Errorf("%w: comparison minimum runs must be between 1 and %d", ErrInvalidInput, MaxTrendRuns)
	}
	baseline, err := resolveWindow("baseline", l.Runs, opt.Baseline, opt.RunTimes)
	if err != nil {
		return nil, err
	}
	candidate, err := resolveWindow("candidate", l.Runs, opt.Candidate, opt.RunTimes)
	if err != nil {
		return nil, err
	}
	if specsOverlap(opt.Baseline, opt.Candidate) {
		return nil, fmt.Errorf("%w: baseline and candidate windows overlap", ErrInvalidInput)
	}
	basePos := positions(baseline.Runs)
	candPos := positions(candidate.Runs)
	for _, run := range candidate.Runs {
		if _, shared := basePos[run]; shared {
			return nil, fmt.Errorf("%w: run %q is in both the baseline and the candidate window", ErrInvalidInput, run)
		}
	}

	baseline.Incomplete = incompleteEvidence(l.Runs, basePos)
	candidate.Incomplete = incompleteEvidence(l.Runs, candPos)

	cr := &CompareReport{
		Schema:    CompareSchema,
		MinRuns:   opt.MinRuns,
		Baseline:  baseline,
		Candidate: candidate,
		Tests:     []TestComparison{},
	}
	for _, t := range l.Tests {
		tc := TestComparison{
			Fingerprint: t.Fingerprint,
			Suite:       t.Suite,
			Class:       t.Class,
			Case:        t.Case,
			Params:      t.Params,
			Baseline:    compareSide(t, basePos, opt.MinRuns),
			Candidate:   compareSide(t, candPos, opt.MinRuns),
		}
		if tc.Baseline.RunsPresent == 0 && tc.Candidate.RunsPresent == 0 {
			continue
		}
		tc.Change, tc.RecoveryChange = compareSides(tc.Baseline, tc.Candidate)
		switch tc.Change {
		case ChangeRegressed:
			cr.Totals.Regressed++
		case ChangeImproved:
			cr.Totals.Improved++
		case ChangeUnchanged:
			cr.Totals.Unchanged++
		default:
			cr.Totals.InsufficientData++
		}
		cr.Tests = append(cr.Tests, tc)
	}
	cr.Totals.Tests = len(cr.Tests)
	return cr, nil
}

// resolveWindow validates one window spec and resolves it to run ids.
func resolveWindow(name string, runs []RunSummary, spec WindowSpec, runTimes map[string]time.Time) (CompareWindow, error) {
	byID := spec.FromRun != "" || spec.ToRun != ""
	byTime := !spec.Since.IsZero() || !spec.Until.IsZero()
	switch {
	case !byID && !byTime:
		return CompareWindow{}, fmt.Errorf("%w: %s window is not selected", ErrInvalidInput, name)
	case byID && byTime:
		return CompareWindow{}, fmt.Errorf("%w: %s window must be selected by run ids or by time, not both", ErrInvalidInput, name)
	case byID && (spec.FromRun == "" || spec.ToRun == ""):
		return CompareWindow{}, fmt.Errorf("%w: %s window needs both a first and a last run id", ErrInvalidInput, name)
	case byTime && (spec.Since.IsZero() || spec.Until.IsZero()):
		return CompareWindow{}, fmt.Errorf("%w: %s window needs both a start and an end time", ErrInvalidInput, name)
	}

	names, filter, err := selectRuns(runs, TrendOptions{
		FromRun:  spec.FromRun,
		ToRun:    spec.ToRun,
		Since:    spec.Since,
		Until:    spec.Until,
		RunTimes: runTimes,
	})
	if err != nil {
		return CompareWindow{}, fmt.Errorf("%s window: %w", name, err)
	}
	if len(names) > MaxTrendRuns {
		return CompareWindow{}, fmt.Errorf("%w: %s window holds more than %d runs", ErrInvalidInput, name, MaxTrendRuns)
	}

	w := CompareWindow{Kind: "runs", From: spec.FromRun, To: spec.ToRun, Runs: names, RunsWithoutTime: filter.RunsWithoutTime}
	if byTime {
		w.Kind, w.From, w.To = "time", filter.Since, filter.Until
	}
	return w, nil
}

// specsOverlap reports whether two specs of the same kind intersect. Windows
// of different kinds are checked through their resolved runs instead.
func specsOverlap(a, b WindowSpec) bool {
	if a.FromRun != "" && b.FromRun != "" {
		return a.FromRun <= b.ToRun && b.FromRun <= a.ToRun
	}
	if !a.Since.IsZero() && !b.Since.IsZero() {
		return a.Since.Before(b.Until) && b.Since.Before(a.Until)
	}
	return false
}

// compareSide tallies one test over the runs of one window and rates its coverage.
func compareSide(t Test, pos map[string]int, minRuns int) CompareSide {
	s := CompareSide{RunTally: tallyRuns(t, pos)}
	decisive := s.decisive()
	switch {
	case s.RunsPresent == 0:
		s.Coverage = CoverageAbsent
	case decisive == 0:
		s.Coverage = CoverageUnknown
	case decisive < minRuns:
		s.Coverage = CoverageInsufficient
	default:
		s.Coverage = CoverageSufficient
	}
	// passRate(a, b) is a/(a+b), so this is failed/decisive.
	s.FailureRate = passRate(s.RunsFailed, decisive-s.RunsFailed)
	return s
}

// compareSides compares two rates exactly by cross-multiplication.
func compareSides(b, c CompareSide) (Change, RecoveryChange) {
	if b.Coverage != CoverageSufficient || c.Coverage != CoverageSufficient {
		return ChangeInsufficientData, RecoveryUnknown
	}
	bd, cd := b.decisive(), c.decisive()

	change := ChangeUnchanged
	switch candidate, baseline := c.RunsFailed*bd, b.RunsFailed*cd; {
	case candidate > baseline:
		change = ChangeRegressed
	case candidate < baseline:
		change = ChangeImproved
	}

	recovery := RecoverySame
	switch candidate, baseline := c.RunsRecovered*bd, b.RunsRecovered*cd; {
	case candidate > baseline:
		recovery = RecoveryMore
	case candidate < baseline:
		recovery = RecoveryFewer
	}
	return change, recovery
}

// WriteCompareJSON writes the comparison as indented JSON with a fixed key order.
func WriteCompareJSON(w io.Writer, cr *CompareReport) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(cr)
}

var compareSideColumns = []string{
	"coverage", "sequence", "runs_present", "runs_passed", "runs_recovered",
	"runs_failed", "runs_skipped", "runs_unknown", "failure_rate",
}

func compareSideRecord(s CompareSide) []string {
	n := strconv.Itoa
	return []string{
		string(s.Coverage), s.Sequence, n(s.RunsPresent), n(s.RunsPassed), n(s.RunsRecovered),
		n(s.RunsFailed), n(s.RunsSkipped), n(s.RunsUnknown), s.FailureRate,
	}
}

// WriteCompareCSV writes one row per test with LF line endings.
func WriteCompareCSV(w io.Writer, cr *CompareReport) error {
	header := []string{"fingerprint", "suite", "class", "case", "params", "change", "recovery_change"}
	for _, side := range []string{"baseline_", "candidate_"} {
		for _, col := range compareSideColumns {
			header = append(header, side+col)
		}
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, t := range cr.Tests {
		rec := []string{
			t.Fingerprint,
			csvSafe(t.Suite),
			csvSafe(t.Class),
			csvSafe(t.Case),
			csvSafe(t.Params),
			string(t.Change),
			string(t.RecoveryChange),
		}
		rec = append(rec, compareSideRecord(t.Baseline)...)
		rec = append(rec, compareSideRecord(t.Candidate)...)
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

const compareLegend = "Sequence shows one character per run of the window, in run order: " +
	"P passed, R recovered on retry, F failed, S skipped, U unknown, . not present. " +
	"Failed shows failed runs out of passed, recovered and failed runs."

// WriteCompareMarkdown writes the comparison as GitHub-flavoured Markdown tables.
func WriteCompareMarkdown(w io.Writer, cr *CompareReport) error {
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
	windowRow := func(name string, cw CompareWindow) {
		runs := make([]string, len(cw.Runs))
		for i, r := range cw.Runs {
			runs[i] = mdEscape(r)
		}
		row(name, cw.Kind, mdEscape(cw.From), mdEscape(cw.To), n(len(cw.Runs)), n(cw.RunsWithoutTime), strings.Join(runs, ", "))
	}
	side := func(s CompareSide) []string {
		return []string{
			string(s.Coverage), s.Sequence, n(s.RunsFailed) + "/" + n(s.decisive()), mdRate(s.FailureRate),
		}
	}

	b.WriteString("# Test History Comparison\n\n## Windows\n\n")
	header("Window", "Selected by", "From", "To", "Runs", "Runs without a time record", "Run order")
	windowRow("baseline", cr.Baseline)
	windowRow("candidate", cr.Candidate)

	b.WriteString("\n## Incomplete evidence\n\n")
	header("Window", "Runs with incomplete evidence", "Unreadable files", "Missing attempts")
	incompleteRow := func(name string, e IncompleteEvidence) {
		row(name, n(e.RunsAffected), n(e.FilesUnreadable), n(e.AttemptsMissing))
	}
	incompleteRow("baseline", cr.Baseline.Incomplete)
	incompleteRow("candidate", cr.Candidate.Incomplete)

	b.WriteString("\n## Summary\n\n")
	header("Metric", "Value")
	row("Minimum runs per window", n(cr.MinRuns))
	row("Tests", n(cr.Totals.Tests))
	row(mdEscape(string(ChangeRegressed)), n(cr.Totals.Regressed))
	row(mdEscape(string(ChangeImproved)), n(cr.Totals.Improved))
	row(mdEscape(string(ChangeUnchanged)), n(cr.Totals.Unchanged))
	row(mdEscape(string(ChangeInsufficientData)), n(cr.Totals.InsufficientData))

	b.WriteString("\n## Tests\n\n")
	b.WriteString(compareLegend)
	b.WriteString("\n\n")
	header("Fingerprint", "Suite", "Class", "Case", "Params", "Change", "Recovery change",
		"Baseline coverage", "Baseline sequence", "Baseline failed", "Baseline failure rate",
		"Candidate coverage", "Candidate sequence", "Candidate failed", "Candidate failure rate")
	for _, t := range cr.Tests {
		cells := []string{
			t.Fingerprint, mdEscape(t.Suite), mdEscape(t.Class), mdEscape(t.Case), mdEscape(t.Params),
			mdEscape(string(t.Change)), string(t.RecoveryChange),
		}
		cells = append(cells, side(t.Baseline)...)
		cells = append(cells, side(t.Candidate)...)
		row(cells...)
	}

	_, err := io.WriteString(w, b.String())
	return err
}
