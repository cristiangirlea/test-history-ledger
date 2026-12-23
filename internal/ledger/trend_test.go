package ledger

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func mustTrend(t *testing.T, l *Ledger, maxRuns int) *TrendReport {
	t.Helper()
	tr, err := BuildTrend(l, maxRuns)
	if err != nil {
		t.Fatalf("BuildTrend: %v", err)
	}
	return tr
}

func findTrend(t *testing.T, tr *TrendReport, caseName string) TestTrend {
	t.Helper()
	for _, x := range tr.Tests {
		if x.Case == caseName {
			return x
		}
	}
	t.Fatalf("test case %q not found in trend report", caseName)
	return TestTrend{}
}

// renderTrend returns every trend report format keyed by name.
func renderTrend(t *testing.T, tr *TrendReport) map[string]string {
	t.Helper()
	out := make(map[string]string)
	writers := map[string]func(*bytes.Buffer) error{
		"md":   func(b *bytes.Buffer) error { return WriteTrendMarkdown(b, tr) },
		"csv":  func(b *bytes.Buffer) error { return WriteTrendCSV(b, tr) },
		"json": func(b *bytes.Buffer) error { return WriteTrendJSON(b, tr) },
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

func TestTrendDistinguishesRecoveryFromRecurringFailure(t *testing.T) {
	// In both runs "flaky" fails and passes on retry, "broken" fails on every
	// attempt and "ok" passes first time.
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("flaky", "0.1", failChild), tc("broken", "0.1", failChild), tc("ok", "0.1", ""))},
		Input{Run: "r1", Attempt: 2, Data: suiteXML(tc("flaky", "0.2", ""), tc("broken", "0.2", failChild))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("flaky", "0.3", failChild), tc("broken", "0.3", failChild), tc("ok", "0.3", ""))},
		Input{Run: "r2", Attempt: 2, Data: suiteXML(tc("flaky", "0.4", ""), tc("broken", "0.4", failChild))},
	)
	tr := mustTrend(t, l, DefaultTrendRuns)

	flaky := findTrend(t, tr, "flaky")
	if flaky.Trend != TrendRecurringRecovery || flaky.Sequence != "RR" || flaky.RunsRecovered != 2 || flaky.RunsFailed != 0 {
		t.Errorf("flaky = %+v, want recurring_recovery RR with 2 recovered and 0 failed runs", flaky)
	}
	broken := findTrend(t, tr, "broken")
	if broken.Trend != TrendRecurringFailure || broken.Sequence != "FF" || broken.RunsFailed != 2 || broken.RunsRecovered != 0 {
		t.Errorf("broken = %+v, want recurring_failure FF with 2 failed and 0 recovered runs", broken)
	}
	ok := findTrend(t, tr, "ok")
	if ok.Trend != TrendStablePass || ok.Sequence != "PP" || ok.RunsPassed != 2 {
		t.Errorf("ok = %+v, want stable_pass PP with 2 passed runs", ok)
	}
	want := TrendTotals{Tests: 3, RecurringFailure: 1, RecurringRecovery: 1, StablePass: 1}
	if tr.Totals != want {
		t.Errorf("totals = %+v, want %+v", tr.Totals, want)
	}
}

func TestTrendIndependentFailThenPassIsNotRecovery(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", failChild))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("t", "0.2", ""))},
	)
	x := findTrend(t, mustTrend(t, l, DefaultTrendRuns), "t")
	if x.Trend != TrendFailedOnce || x.Sequence != "FP" || x.RunsRecovered != 0 || x.RunsFailed != 1 || x.RunsPassed != 1 {
		t.Errorf("trend = %+v, want failed_once FP with no recovered run", x)
	}
}

func TestTrendSingleRecovery(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", failChild))},
		Input{Run: "r1", Attempt: 2, Data: suiteXML(tc("t", "0.2", ""))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("t", "0.3", ""))},
	)
	x := findTrend(t, mustTrend(t, l, DefaultTrendRuns), "t")
	if x.Trend != TrendRecoveredOnce || x.Sequence != "RP" || x.RunsRecovered != 1 || x.RunsFailed != 0 {
		t.Errorf("trend = %+v, want recovered_once RP", x)
	}
}

func TestTrendWindowIsBounded(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", failChild))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("t", "0.2", failChild))},
		Input{Run: "r3", Attempt: 1, Data: suiteXML(tc("t", "0.3", ""))},
	)

	full := mustTrend(t, l, 3)
	if x := findTrend(t, full, "t"); x.Trend != TrendRecurringFailure || x.Sequence != "FFP" {
		t.Errorf("full window trend = %+v, want recurring_failure FFP", x)
	}

	last2 := mustTrend(t, l, 2)
	w := last2.Window
	if w.MaxRuns != 2 || w.RunsAvailable != 3 || w.RunsConsidered != 2 || strings.Join(w.Runs, ",") != "r2,r3" {
		t.Errorf("window = %+v, want the last two of three runs", w)
	}
	if x := findTrend(t, last2, "t"); x.Trend != TrendFailedOnce || x.Sequence != "FP" || x.RunsPresent != 2 {
		t.Errorf("bounded trend = %+v, want failed_once FP", x)
	}
}

func TestTrendMarksAbsentRunsAndOmitsTestsOutsideWindow(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("a", "0.1", ""), tc("b", "0.1", ""))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("a", "0.2", ""))},
		Input{Run: "r3", Attempt: 1, Data: suiteXML(tc("a", "0.3", ""))},
	)

	full := mustTrend(t, l, 3)
	if b := findTrend(t, full, "b"); b.Sequence != "P.." || b.RunsPresent != 1 || b.Trend != TrendStablePass {
		t.Errorf("b = %+v, want P.. present in one run", b)
	}

	last2 := mustTrend(t, l, 2)
	if len(last2.Tests) != 1 || last2.Tests[0].Case != "a" || last2.Totals.Tests != 1 {
		t.Errorf("tests = %+v, want only the test present in the window", last2.Tests)
	}
}

func TestTrendNoSignal(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", skipChild))},
		Input{Run: "r2", Attempt: 1, Data: fixture(t, "missing-identity.xml")},
	)
	tr := mustTrend(t, l, DefaultTrendRuns)
	if x := findTrend(t, tr, "t"); x.Trend != TrendNoSignal || x.Sequence != "S." || x.RunsSkipped != 1 {
		t.Errorf("skip-only trend = %+v, want no_signal S.", x)
	}
	if x := findTrend(t, tr, ""); x.Trend != TrendNoSignal || x.Sequence != ".U" || x.RunsUnknown != 1 {
		t.Errorf("unnamed-case trend = %+v, want no_signal .U", x)
	}
}

func TestClassifyTrendPriority(t *testing.T) {
	cases := []struct {
		failed, recovered, passed int
		want                      Trend
	}{
		{2, 5, 9, TrendRecurringFailure},
		{1, 2, 9, TrendRecurringRecovery},
		{1, 1, 9, TrendFailedOnce},
		{0, 1, 9, TrendRecoveredOnce},
		{0, 0, 1, TrendStablePass},
		{0, 0, 0, TrendNoSignal},
	}
	for _, c := range cases {
		if got := classifyTrend(c.failed, c.recovered, c.passed); got != c.want {
			t.Errorf("classifyTrend(%d, %d, %d) = %s, want %s", c.failed, c.recovered, c.passed, got, c.want)
		}
	}
}

func TestBuildTrendRejectsInvalidWindow(t *testing.T) {
	l := mustBuild(t, Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", ""))})
	for _, n := range []int{-1, 0, MaxTrendRuns + 1} {
		if _, err := BuildTrend(l, n); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("BuildTrend(%d): err = %v, want ErrInvalidInput", n, err)
		}
	}
}

func TestTrendOutputIsIndependentOfInputOrder(t *testing.T) {
	inputs := []Input{
		{Run: "run-a", Attempt: 1, Data: fixture(t, "run-a-attempt-1.xml")},
		{Run: "run-a", Attempt: 2, Data: fixture(t, "run-a-attempt-2.xml")},
		{Run: "run-b", Attempt: 1, Data: fixture(t, "run-b-attempt-1.xml")},
		{Run: "run-c", Attempt: 1, Data: fixture(t, "run-c-attempt-1.xml")},
		{Run: "run-c", Attempt: 2, Data: fixture(t, "run-c-attempt-2.xml")},
	}
	reversed := make([]Input, len(inputs))
	for i, in := range inputs {
		reversed[len(inputs)-1-i] = in
	}
	first := renderTrend(t, mustTrend(t, mustBuild(t, inputs...), DefaultTrendRuns))
	other := renderTrend(t, mustTrend(t, mustBuild(t, reversed...), DefaultTrendRuns))
	for name := range first {
		if first[name] != other[name] {
			t.Errorf("%s trend report depends on input order", name)
		}
		for _, marker := range []string{"SYNTHETIC-", "synthetic-host", "2001-01-0", "TimeoutError"} {
			if strings.Contains(first[name], marker) {
				t.Errorf("%s trend report leaks %q", name, marker)
			}
		}
	}
}
