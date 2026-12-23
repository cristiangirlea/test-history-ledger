package ledger

import (
	"fmt"
	"strings"
	"testing"
)

// attemptsOf builds the inputs of one run in which test "t" has the given
// result in attempts 1, 2, ...: F failed, P passed, S skipped.
func attemptsOf(t *testing.T, run, results string) []Input {
	t.Helper()
	children := map[rune]string{'F': failChild, 'P': "", 'S': skipChild}
	var inputs []Input
	for i, result := range results {
		child, ok := children[result]
		if !ok {
			t.Fatalf("unknown result %q", result)
		}
		// Identical content under two attempts is rejected as a conflicting
		// duplicate, so a second test case keeps every file distinct.
		marker := tc(fmt.Sprintf("marker-%s-%d", run, i+1), "0.1", "")
		inputs = append(inputs, Input{Run: run, Attempt: i + 1, Data: suiteXML(tc("t", "0.1", child), marker)})
	}
	return inputs
}

func TestRunOutcomeKeepsEarlierFailure(t *testing.T) {
	cases := []struct {
		attempts  string
		outcome   string
		final     Status
		recovered bool // the ledger flag, which describes the last attempt
	}{
		{"FS", "F", StatusSkipped, false},
		{"FSS", "F", StatusSkipped, false},
		{"PFS", "F", StatusSkipped, false},
		{"FPFS", "F", StatusSkipped, false},
		{"FPS", "R", StatusSkipped, false},
		{"FSP", "R", StatusPassed, true},
		// Sequences whose outcome is the final status, as before.
		{"FP", "R", StatusPassed, true},
		{"FPF", "F", StatusFailed, false},
		{"SF", "F", StatusFailed, false},
		{"SP", "P", StatusPassed, false},
		{"PS", "S", StatusSkipped, false},
		{"S", "S", StatusSkipped, false},
	}
	for _, c := range cases {
		l := mustBuild(t, attemptsOf(t, "r1", c.attempts)...)
		if x := findTrend(t, mustTrend(t, l, DefaultTrendRuns), "t"); x.Sequence != c.outcome || x.RunsPresent != 1 {
			t.Errorf("%s: trend = %+v, want sequence %s", c.attempts, x, c.outcome)
		}
		if r := findTest(t, l, "t").Runs[0]; r.FinalStatus != c.final || r.RecoveredOnRetry != c.recovered {
			t.Errorf("%s: ledger run = %+v, want final status %s and recovered %t", c.attempts, r, c.final, c.recovered)
		}
	}
}

func TestSkippedRetryDoesNotHideFailureInReports(t *testing.T) {
	var inputs []Input
	for run, results := range map[string]string{"r1": "P", "r2": "P", "r3": "FS", "r4": "FS"} {
		inputs = append(inputs, attemptsOf(t, run, results)...)
	}
	l := mustBuild(t, inputs...)

	x := findTrend(t, mustTrend(t, l, DefaultTrendRuns), "t")
	if x.Trend != TrendRecurringFailure || x.Sequence != "PPFF" || x.RunsFailed != 2 || x.RunsSkipped != 0 {
		t.Errorf("trend = %+v, want recurring_failure PPFF", x)
	}

	cr := mustCompare(t, l, CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r3", "r4")})
	c := findComparison(t, cr, "t")
	if c.Change != ChangeRegressed || c.Candidate.Sequence != "FF" || c.Candidate.FailureRate != "1.0000" || c.Candidate.Coverage != CoverageSufficient {
		t.Errorf("comparison = %+v, want regressed with a candidate failure rate of 1", c)
	}
}

// incompleteRuns has a complete run r1, a run r2 with one unreadable and one
// good file, a run r3 that was supplied only as attempts 2 and 5, and a run r4
// whose only file is unreadable.
func incompleteRuns(t *testing.T) *Ledger {
	t.Helper()
	return mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", ""))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("t", "0.2", ""))},
		Input{Run: "r2", Attempt: 1, Data: []byte("not xml, r2")},
		Input{Run: "r3", Attempt: 2, Data: suiteXML(tc("t", "0.3", ""))},
		Input{Run: "r3", Attempt: 5, Data: suiteXML(tc("t", "0.4", ""))},
		Input{Run: "r4", Attempt: 1, Data: []byte("not xml, r4")},
	)
}

func TestTrendCountsIncompleteEvidence(t *testing.T) {
	l := incompleteRuns(t)
	cases := []struct {
		name string
		opt  TrendOptions
		want IncompleteEvidence
	}{
		{"all runs", TrendOptions{}, IncompleteEvidence{RunsAffected: 3, FilesUnreadable: 2, AttemptsMissing: 3}},
		{"complete run only", TrendOptions{ToRun: "r1"}, IncompleteEvidence{}},
		{"filtered", TrendOptions{FromRun: "r2", ToRun: "r3"}, IncompleteEvidence{RunsAffected: 2, FilesUnreadable: 1, AttemptsMissing: 3}},
		{"bounded to the last run", TrendOptions{MaxRuns: 1}, IncompleteEvidence{RunsAffected: 1, FilesUnreadable: 1}},
	}
	for _, c := range cases {
		if got := mustTrendWith(t, l, c.opt).Window.Incomplete; got != c.want {
			t.Errorf("%s: incomplete evidence = %+v, want %+v", c.name, got, c.want)
		}
	}

	out := renderTrend(t, mustTrend(t, l, DefaultTrendRuns))
	for format, wants := range map[string][]string{
		"md": {
			"| Runs with incomplete evidence | 3 |\n",
			"| Unreadable files | 2 |\n",
			"| Missing attempts | 3 |\n",
		},
		"json": {`"runs_affected": 3`, `"files_unreadable": 2`, `"attempts_missing": 3`},
	} {
		for _, want := range wants {
			if !strings.Contains(out[format], want) {
				t.Errorf("%s trend report is missing %q:\n%s", format, want, out[format])
			}
		}
	}
}

func TestComparisonCountsIncompleteEvidencePerWindow(t *testing.T) {
	cr := mustCompare(t, incompleteRuns(t), CompareOptions{Baseline: runsWindow("r1", "r2"), Candidate: runsWindow("r3", "r4")})
	if want := (IncompleteEvidence{RunsAffected: 1, FilesUnreadable: 1}); cr.Baseline.Incomplete != want {
		t.Errorf("baseline incomplete evidence = %+v, want %+v", cr.Baseline.Incomplete, want)
	}
	if want := (IncompleteEvidence{RunsAffected: 2, FilesUnreadable: 1, AttemptsMissing: 3}); cr.Candidate.Incomplete != want {
		t.Errorf("candidate incomplete evidence = %+v, want %+v", cr.Candidate.Incomplete, want)
	}
	// The counts inform the reader; they do not change the coverage.
	if x := findComparison(t, cr, "t"); x.Baseline.Sequence != "PP" || x.Baseline.Coverage != CoverageSufficient {
		t.Errorf("baseline side = %+v, want PP with sufficient coverage", x.Baseline)
	}

	out := renderCompare(t, cr)
	for format, wants := range map[string][]string{
		"md":   {"| baseline | 1 | 1 | 0 |\n", "| candidate | 2 | 1 | 3 |\n"},
		"json": {`"runs_affected": 1`, `"runs_affected": 2`, `"attempts_missing": 3`},
	} {
		for _, want := range wants {
			if !strings.Contains(out[format], want) {
				t.Errorf("%s comparison is missing %q:\n%s", format, want, out[format])
			}
		}
	}
}
