package ledger

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func day(t *testing.T, n int) time.Time {
	t.Helper()
	return time.Date(2001, time.January, n, 0, 0, 0, 0, time.UTC)
}

// threeRuns is r1 failed, r2 failed, r3 passed for test "t", one attempt each.
func threeRuns(t *testing.T) *Ledger {
	t.Helper()
	return mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", failChild))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("t", "0.2", failChild))},
		Input{Run: "r3", Attempt: 1, Data: suiteXML(tc("t", "0.3", ""))},
	)
}

func threeRunTimes(t *testing.T) map[string]time.Time {
	t.Helper()
	return map[string]time.Time{"r1": day(t, 1), "r2": day(t, 2), "r3": day(t, 3)}
}

func mustTrendWith(t *testing.T, l *Ledger, opt TrendOptions) *TrendReport {
	t.Helper()
	if opt.MaxRuns == 0 {
		opt.MaxRuns = DefaultTrendRuns
	}
	tr, err := BuildTrendWithOptions(l, opt)
	if err != nil {
		t.Fatalf("BuildTrendWithOptions: %v", err)
	}
	return tr
}

func TestTrendRunIDWindow(t *testing.T) {
	l := threeRuns(t)
	cases := []struct {
		name     string
		from, to string
		runs     string
		sequence string
		trend    Trend
	}{
		{"from", "r2", "", "r2,r3", "FP", TrendFailedOnce},
		{"to", "", "r2", "r1,r2", "FF", TrendRecurringFailure},
		{"both", "r2", "r2", "r2", "F", TrendFailedOnce},
		{"bounds need not exist", "r0", "r9", "r1,r2,r3", "FFP", TrendRecurringFailure},
	}
	for _, c := range cases {
		tr := mustTrendWith(t, l, TrendOptions{FromRun: c.from, ToRun: c.to})
		if got := strings.Join(tr.Window.Runs, ","); got != c.runs {
			t.Errorf("%s: runs = %s, want %s", c.name, got, c.runs)
		}
		if x := findTrend(t, tr, "t"); x.Sequence != c.sequence || x.Trend != c.trend {
			t.Errorf("%s: trend = %+v, want %s %s", c.name, x, c.trend, c.sequence)
		}
		if tr.Window.Filter == nil || tr.Window.RunsAvailable != 3 {
			t.Errorf("%s: window = %+v, want a filter and 3 available runs", c.name, tr.Window)
		}
	}
}

func TestTrendTimeWindow(t *testing.T) {
	l := threeRuns(t)
	times := threeRunTimes(t)
	cases := []struct {
		name         string
		since, until time.Time
		runs         string
		sequence     string
	}{
		{"since is inclusive", day(t, 2), time.Time{}, "r2,r3", "FP"},
		{"until is exclusive", time.Time{}, day(t, 3), "r1,r2", "FF"},
		{"both", day(t, 2), day(t, 3), "r2", "F"},
		{"after every run", day(t, 4), time.Time{}, "", ""},
	}
	for _, c := range cases {
		tr := mustTrendWith(t, l, TrendOptions{Since: c.since, Until: c.until, RunTimes: times})
		if got := strings.Join(tr.Window.Runs, ","); got != c.runs {
			t.Errorf("%s: runs = %s, want %s", c.name, got, c.runs)
		}
		if c.runs == "" {
			if len(tr.Tests) != 0 || tr.Window.Filter.RunsMatched != 0 {
				t.Errorf("%s: report = %+v, want no tests and no matched runs", c.name, tr)
			}
			continue
		}
		if x := findTrend(t, tr, "t"); x.Sequence != c.sequence {
			t.Errorf("%s: sequence = %s, want %s", c.name, x.Sequence, c.sequence)
		}
	}
}

func TestTrendTimeWindowLeavesOutRunsWithoutRecord(t *testing.T) {
	l := threeRuns(t)
	times := map[string]time.Time{"r1": day(t, 1), "r3": day(t, 3)}
	tr := mustTrendWith(t, l, TrendOptions{Since: day(t, 1), RunTimes: times})
	f := tr.Window.Filter
	if strings.Join(tr.Window.Runs, ",") != "r1,r3" || f.RunsMatched != 2 || f.RunsWithoutTime != 1 {
		t.Errorf("window = %+v, filter = %+v; want r1,r3 with one run lacking a time", tr.Window, f)
	}
	if x := findTrend(t, tr, "t"); x.Sequence != "FP" || x.Trend != TrendFailedOnce {
		t.Errorf("trend = %+v, want failed_once FP", x)
	}
}

func TestTrendFilterKeepsRetryAttemptsTogether(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", failChild))},
		Input{Run: "r1", Attempt: 2, Data: suiteXML(tc("t", "0.2", ""))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("t", "0.3", failChild))},
		Input{Run: "r3", Attempt: 1, Data: suiteXML(tc("t", "0.4", ""))},
	)

	// Only r1: the fail and the retry pass stay one recovered run.
	only1 := findTrend(t, mustTrendWith(t, l, TrendOptions{ToRun: "r1"}), "t")
	if only1.Sequence != "R" || only1.Trend != TrendRecoveredOnce || only1.RunsFailed != 0 {
		t.Errorf("r1 only = %+v, want recovered_once R", only1)
	}

	// r2 and r3: a fail in one run and a pass in the next is not a recovery,
	// with a run id filter or with a time filter.
	byID := findTrend(t, mustTrendWith(t, l, TrendOptions{FromRun: "r2"}), "t")
	byTime := findTrend(t, mustTrendWith(t, l, TrendOptions{Since: day(t, 2), RunTimes: threeRunTimes(t)}), "t")
	for name, x := range map[string]TestTrend{"run id filter": byID, "time filter": byTime} {
		if x.Sequence != "FP" || x.Trend != TrendFailedOnce || x.RunsRecovered != 0 {
			t.Errorf("%s = %+v, want failed_once FP with no recovered run", name, x)
		}
	}
}

func TestTrendFilterIsAppliedBeforeBound(t *testing.T) {
	l := threeRuns(t)
	tr := mustTrendWith(t, l, TrendOptions{MaxRuns: 1, ToRun: "r2"})
	w := tr.Window
	if strings.Join(w.Runs, ",") != "r2" || w.Filter.RunsMatched != 2 || w.RunsConsidered != 1 || w.RunsAvailable != 3 {
		t.Errorf("window = %+v, filter = %+v; want r2 as the last of two matching runs", w, w.Filter)
	}
}

func TestTrendFilterValidation(t *testing.T) {
	l := threeRuns(t)
	times := threeRunTimes(t)
	cases := map[string]TrendOptions{
		"from after to":            {FromRun: "r3", ToRun: "r1"},
		"invalid from":             {FromRun: "not valid"},
		"invalid to":               {ToRun: "-r1"},
		"since equals until":       {Since: day(t, 2), Until: day(t, 2), RunTimes: times},
		"since after until":        {Since: day(t, 3), Until: day(t, 2), RunTimes: times},
		"time window, no records":  {Since: day(t, 1)},
		"time window, nil records": {Until: day(t, 3), RunTimes: map[string]time.Time{}},
	}
	for name, opt := range cases {
		opt.MaxRuns = DefaultTrendRuns
		if _, err := BuildTrendWithOptions(l, opt); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", name, err)
		}
	}
}

func TestUnfilteredTrendIsUnchanged(t *testing.T) {
	l := threeRuns(t)
	plain := mustTrend(t, l, DefaultTrendRuns)
	// Run records alone do not filter anything.
	withRecords := mustTrendWith(t, l, TrendOptions{RunTimes: threeRunTimes(t)})
	if plain.Window.Filter != nil || withRecords.Window.Filter != nil {
		t.Fatal("a trend report without filters carries a filter description")
	}
	a, b := renderTrend(t, plain), renderTrend(t, withRecords)
	for name, out := range a {
		if out != b[name] {
			t.Errorf("%s report changes when run records are supplied without a filter", name)
		}
		if strings.Contains(strings.ToLower(out), "filter") {
			t.Errorf("unfiltered %s report mentions a filter:\n%s", name, out)
		}
	}
}

func TestTrendFilterIsReported(t *testing.T) {
	l := threeRuns(t)
	// The offset is normalised to UTC in the report.
	since := time.Date(2001, time.January, 2, 2, 0, 0, 0, time.FixedZone("", 2*60*60))
	out := renderTrend(t, mustTrendWith(t, l, TrendOptions{FromRun: "r1", Since: since, RunTimes: threeRunTimes(t)}))

	for _, want := range []string{
		"| Filter: from run | r1 |",
		"| Filter: to run | any |",
		"| Filter: since | 2001-01-02T00:00:00Z |",
		"| Filter: until | any |",
		"| Runs matching filter | 2 |",
		"| Runs without a time record | 0 |",
	} {
		if !strings.Contains(out["md"], want+"\n") {
			t.Errorf("Markdown trend report is missing %q:\n%s", want, out["md"])
		}
	}
	for _, want := range []string{
		`"from_run": "r1"`,
		`"to_run": ""`,
		`"since": "2001-01-02T00:00:00Z"`,
		`"until": ""`,
		`"runs_matched": 2`,
		`"runs_without_time": 0`,
	} {
		if !strings.Contains(out["json"], want) {
			t.Errorf("JSON trend report is missing %s:\n%s", want, out["json"])
		}
	}
}

func TestParseRunRecords(t *testing.T) {
	got, err := ParseRunRecords(fixture(t, "run-records.csv"))
	if err != nil {
		t.Fatalf("ParseRunRecords: %v", err)
	}
	if len(got) != 4 || !got["run-a"].Equal(day(t, 1)) || !got["run-b"].Equal(day(t, 2)) || !got["run-c"].Equal(day(t, 3)) || !got["run-d"].Equal(day(t, 4)) {
		t.Errorf("records = %v", got)
	}

	// A byte order mark, CRLF line endings and a repeated run with the same
	// instant written in another offset are all accepted.
	got, err = ParseRunRecords([]byte("\xef\xbb\xbfrun,at\r\nr1,2001-01-02T00:00:00Z\r\nr1,2001-01-02T02:00:00+02:00\r\n"))
	if err != nil {
		t.Fatalf("ParseRunRecords with BOM and CRLF: %v", err)
	}
	if len(got) != 1 || !got["r1"].Equal(day(t, 2)) {
		t.Errorf("records = %v", got)
	}
}

func TestParseRunRecordsRejectsBadInput(t *testing.T) {
	invalid := []struct{ name, doc string }{
		{"empty", ""},
		{"missing header", "r1,2001-01-02T00:00:00Z\n"},
		{"wrong header", "run,time\nr1,2001-01-02T00:00:00Z\n"},
		{"three columns", "run,at\nr1,2001-01-02T00:00:00Z,extra\n"},
		{"one column", "run,at\nr1\n"},
		{"invalid run id", "run,at\nr 1,2001-01-02T00:00:00Z\n"},
		{"date only", "run,at\nr1,2001-01-02\n"},
		{"no offset", "run,at\nr1,2001-01-02T00:00:00\n"},
		{"not a time", "run,at\nr1,yesterday\n"},
		{"unbalanced quote", "run,at\n\"r1,2001-01-02T00:00:00Z\n"},
	}
	for _, c := range invalid {
		if _, err := ParseRunRecords([]byte(c.doc)); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", c.name, err)
		}
	}

	conflict := "run,at\nr1,2001-01-02T00:00:00Z\nr1,2001-01-03T00:00:00Z\n"
	if _, err := ParseRunRecords([]byte(conflict)); !errors.Is(err, ErrConflictingDuplicate) {
		t.Errorf("conflicting times: err = %v, want ErrConflictingDuplicate", err)
	}
}
