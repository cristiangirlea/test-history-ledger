package ledger

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	failChild = `<failure message="m">trace</failure>`
	skipChild = `<skipped/>`
)

// tc renders one synthetic <testcase> with class "c".
func tc(name, time, child string) string {
	return `<testcase classname="c" name="` + name + `" time="` + time + `">` + child + `</testcase>`
}

// suiteXML wraps test cases in a synthetic suite named "s".
func suiteXML(cases ...string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<testsuite name="s">` + strings.Join(cases, "") + `</testsuite>` + "\n")
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", name))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return b
}

func mustBuild(t *testing.T, inputs ...Input) *Ledger {
	t.Helper()
	l, err := Build(inputs)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return l
}

func findTest(t *testing.T, l *Ledger, caseName string) Test {
	t.Helper()
	for _, x := range l.Tests {
		if x.Case == caseName {
			return x
		}
	}
	t.Fatalf("test case %q not found in ledger", caseName)
	return Test{}
}

// render returns every report format keyed by name.
func render(t *testing.T, l *Ledger) map[string]string {
	t.Helper()
	out := make(map[string]string)
	writers := map[string]func(*bytes.Buffer) error{
		"md":   func(b *bytes.Buffer) error { return WriteMarkdown(b, l) },
		"csv":  func(b *bytes.Buffer) error { return WriteCSV(b, l) },
		"json": func(b *bytes.Buffer) error { return WriteJSON(b, l) },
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

func TestRetryRecoveryIsFlagged(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.2", failChild))},
		Input{Run: "r1", Attempt: 2, Data: suiteXML(tc("t", "0.1", ""))},
	)
	x := findTest(t, l, "t")
	if len(x.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(x.Runs))
	}
	r := x.Runs[0]
	if !r.RecoveredOnRetry || r.FinalStatus != StatusPassed {
		t.Errorf("run = %+v, want recovered with final status passed", r)
	}
	if len(r.Attempts) != 2 || r.Attempts[0].Status != StatusFailed || r.Attempts[0].DurationS != "0.2" {
		t.Errorf("failed attempt was not preserved: %+v", r.Attempts)
	}
	if want := (Counts{Failed: 1, Passed: 1}); x.Results != want {
		t.Errorf("results = %+v, want %+v", x.Results, want)
	}
	if x.PassRate != "0.5000" {
		t.Errorf("pass rate = %q, want 0.5000", x.PassRate)
	}
	if x.RunsRecoveredOnRetry != 1 || l.Totals.RecoveredOnRetry != 1 {
		t.Errorf("recovered counts = %d/%d, want 1/1", x.RunsRecoveredOnRetry, l.Totals.RecoveredOnRetry)
	}
}

func TestIndependentRunsAreNotRetries(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.2", failChild))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("t", "0.1", ""))},
	)
	x := findTest(t, l, "t")
	if len(x.Runs) != 2 {
		t.Fatalf("runs = %d, want 2", len(x.Runs))
	}
	if x.Runs[0].FinalStatus != StatusFailed || x.Runs[1].FinalStatus != StatusPassed {
		t.Errorf("final statuses = %s, %s; want failed, passed", x.Runs[0].FinalStatus, x.Runs[1].FinalStatus)
	}
	if x.Runs[0].RecoveredOnRetry || x.Runs[1].RecoveredOnRetry {
		t.Errorf("independent runs were conflated into a retry recovery: %+v", x.Runs)
	}
	if x.RunsRecoveredOnRetry != 0 || l.Totals.RecoveredOnRetry != 0 {
		t.Errorf("recovered counts = %d/%d, want 0/0", x.RunsRecoveredOnRetry, l.Totals.RecoveredOnRetry)
	}
	if want := (Counts{Failed: 1, Passed: 1}); x.Results != want {
		t.Errorf("results = %+v, want %+v", x.Results, want)
	}
}

func TestFailAfterPassIsNotRecovered(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", failChild))},
		Input{Run: "r1", Attempt: 2, Data: suiteXML(tc("t", "0.2", ""))},
		Input{Run: "r1", Attempt: 3, Data: suiteXML(tc("t", "0.3", failChild))},
	)
	r := findTest(t, l, "t").Runs[0]
	if r.RecoveredOnRetry || r.FinalStatus != StatusFailed {
		t.Errorf("run = %+v, want not recovered with final status failed", r)
	}
}

func TestSkipExcludedFromPassRate(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("a", "0.1", ""), tc("b", "0.1", skipChild))},
	)
	if l.Totals.PassRate != "1.0000" {
		t.Errorf("total pass rate = %q, want 1.0000", l.Totals.PassRate)
	}
	if want := (Counts{Passed: 1, Skipped: 1}); l.Totals.Results != want {
		t.Errorf("totals = %+v, want %+v", l.Totals.Results, want)
	}
	if got := findTest(t, l, "b").PassRate; got != "" {
		t.Errorf("pass rate of a skip-only test = %q, want empty", got)
	}

	l = mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("a", "0.1", ""), tc("b", "0.1", skipChild))},
		Input{Run: "r2", Attempt: 1, Data: suiteXML(tc("a", "0.3", failChild), tc("b", "0.2", skipChild))},
	)
	if l.Totals.PassRate != "0.5000" {
		t.Errorf("total pass rate = %q, want 0.5000", l.Totals.PassRate)
	}
	if want := (Counts{Failed: 1, Passed: 1, Skipped: 2}); l.Totals.Results != want {
		t.Errorf("totals = %+v, want %+v", l.Totals.Results, want)
	}
}

func TestDuplicateFileCountsOnce(t *testing.T) {
	data := suiteXML(tc("t", "0.1", ""))
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: data},
		Input{Run: "r1", Attempt: 1, Data: data},
	)
	a := l.Runs[0].Attempts[0]
	if a.FilesIngested != 1 || a.FilesDuplicateIgnored != 1 {
		t.Errorf("files ingested/duplicate = %d/%d, want 1/1", a.FilesIngested, a.FilesDuplicateIgnored)
	}
	if want := (Counts{Passed: 1}); l.Totals.Results != want {
		t.Errorf("totals = %+v, want %+v", l.Totals.Results, want)
	}
	if got := findTest(t, l, "t").Runs[0].Attempts[0].Occurrences; got != 1 {
		t.Errorf("occurrences = %d, want 1", got)
	}
}

func TestConflictingDuplicateRejected(t *testing.T) {
	data := suiteXML(tc("t", "0.1", ""))
	cases := map[string][]Input{
		"different attempt": {{Run: "r1", Attempt: 1, Data: data}, {Run: "r1", Attempt: 2, Data: data}},
		"different run":     {{Run: "r1", Attempt: 1, Data: data}, {Run: "r2", Attempt: 1, Data: data}},
	}
	for name, inputs := range cases {
		if _, err := Build(inputs); !errors.Is(err, ErrConflictingDuplicate) {
			t.Errorf("%s: err = %v, want ErrConflictingDuplicate", name, err)
		}
	}
}

func TestMalformedFileIsUnreadable(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "r1", Attempt: 1, Data: fixture(t, "malformed.xml")},
		Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", ""))},
	)
	a := l.Runs[0].Attempts[0]
	if a.FilesUnreadable != 1 || a.FilesIngested != 1 {
		t.Errorf("files unreadable/ingested = %d/%d, want 1/1", a.FilesUnreadable, a.FilesIngested)
	}
	if len(l.Tests) != 1 || l.Tests[0].Case != "t" {
		t.Errorf("a malformed file contributed partial results: %+v", l.Tests)
	}
}

func TestMissingIdentityIsUnknown(t *testing.T) {
	l := mustBuild(t, Input{Run: "r1", Attempt: 1, Data: fixture(t, "missing-identity.xml")})
	if len(l.Tests) != 2 {
		t.Fatalf("tests = %d, want 2", len(l.Tests))
	}
	unnamed := l.Tests[0]
	if unnamed.Case != "" || unnamed.Class != "shop.CartTest" {
		t.Fatalf("first test = %+v, want the unnamed case", unnamed)
	}
	if got := unnamed.Runs[0].Attempts[0].Status; got != StatusUnknown {
		t.Errorf("status of unnamed case = %s, want unknown", got)
	}
	if want := (Counts{Passed: 1, Unknown: 1}); l.Totals.Results != want {
		t.Errorf("totals = %+v, want %+v", l.Totals.Results, want)
	}
	if l.Totals.PassRate != "1.0000" {
		t.Errorf("pass rate = %q, want 1.0000 (unknown excluded)", l.Totals.PassRate)
	}
}

func TestExternalEntityFileIsRejected(t *testing.T) {
	l := mustBuild(t, Input{Run: "r1", Attempt: 1, Data: fixture(t, "external-entity.xml")})
	if l.Totals.FilesUnreadable != 1 || len(l.Tests) != 0 {
		t.Fatalf("unreadable = %d, tests = %d; want 1, 0", l.Totals.FilesUnreadable, len(l.Tests))
	}
	for name, out := range render(t, l) {
		for _, marker := range []string{"leak", "synthetic-host", "never-fetched"} {
			if strings.Contains(out, marker) {
				t.Errorf("%s report contains %q", name, marker)
			}
		}
	}
}

func TestInlineDoctypeIsRejected(t *testing.T) {
	doc := []byte(`<!DOCTYPE testsuite [<!ENTITY e "expanded">]><testsuite name="s"><testcase classname="c" name="&e;"/></testsuite>`)
	if _, err := parseJUnit(doc); err == nil {
		t.Error("parseJUnit accepted a document with a DOCTYPE")
	}
}

func TestNonJUnitRootIsRejected(t *testing.T) {
	for _, doc := range []string{``, `<html></html>`, `<testsuite name="s"></testsuite><testsuite name="s"></testsuite>`} {
		if _, err := parseJUnit([]byte(doc)); err == nil {
			t.Errorf("parseJUnit accepted %q", doc)
		}
	}
}

func TestStatusClassification(t *testing.T) {
	doc := suiteXML(
		tc("both", "0.1", skipChild+failChild),
		tc("errored", "0.1", `<error/>`),
		tc("nested", "0.1", `<wrapper><failure/></wrapper>`),
		tc("with_output", "0.1", `<system-out>text</system-out>`),
	)
	cases, err := parseJUnit(doc)
	if err != nil {
		t.Fatalf("parseJUnit: %v", err)
	}
	want := map[string]Status{
		"both":        StatusFailed,
		"errored":     StatusFailed,
		"nested":      StatusPassed,
		"with_output": StatusPassed,
	}
	if len(cases) != len(want) {
		t.Fatalf("cases = %d, want %d", len(cases), len(want))
	}
	for _, c := range cases {
		if c.status != want[c.id.Case] {
			t.Errorf("%s: status = %s, want %s", c.id.Case, c.status, want[c.id.Case])
		}
		if c.id.Suite != "s" || c.id.Class != "c" {
			t.Errorf("%s: identity = %+v, want suite s and class c", c.id.Case, c.id)
		}
	}
}

func TestRepeatedCaseInOneAttemptKeepsFailure(t *testing.T) {
	l := mustBuild(t, Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("t", "0.1", ""), tc("t", "0.2", failChild))})
	a := findTest(t, l, "t").Runs[0].Attempts[0]
	if a.Status != StatusFailed || a.Occurrences != 2 || a.DurationS != "" {
		t.Errorf("attempt = %+v, want failed, 2 occurrences, no duration", a)
	}
	if want := (Counts{Failed: 1}); l.Totals.Results != want {
		t.Errorf("totals = %+v, want %+v", l.Totals.Results, want)
	}
}

func TestReportsContainNoLogsOrPersonalValues(t *testing.T) {
	l := mustBuild(t,
		Input{Run: "run-a", Attempt: 1, Data: fixture(t, "run-a-attempt-1.xml")},
		Input{Run: "run-a", Attempt: 2, Data: fixture(t, "run-a-attempt-2.xml")},
	)
	markers := []string{
		"SYNTHETIC-", "synthetic-person", "synthetic-host", "example.invalid",
		"user.name", "2001-01-01", "AssertionError", "TimeoutError",
	}
	for name, out := range render(t, l) {
		if !strings.Contains(out, "applies") {
			t.Errorf("%s report is missing the expected test identity", name)
		}
		for _, marker := range markers {
			if strings.Contains(out, marker) {
				t.Errorf("%s report leaks %q", name, marker)
			}
		}
	}
}

func TestOutputIsIndependentOfInputOrder(t *testing.T) {
	inputs := []Input{
		{Run: "run-a", Attempt: 1, Data: fixture(t, "run-a-attempt-1.xml")},
		{Run: "run-a", Attempt: 1, Data: fixture(t, "run-a-attempt-1.xml")},
		{Run: "run-a", Attempt: 2, Data: fixture(t, "run-a-attempt-2.xml")},
		{Run: "run-b", Attempt: 1, Data: fixture(t, "run-b-attempt-1.xml")},
	}
	reversed := make([]Input, len(inputs))
	for i, in := range inputs {
		reversed[len(inputs)-1-i] = in
	}
	first := render(t, mustBuild(t, inputs...))
	again := render(t, mustBuild(t, inputs...))
	other := render(t, mustBuild(t, reversed...))
	for name := range first {
		if first[name] != again[name] {
			t.Errorf("%s report differs between two identical builds", name)
		}
		if first[name] != other[name] {
			t.Errorf("%s report depends on input order", name)
		}
	}
}

func TestInvalidInputsAreRejected(t *testing.T) {
	data := suiteXML(tc("t", "0.1", ""))
	cases := map[string][]Input{
		"no inputs":         nil,
		"empty run":         {{Run: "", Attempt: 1, Data: data}},
		"run with space":    {{Run: "a b", Attempt: 1, Data: data}},
		"run leading dash":  {{Run: "-a", Attempt: 1, Data: data}},
		"run too long":      {{Run: strings.Repeat("a", 65), Attempt: 1, Data: data}},
		"attempt zero":      {{Run: "r1", Attempt: 0, Data: data}},
		"attempt too large": {{Run: "r1", Attempt: MaxAttempt + 1, Data: data}},
	}
	for name, inputs := range cases {
		if _, err := Build(inputs); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", name, err)
		}
	}
}

func TestFingerprint(t *testing.T) {
	id := TestID{Suite: "s", Class: "c", Case: "t", Params: "p"}
	fp := Fingerprint(id)
	if len(fp) != 16 || strings.Trim(fp, "0123456789abcdef") != "" {
		t.Errorf("fingerprint %q is not 16 lowercase hex characters", fp)
	}
	if fp != Fingerprint(id) {
		t.Error("fingerprint is not stable")
	}
	others := []TestID{
		{Suite: "sc", Class: "", Case: "t", Params: "p"},
		{Suite: "", Class: "sc", Case: "t", Params: "p"},
		{Suite: "s", Class: "c", Case: "tp", Params: ""},
		{Suite: "s", Class: "c", Case: "t", Params: ""},
	}
	for _, o := range others {
		if Fingerprint(o) == fp {
			t.Errorf("fingerprint of %+v collides with %+v", o, id)
		}
	}
}

func TestSplitParams(t *testing.T) {
	cases := []struct{ in, name, params string }{
		{"plain", "plain", ""},
		{"test_add[1-2]", "test_add", "1-2"},
		{"t(int)[1]", "t(int)", "1"},
		{"t[a[0]]", "t", "a[0]"},
		{"[x]", "[x]", ""},
		{"a]", "a]", ""},
		{"a[b]c", "a[b]c", ""},
	}
	for _, c := range cases {
		name, params := splitParams(c.in)
		if name != c.name || params != c.params {
			t.Errorf("splitParams(%q) = %q, %q; want %q, %q", c.in, name, params, c.name, c.params)
		}
	}
}

func TestValidDuration(t *testing.T) {
	for _, s := range []string{"0", "12", "1.5", "0.000", "1e-3", "1.5E+2"} {
		if !validDuration(s) {
			t.Errorf("validDuration(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", ".5", "1.", "-1", "+1", "NaN", "Inf", "1,5", "0x1p-2", "1e", "1 ", strings.Repeat("1", 33)} {
		if validDuration(s) {
			t.Errorf("validDuration(%q) = true, want false", s)
		}
	}
}

func TestPassRate(t *testing.T) {
	cases := []struct {
		passed, failed int
		want           string
	}{
		{0, 0, ""},
		{1, 0, "1.0000"},
		{0, 1, "0.0000"},
		{1, 1, "0.5000"},
		{1, 2, "0.3333"},
		{2, 1, "0.6667"},
		{5, 3, "0.6250"},
	}
	for _, c := range cases {
		if got := passRate(c.passed, c.failed); got != c.want {
			t.Errorf("passRate(%d, %d) = %q, want %q", c.passed, c.failed, got, c.want)
		}
	}
}

func TestCSVNeutralisesFormulas(t *testing.T) {
	l := mustBuild(t, Input{Run: "r1", Attempt: 1, Data: suiteXML(tc("=cmd()", "0.1", ""))})
	out := render(t, l)["csv"]
	if !strings.Contains(out, ",'=cmd(),") {
		t.Errorf("CSV does not neutralise a leading '=':\n%s", out)
	}
}

func TestMarkdownEscape(t *testing.T) {
	if got, want := mdEscape("a|b<i>_x&\n`y`"), "a\\|b&lt;i&gt;\\_x&amp; \\`y\\`"; got != want {
		t.Errorf("mdEscape = %q, want %q", got, want)
	}
}

func TestEmptyLedgerSerialisesEmptyLists(t *testing.T) {
	l := mustBuild(t, Input{Run: "r1", Attempt: 1, Data: []byte("not xml")})
	out := render(t, l)["json"]
	if !strings.Contains(out, `"tests": []`) {
		t.Errorf("JSON does not contain an empty tests list:\n%s", out)
	}
}
