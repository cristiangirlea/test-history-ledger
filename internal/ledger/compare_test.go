package ledger

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

const retryPass = "" // a passing retry has no child element

// fourRuns builds runs r1..r4 so that, with r1:r2 as baseline and r3:r4 as
// candidate, each test shows one comparison outcome:
//
//	worse    P P | F F   regressed
//	better   F F | P F   improved
//	same     F P | P F   unchanged
//	flaky    P P | R R   unchanged, more recoveries
//	newtest  . . | P P   insufficient_data (absent from the baseline)
//	skippy   S S | P P   insufficient_data (unknown baseline coverage)
//	thin     P . | P P   insufficient_data with a minimum of 2 runs
func fourRuns(t *testing.T) *Ledger {
	t.Helper()
	return mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(
			tc("worse", "0.1", ""), tc("better", "0.1", failChild), tc("same", "0.1", failChild),
			tc("flaky", "0.1", ""), tc("skippy", "0.1", skipChild), tc("thin", "0.1", ""))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(
			tc("worse", "0.2", ""), tc("better", "0.2", failChild), tc("same", "0.2", ""),
			tc("flaky", "0.2", ""), tc("skippy", "0.2", skipChild))},
		Input{Run: "r3", Attempt: 1, Data: suiteXML(
			tc("worse", "0.3", failChild), tc("better", "0.3", ""), tc("same", "0.3", ""),
			tc("flaky", "0.3", failChild), tc("newtest", "0.3", ""), tc("skippy", "0.3", ""), tc("thin", "0.3", ""))},
		Input{Run: "r3", Attempt: 2, Data: suiteXML(tc("flaky", "0.31", retryPass))},
		Input{Run: "r4", Attempt: 1, Data: suiteXML(
			tc("worse", "0.4", failChild), tc("better", "0.4", failChild), tc("same", "0.4", failChild),
			tc("flaky", "0.4", failChild), tc("newtest", "0.4", ""), tc("skippy", "0.4", ""), tc("thin", "0.4", ""))},
		Input{Run: "r4", Attempt: 2, Data: suiteXML(tc("flaky", "0.41", retryPass))},
	)
}

func runsWindow(from, to string) WindowSpec {
	return WindowSpec{FromRun: from, ToRun: to}
}

func fourRunTimes(t *testing.T) map[string]time.Time {
	t.Helper()
	return map[string]time.Time{"r1": day(t, 1), "r2": day(t, 2), "r3": day(t, 3), "r4": day(t, 4)}
}

func mustCompare(t *testing.T, l *Ledger, opt CompareOptions) *CompareReport {
	t.Helper()
	if opt.MinRuns == 0 {
		opt.MinRuns = DefaultCompareMinRuns
	}
	cr, err := BuildComparison(l, opt)
	if err != nil {
		t.Fatalf("BuildComparison: %v", err)
	}
	return cr
}

func findComparison(t *testing.T, cr *CompareReport, caseName string) TestComparison {
	t.Helper()
	for _, x := range cr.Tests {
		if x.Case == caseName {
			return x
		}
	}
	t.Fatalf("test case %q not found in comparison", caseName)
	return TestComparison{}
}

// renderCompare returns every comparison format keyed by name.
func renderCompare(t *testing.T, cr *CompareReport) map[string]string {
	t.Helper()
	out := make(map[string]string)
	writers := map[string]func(*bytes.Buffer) error{
		"md":   func(b *bytes.Buffer) error { return WriteCompareMarkdown(b, cr) },
		"csv":  func(b *bytes.Buffer) error { return WriteCompareCSV(b, cr) },
		"json": func(b *bytes.Buffer) error { return WriteCompareJSON(b, cr) },
	}
	for name, write := range writers {
		var b bytes.Buffer
		if err := write(&b); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		out[name] = b.String()
	}
	return out
}

func TestComparisonClassifiesEveryOutcome(t *testing.T) {
	cr := mustCompare(t, fourRuns(t), CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r3", "r4")})
	cases := []struct {
		name               string
		change             Change
		recovery           RecoveryChange
		baseSeq, candSeq   string
		baseCov, candCov   Coverage
		baseRate, candRate string
	}{
		{"worse", ChangeRegressed, RecoverySame, "PP", "FF", CoverageSufficient, CoverageSufficient, "0.0000", "1.0000"},
		{"better", ChangeImproved, RecoverySame, "FF", "PF", CoverageSufficient, CoverageSufficient, "1.0000", "0.5000"},
		{"same", ChangeUnchanged, RecoverySame, "FP", "PF", CoverageSufficient, CoverageSufficient, "0.5000", "0.5000"},
		{"flaky", ChangeUnchanged, RecoveryMore, "PP", "RR", CoverageSufficient, CoverageSufficient, "0.0000", "0.0000"},
		{"newtest", ChangeInsufficientData, RecoveryUnknown, "..", "PP", CoverageAbsent, CoverageSufficient, "", "0.0000"},
		{"skippy", ChangeInsufficientData, RecoveryUnknown, "SS", "PP", CoverageUnknown, CoverageSufficient, "", "0.0000"},
		{"thin", ChangeInsufficientData, RecoveryUnknown, "P.", "PP", CoverageInsufficient, CoverageSufficient, "0.0000", "0.0000"},
	}
	for _, c := range cases {
		x := findComparison(t, cr, c.name)
		if x.Change != c.change || x.RecoveryChange != c.recovery {
			t.Errorf("%s: change = %s, recovery = %s; want %s, %s", c.name, x.Change, x.RecoveryChange, c.change, c.recovery)
		}
		if x.Baseline.Sequence != c.baseSeq || x.Candidate.Sequence != c.candSeq {
			t.Errorf("%s: sequences = %s | %s; want %s | %s", c.name, x.Baseline.Sequence, x.Candidate.Sequence, c.baseSeq, c.candSeq)
		}
		if x.Baseline.Coverage != c.baseCov || x.Candidate.Coverage != c.candCov {
			t.Errorf("%s: coverage = %s | %s; want %s | %s", c.name, x.Baseline.Coverage, x.Candidate.Coverage, c.baseCov, c.candCov)
		}
		if x.Baseline.FailureRate != c.baseRate || x.Candidate.FailureRate != c.candRate {
			t.Errorf("%s: failure rates = %q | %q; want %q | %q", c.name, x.Baseline.FailureRate, x.Candidate.FailureRate, c.baseRate, c.candRate)
		}
	}
	want := CompareTotals{Tests: 7, Regressed: 1, Improved: 1, Unchanged: 2, InsufficientData: 3}
	if cr.Totals != want {
		t.Errorf("totals = %+v, want %+v", cr.Totals, want)
	}
}

func TestComparisonRecoveryIsNotAFailedRun(t *testing.T) {
	cr := mustCompare(t, fourRuns(t), CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r3", "r4")})
	c := findComparison(t, cr, "flaky").Candidate
	if c.RunsRecovered != 2 || c.RunsFailed != 0 || c.RunsPassed != 0 || c.FailureRate != "0.0000" {
		t.Errorf("candidate side = %+v, want 2 recovered runs, no failed run and a failure rate of 0", c)
	}
}

func TestComparisonMinimumRunsGate(t *testing.T) {
	l := fourRuns(t)
	windows := CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r3", "r4")}

	one := windows
	one.MinRuns = 1
	if x := findComparison(t, mustCompare(t, l, one), "thin"); x.Change != ChangeUnchanged || x.Baseline.Coverage != CoverageSufficient {
		t.Errorf("minimum 1: thin = %+v, want unchanged with sufficient baseline coverage", x)
	}

	three := windows
	three.MinRuns = 3
	cr := mustCompare(t, l, three)
	if cr.Totals.InsufficientData != cr.Totals.Tests || cr.MinRuns != 3 {
		t.Errorf("minimum 3: totals = %+v, want every test insufficient with two-run windows", cr.Totals)
	}
	if x := findComparison(t, cr, "worse"); x.Baseline.Coverage != CoverageInsufficient || x.Candidate.Coverage != CoverageInsufficient {
		t.Errorf("minimum 3: worse = %+v, want insufficient coverage on both sides", x)
	}
}

func TestComparisonByTimeMatchesComparisonByRunID(t *testing.T) {
	l := fourRuns(t)
	byID := mustCompare(t, l, CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r3", "r4")})
	byTime := mustCompare(t, l, CompareOptions{
		Baseline:  WindowSpec{Since: day(t, 1), Until: day(t, 3)},
		Candidate: WindowSpec{Since: day(t, 3), Until: day(t, 5)},
		RunTimes:  fourRunTimes(t),
	})
	if got := strings.Join(byTime.Baseline.Runs, ",") + "|" + strings.Join(byTime.Candidate.Runs, ","); got != "r1,r2|r3,r4" {
		t.Fatalf("time windows resolved to %s, want r1,r2|r3,r4", got)
	}
	if byTime.Baseline.Kind != "time" || byTime.Baseline.From != "2001-01-01T00:00:00Z" || byTime.Baseline.To != "2001-01-03T00:00:00Z" {
		t.Errorf("baseline window = %+v, want a time window with UTC bounds", byTime.Baseline)
	}
	// The CSV has no window columns, so the two selections must agree exactly.
	if a, b := renderCompare(t, byID)["csv"], renderCompare(t, byTime)["csv"]; a != b {
		t.Errorf("comparison differs between run id and time selection:\n%s\n---\n%s", a, b)
	}
}

func TestComparisonTimeWindowCountsRunsWithoutRecord(t *testing.T) {
	times := fourRunTimes(t)
	delete(times, "r4")
	cr := mustCompare(t, fourRuns(t), CompareOptions{
		Baseline:  WindowSpec{Since: day(t, 1), Until: day(t, 3)},
		Candidate: WindowSpec{Since: day(t, 3), Until: day(t, 5)},
		RunTimes:  times,
	})
	if strings.Join(cr.Candidate.Runs, ",") != "r3" || cr.Candidate.RunsWithoutTime != 1 {
		t.Errorf("candidate window = %+v, want r3 with one run lacking a time", cr.Candidate)
	}
	if x := findComparison(t, cr, "worse"); x.Change != ChangeInsufficientData || x.Candidate.Coverage != CoverageInsufficient {
		t.Errorf("worse = %+v, want insufficient_data with a one-run candidate window", x)
	}
}

func TestComparisonEmptyWindowIsInsufficient(t *testing.T) {
	cr := mustCompare(t, fourRuns(t), CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r8", "r9")})
	if len(cr.Candidate.Runs) != 0 || cr.Totals.InsufficientData != cr.Totals.Tests {
		t.Errorf("candidate = %+v, totals = %+v; want no runs and every test insufficient", cr.Candidate, cr.Totals)
	}
	if x := findComparison(t, cr, "worse"); x.Candidate.Coverage != CoverageAbsent || x.Candidate.Sequence != "" {
		t.Errorf("worse = %+v, want an absent candidate side", x)
	}
	// "newtest" exists only in r3 and r4, so it is in neither window.
	for _, x := range cr.Tests {
		if x.Case == "newtest" {
			t.Error("a test with no result in either window was reported")
		}
	}
}

func TestComparisonRejectsOverlapAndBadWindows(t *testing.T) {
	l := fourRuns(t)
	times := fourRunTimes(t)
	timeWindow := func(from, to int) WindowSpec { return WindowSpec{Since: day(t, from), Until: day(t, to)} }
	cases := []struct {
		name string
		opt  CompareOptions
	}{
		{"run id ranges overlap", CompareOptions{Baseline: runsWindow("r1", "r3"), Candidate: runsWindow("r3", "r4")}},
		{"run id ranges nested", CompareOptions{Baseline: runsWindow("r1", "r4"), Candidate: runsWindow("r2", "r3")}},
		{"same run id range", CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r1", "r2")}},
		{"time ranges overlap", CompareOptions{Baseline: timeWindow(1, 4), Candidate: timeWindow(3, 5), RunTimes: times}},
		{"mixed kinds share a run", CompareOptions{Baseline: runsWindow("r1", "r3"), Candidate: timeWindow(3, 5), RunTimes: times}},
		{"baseline missing", CompareOptions{Candidate: runsWindow("r3", "r4")}},
		{"candidate missing", CompareOptions{Baseline: runsWindow("r1", "r2")}},
		{"open run id range", CompareOptions{Baseline: WindowSpec{FromRun: "r1"}, Candidate: runsWindow("r3", "r4")}},
		{"open time range", CompareOptions{Baseline: WindowSpec{Since: day(t, 1)}, Candidate: runsWindow("r3", "r4"), RunTimes: times}},
		{"both kinds in one window", CompareOptions{Baseline: WindowSpec{FromRun: "r1", ToRun: "r2", Since: day(t, 1), Until: day(t, 3)}, Candidate: runsWindow("r3", "r4"), RunTimes: times}},
		{"reversed run id range", CompareOptions{Baseline: runsWindow("r2", "r1"), Candidate: runsWindow("r3", "r4")}},
		{"reversed time range", CompareOptions{Baseline: timeWindow(3, 1), Candidate: runsWindow("r3", "r4"), RunTimes: times}},
		{"invalid run id", CompareOptions{Baseline: runsWindow("r 1", "r2"), Candidate: runsWindow("r3", "r4")}},
		{"time window without records", CompareOptions{Baseline: timeWindow(1, 3), Candidate: runsWindow("r3", "r4")}},
		{"minimum runs zero", CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r3", "r4"), MinRuns: -1}},
	}
	for _, c := range cases {
		if c.opt.MinRuns == 0 {
			c.opt.MinRuns = DefaultCompareMinRuns
		}
		if _, err := BuildComparison(l, c.opt); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", c.name, err)
		}
	}
}

func TestComparisonAllowsAdjacentAndReversedOrderWindows(t *testing.T) {
	l := fourRuns(t)
	// Adjacent time windows share a boundary instant but no run, because the
	// end of a window is exclusive.
	mustCompare(t, l, CompareOptions{
		Baseline:  WindowSpec{Since: day(t, 1), Until: day(t, 3)},
		Candidate: WindowSpec{Since: day(t, 3), Until: day(t, 5)},
		RunTimes:  fourRunTimes(t),
	})
	// The baseline may come after the candidate; only overlap is rejected.
	cr := mustCompare(t, l, CompareOptions{Baseline: runsWindow("r3", "r4"), Candidate: runsWindow("r1", "r2")})
	if x := findComparison(t, cr, "worse"); x.Change != ChangeImproved {
		t.Errorf("worse with swapped windows = %s, want improved", x.Change)
	}
}

func TestComparisonOutputIsStable(t *testing.T) {
	inputs := []Input{
		{Run: "run-a", Attempt: 1, Data: fixture(t, "run-a-attempt-1.xml")},
		{Run: "run-a", Attempt: 2, Data: fixture(t, "run-a-attempt-2.xml")},
		{Run: "run-b", Attempt: 1, Data: fixture(t, "run-b-attempt-1.xml")},
		{Run: "run-c", Attempt: 1, Data: fixture(t, "run-c-attempt-1.xml")},
		{Run: "run-c", Attempt: 2, Data: fixture(t, "run-c-attempt-2.xml")},
		{Run: "run-d", Attempt: 1, Data: fixture(t, "run-d-attempt-1.xml")},
	}
	reversed := make([]Input, len(inputs))
	for i, in := range inputs {
		reversed[len(inputs)-1-i] = in
	}
	opt := CompareOptions{Baseline: runsWindow("run-a", "run-b"), Candidate: runsWindow("run-c", "run-d")}
	first := renderCompare(t, mustCompare(t, mustBuild(t, inputs...), opt))
	again := renderCompare(t, mustCompare(t, mustBuild(t, inputs...), opt))
	other := renderCompare(t, mustCompare(t, mustBuild(t, reversed...), opt))
	for name := range first {
		if first[name] != again[name] {
			t.Errorf("%s comparison differs between two identical builds", name)
		}
		if first[name] != other[name] {
			t.Errorf("%s comparison depends on input order", name)
		}
		for _, marker := range []string{"SYNTHETIC-", "synthetic-host", "2001-01-0", "TimeoutError"} {
			if strings.Contains(first[name], marker) {
				t.Errorf("%s comparison leaks %q", name, marker)
			}
		}
	}
}
