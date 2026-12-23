package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cristiangirlea/test-history-ledger/internal/ledger"
)

const fixtures = "../../testdata/fixtures/"

func in(run, attempt, file string) string {
	return "run=" + run + ",attempt=" + attempt + ",file=" + fixtures + file
}

// exampleArgs is the documented example: run-a attempt 1 is supplied twice.
func exampleArgs(format string) []string {
	return []string{
		"-format", format,
		"-in", in("run-a", "1", "run-a-attempt-1.xml"),
		"-in", in("run-a", "1", "run-a-attempt-1.xml"),
		"-in", in("run-a", "2", "run-a-attempt-2.xml"),
		"-in", in("run-b", "1", "run-b-attempt-1.xml"),
	}
}

// golden loads an expected report and substitutes the fingerprint
// placeholders, which are the only values not written out literally.
func golden(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", file))
	if err != nil {
		t.Fatalf("read golden file: %v", err)
	}
	id := func(class, name, params string) string {
		return ledger.Fingerprint(ledger.TestID{Suite: "checkout", Class: class, Case: name, Params: params})
	}
	return strings.NewReplacer(
		"\r\n", "\n",
		"@FP_ADDS_ITEM@", id("shop.CartTest", "adds_item", ""),
		"@FP_APPLIES_DISCOUNT@", id("shop.CartTest", "applies_discount", "code-SAVE10"),
		"@FP_LEGACY_EXPORT@", id("shop.CartTest", "legacy_export", ""),
		"@FP_AUTHORIZES_CARD@", id("shop.PaymentTest", "authorizes_card", ""),
		"@FP_REFUNDS_ORDER@", id("shop.PaymentTest", "refunds_order", ""),
	).Replace(string(b))
}

func run(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestExampleMatchesGoldenFiles(t *testing.T) {
	for _, format := range []string{"md", "csv", "json"} {
		code, stdout, stderr := run(exampleArgs(format)...)
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit code = %d, stderr = %q; want 0 and empty", format, code, stderr)
			continue
		}
		if want := golden(t, "example."+format); stdout != want {
			t.Errorf("%s report differs from golden file\n--- got ---\n%s\n--- want ---\n%s", format, stdout, want)
		}
	}
}

// trendArgs supplies three independent runs; run-a and run-c each have an
// explicit retry.
func trendArgs(format string, extra ...string) []string {
	args := []string{
		"-report", "trend",
		"-format", format,
		"-in", in("run-a", "1", "run-a-attempt-1.xml"),
		"-in", in("run-a", "2", "run-a-attempt-2.xml"),
		"-in", in("run-b", "1", "run-b-attempt-1.xml"),
		"-in", in("run-c", "1", "run-c-attempt-1.xml"),
		"-in", in("run-c", "2", "run-c-attempt-2.xml"),
	}
	return append(args, extra...)
}

func TestTrendMatchesGoldenFiles(t *testing.T) {
	for _, format := range []string{"md", "csv", "json"} {
		code, stdout, stderr := run(trendArgs(format)...)
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit code = %d, stderr = %q; want 0 and empty", format, code, stderr)
			continue
		}
		if want := golden(t, "trend."+format); stdout != want {
			t.Errorf("%s trend report differs from golden file\n--- got ---\n%s\n--- want ---\n%s", format, stdout, want)
		}
	}
}

func TestTrendRunsFlagBoundsWindow(t *testing.T) {
	code, stdout, stderr := run(trendArgs("csv", "-trend-runs", "2")...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit code = %d, stderr = %q; want 0 and empty", code, stderr)
	}
	// Only run-b and run-c are considered, so each test has one failing or
	// recovering run left instead of two.
	for _, want := range []string{
		",applies_discount,code-SAVE10,recovered_once,PR,2,1,1,0,0,0\n",
		",authorizes_card,,failed_once,PF,2,1,0,1,0,0\n",
		",adds_item,,stable_pass,PP,2,2,0,0,0,0\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("bounded trend CSV is missing %q:\n%s", want, stdout)
		}
	}
}

// compareArgs supplies four independent runs and appends the window flags.
func compareArgs(format string, extra ...string) []string {
	args := []string{
		"-report", "compare",
		"-format", format,
		"-in", in("run-a", "1", "run-a-attempt-1.xml"),
		"-in", in("run-a", "2", "run-a-attempt-2.xml"),
		"-in", in("run-b", "1", "run-b-attempt-1.xml"),
		"-in", in("run-c", "1", "run-c-attempt-1.xml"),
		"-in", in("run-c", "2", "run-c-attempt-2.xml"),
		"-in", in("run-d", "1", "run-d-attempt-1.xml"),
	}
	return append(args, extra...)
}

func TestCompareMatchesGoldenFiles(t *testing.T) {
	for _, format := range []string{"md", "csv", "json"} {
		code, stdout, stderr := run(compareArgs(format, "-baseline", "runs=run-a:run-b", "-candidate", "runs=run-c:run-d")...)
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit code = %d, stderr = %q; want 0 and empty", format, code, stderr)
			continue
		}
		if want := golden(t, "compare."+format); stdout != want {
			t.Errorf("%s comparison differs from golden file\n--- got ---\n%s\n--- want ---\n%s", format, stdout, want)
		}
	}
}

func TestCompareByTimeWindow(t *testing.T) {
	records := []string{"-run-records", fixtures + "run-records.csv"}
	windows := []string{
		"-baseline", "time=2001-01-01T00:00:00Z/2001-01-03T00:00:00Z",
		"-candidate", "time=2001-01-03T00:00:00Z/2001-01-05T00:00:00Z",
	}

	// The CSV has no window columns, so selecting the same runs by time must
	// give exactly the golden comparison.
	code, stdout, stderr := run(compareArgs("csv", append(records, windows...)...)...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit code = %d, stderr = %q; want 0 and empty", code, stderr)
	}
	if stdout != golden(t, "compare.csv") {
		t.Errorf("comparison by time differs from the golden comparison by run id:\n%s", stdout)
	}

	code, stdout, stderr = run(compareArgs("md", append(records, windows...)...)...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit code = %d, stderr = %q; want 0 and empty", code, stderr)
	}
	for _, want := range []string{
		"| baseline | time | 2001-01-01T00:00:00Z | 2001-01-03T00:00:00Z | 2 | 0 | run-a, run-b |\n",
		"| candidate | time | 2001-01-03T00:00:00Z | 2001-01-05T00:00:00Z | 2 | 0 | run-c, run-d |\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("Markdown comparison is missing %q:\n%s", want, stdout)
		}
	}
}

func TestCompareMinRunsFlag(t *testing.T) {
	code, stdout, stderr := run(compareArgs("csv",
		"-baseline", "runs=run-a:run-b", "-candidate", "runs=run-c:run-d", "-compare-min-runs", "1")...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit code = %d, stderr = %q; want 0 and empty", code, stderr)
	}
	// One decisive run is now enough, so the test that exists only in run-d
	// is still insufficient (its baseline is absent) but nothing else changes.
	for _, want := range []string{
		",refunds_order,,insufficient_data,unknown,absent,..,0,0,0,0,0,0,,sufficient,.P,1,1,0,0,0,0,0.0000\n",
		",authorizes_card,,regressed,same,sufficient,FP,",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("comparison CSV is missing %q:\n%s", want, stdout)
		}
	}
}

func TestCompareErrors(t *testing.T) {
	valid := in("run-a", "1", "run-a-attempt-1.xml")
	records := fixtures + "run-records.csv"
	cases := []struct {
		name string
		code int
		args []string
	}{
		{"no windows", 2, []string{"-report", "compare", "-in", valid}},
		{"candidate missing", 2, []string{"-report", "compare", "-baseline", "runs=run-a:run-b", "-in", valid}},
		{"window without kind", 2, []string{"-report", "compare", "-baseline", "run-a:run-b", "-candidate", "runs=run-c:run-d", "-in", valid}},
		{"open run id window", 2, []string{"-report", "compare", "-baseline", "runs=run-a:", "-candidate", "runs=run-c:run-d", "-in", valid}},
		{"time window is not a time", 2, []string{"-report", "compare", "-run-records", records, "-baseline", "time=monday/tuesday", "-candidate", "runs=run-c:run-d", "-in", valid}},
		{"time window without records", 2, []string{"-report", "compare", "-baseline", "time=2001-01-01T00:00:00Z/2001-01-03T00:00:00Z", "-candidate", "runs=run-c:run-d", "-in", valid}},
		{"minimum runs zero", 2, []string{"-report", "compare", "-compare-min-runs", "0", "-baseline", "runs=run-a:run-b", "-candidate", "runs=run-c:run-d", "-in", valid}},
		{"window flags with trend report", 2, []string{"-report", "trend", "-baseline", "runs=run-a:run-b", "-in", valid}},
		{"window flags with ledger report", 2, []string{"-candidate", "runs=run-c:run-d", "-in", valid}},
		{"trend filter with compare report", 2, []string{"-report", "compare", "-trend-from-run", "run-a", "-baseline", "runs=run-a:run-b", "-candidate", "runs=run-c:run-d", "-in", valid}},
		{"windows overlap", 1, []string{"-report", "compare", "-baseline", "runs=run-a:run-c", "-candidate", "runs=run-c:run-d", "-in", valid}},
		{"window is reversed", 1, []string{"-report", "compare", "-baseline", "runs=run-b:run-a", "-candidate", "runs=run-c:run-d", "-in", valid}},
	}
	for _, c := range cases {
		code, stdout, stderr := run(c.args...)
		if code != c.code || stdout != "" || stderr == "" {
			t.Errorf("%s: exit code = %d, stdout = %q, stderr empty = %t; want %d, empty, false", c.name, code, stdout, stderr == "", c.code)
		}
	}
}

func TestTrendFilterFlags(t *testing.T) {
	records := []string{"-run-records", fixtures + "run-records.csv"}
	cases := []struct {
		name string
		args []string
		want []string
	}{
		{
			"since keeps run-b and run-c",
			append([]string{"-trend-since", "2001-01-02T00:00:00Z"}, records...),
			[]string{
				",applies_discount,code-SAVE10,recovered_once,PR,2,1,1,0,0,0\n",
				",authorizes_card,,failed_once,PF,2,1,0,1,0,0\n",
			},
		},
		{
			"until keeps run-a and run-b",
			append([]string{"-trend-until", "2001-01-03T00:00:00Z"}, records...),
			[]string{
				",applies_discount,code-SAVE10,recovered_once,RP,2,1,1,0,0,0\n",
				",authorizes_card,,failed_once,FP,2,1,0,1,0,0\n",
			},
		},
		{
			"run id range keeps run-b",
			[]string{"-trend-from-run", "run-b", "-trend-to-run", "run-b"},
			[]string{
				",applies_discount,code-SAVE10,stable_pass,P,1,1,0,0,0,0\n",
				",authorizes_card,,stable_pass,P,1,1,0,0,0,0\n",
			},
		},
		{
			"run id range keeps the retry of run-a together",
			[]string{"-trend-to-run", "run-a"},
			[]string{
				",applies_discount,code-SAVE10,recovered_once,R,1,0,1,0,0,0\n",
				",authorizes_card,,failed_once,F,1,0,0,1,0,0\n",
			},
		},
		{
			"filter then bound",
			[]string{"-trend-to-run", "run-b", "-trend-runs", "1"},
			[]string{
				",authorizes_card,,stable_pass,P,1,1,0,0,0,0\n",
			},
		},
	}
	for _, c := range cases {
		code, stdout, stderr := run(trendArgs("csv", c.args...)...)
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit code = %d, stderr = %q; want 0 and empty", c.name, code, stderr)
			continue
		}
		for _, want := range c.want {
			if !strings.Contains(stdout, want) {
				t.Errorf("%s: trend CSV is missing %q:\n%s", c.name, want, stdout)
			}
		}
	}
}

func TestTrendFilterIsShownInMarkdown(t *testing.T) {
	code, stdout, stderr := run(trendArgs("md",
		"-run-records", fixtures+"run-records.csv",
		"-trend-since", "2001-01-02T02:00:00+02:00")...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit code = %d, stderr = %q; want 0 and empty", code, stderr)
	}
	for _, want := range []string{
		"| Runs available | 3 |\n",
		"| Runs considered | 2 |\n",
		"| Run order | run-b, run-c |\n",
		"| Filter: since | 2001-01-02T00:00:00Z |\n",
		"| Runs matching filter | 2 |\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("Markdown trend report is missing %q:\n%s", want, stdout)
		}
	}
}

func TestRunRecordsWithoutFilterChangeNothing(t *testing.T) {
	for _, format := range []string{"md", "csv", "json"} {
		code, stdout, stderr := run(trendArgs(format, "-run-records", fixtures+"run-records.csv")...)
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit code = %d, stderr = %q; want 0 and empty", format, code, stderr)
			continue
		}
		if stdout != golden(t, "trend."+format) {
			t.Errorf("%s trend report changes when run records are supplied without a filter:\n%s", format, stdout)
		}
	}
}

func TestTrendFilterErrors(t *testing.T) {
	valid := in("run-a", "1", "run-a-attempt-1.xml")
	records := fixtures + "run-records.csv"
	cases := []struct {
		name string
		code int
		args []string
	}{
		{"time window without records", 2, []string{"-report", "trend", "-trend-since", "2001-01-02T00:00:00Z", "-in", valid}},
		{"since is not a time", 2, []string{"-report", "trend", "-run-records", records, "-trend-since", "yesterday", "-in", valid}},
		{"until has no offset", 2, []string{"-report", "trend", "-run-records", records, "-trend-until", "2001-01-02T00:00:00", "-in", valid}},
		{"filter with ledger report", 2, []string{"-trend-from-run", "run-a", "-in", valid}},
		{"records with ledger report", 2, []string{"-run-records", records, "-in", valid}},
		{"from sorts after to", 1, []string{"-report", "trend", "-trend-from-run", "run-b", "-trend-to-run", "run-a", "-in", valid}},
		{"since not before until", 1, []string{"-report", "trend", "-run-records", records, "-trend-since", "2001-01-02T00:00:00Z", "-trend-until", "2001-01-02T00:00:00Z", "-in", valid}},
		{"records file missing", 1, []string{"-report", "trend", "-run-records", fixtures + "does-not-exist.csv", "-in", valid}},
		{"records file is not run records", 1, []string{"-report", "trend", "-run-records", fixtures + "run-a-attempt-1.xml", "-in", valid}},
	}
	for _, c := range cases {
		code, stdout, stderr := run(c.args...)
		if code != c.code || stdout != "" || stderr == "" {
			t.Errorf("%s: exit code = %d, stdout = %q, stderr empty = %t; want %d, empty, false", c.name, code, stdout, stderr == "", c.code)
		}
	}
}

func TestTrendUsageErrors(t *testing.T) {
	valid := in("run-a", "1", "run-a-attempt-1.xml")
	cases := map[string][]string{
		"unknown report":       {"-report", "history", "-in", valid},
		"window zero":          {"-report", "trend", "-trend-runs", "0", "-in", valid},
		"window too large":     {"-report", "trend", "-trend-runs", "1001", "-in", valid},
		"window not a number":  {"-report", "trend", "-trend-runs", "many", "-in", valid},
		"trend without inputs": {"-report", "trend"},
	}
	for name, args := range cases {
		code, stdout, stderr := run(args...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%s: exit code = %d, stdout = %q, stderr empty = %t; want 2, empty, false", name, code, stdout, stderr == "")
		}
	}
}

func TestReportOmitsInputPaths(t *testing.T) {
	for _, format := range []string{"md", "csv", "json"} {
		_, stdout, _ := run(exampleArgs(format)...)
		for _, marker := range []string{"fixtures", ".xml", "testdata"} {
			if strings.Contains(stdout, marker) {
				t.Errorf("%s report contains %q", format, marker)
			}
		}
	}
}

func TestOutFlagWritesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	code, stdout, stderr := run(append(exampleArgs("json"), "-out", path)...)
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("exit code = %d, stdout = %q, stderr = %q; want 0 and both empty", code, stdout, stderr)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if string(b) != golden(t, "example.json") {
		t.Errorf("file written by -out differs from golden file:\n%s", b)
	}
}

func TestVersion(t *testing.T) {
	code, stdout, _ := run("-version")
	if code != 0 || stdout != "test-history-ledger 0.1.0\n" {
		t.Errorf("exit code = %d, stdout = %q", code, stdout)
	}
}

func TestUsageErrors(t *testing.T) {
	valid := in("run-a", "1", "run-a-attempt-1.xml")
	cases := map[string][]string{
		"no arguments":     {},
		"unknown format":   {"-format", "xml", "-in", valid},
		"malformed spec":   {"-in", "run-a:1:report.xml"},
		"wrong key order":  {"-in", "attempt=1,run=run-a,file=report.xml"},
		"attempt zero":     {"-in", "run=run-a,attempt=0,file=report.xml"},
		"positional input": {"-in", valid, "extra.xml"},
		"unknown flag":     {"-network"},
	}
	for name, args := range cases {
		code, stdout, stderr := run(args...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%s: exit code = %d, stdout = %q, stderr empty = %t; want 2, empty, false", name, code, stdout, stderr == "")
		}
	}
}

func TestMissingFileFails(t *testing.T) {
	code, stdout, stderr := run("-in", in("run-a", "1", "does-not-exist.xml"))
	if code != 1 || stdout != "" || stderr == "" {
		t.Errorf("exit code = %d, stdout = %q, stderr = %q; want 1, empty, non-empty", code, stdout, stderr)
	}
}

func TestInvalidRunIDFails(t *testing.T) {
	code, stdout, _ := run("-in", in("run a", "1", "run-a-attempt-1.xml"))
	if code != 1 || stdout != "" {
		t.Errorf("exit code = %d, stdout = %q; want 1 and empty", code, stdout)
	}
}

func TestConflictingDuplicateFails(t *testing.T) {
	code, stdout, stderr := run(
		"-in", in("run-a", "1", "run-a-attempt-1.xml"),
		"-in", in("run-b", "1", "run-a-attempt-1.xml"),
	)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "conflicting duplicate") {
		t.Errorf("exit code = %d, stdout = %q, stderr = %q; want 1, empty, conflicting duplicate", code, stdout, stderr)
	}
}

func TestUnreadableFileIsReportedNotFatal(t *testing.T) {
	code, stdout, stderr := run(
		"-in", in("run-a", "1", "malformed.xml"),
		"-in", in("run-a", "1", "run-a-attempt-1.xml"),
	)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q; want 0", code, stderr)
	}
	if !strings.Contains(stdout, "| Unreadable files | 1 |") {
		t.Errorf("report does not count the unreadable file:\n%s", stdout)
	}
	if !strings.Contains(stderr, "warning: 1 file(s)") || strings.Contains(stderr, "malformed.xml") {
		t.Errorf("stderr = %q; want a count-only warning", stderr)
	}
}

func TestParseInputSpec(t *testing.T) {
	spec, err := parseInputSpec("run=r1,attempt=12,file=dir/a,b.xml")
	if err != nil {
		t.Fatalf("parseInputSpec: %v", err)
	}
	if spec.run != "r1" || spec.attempt != 12 || spec.path != "dir/a,b.xml" {
		t.Errorf("spec = %+v", spec)
	}
	for _, bad := range []string{
		"",
		"run=r1,attempt=1",
		"run=,attempt=1,file=x",
		"run=r1,attempt=,file=x",
		"run=r1,attempt=1,file=",
		"run=r1,attempt=+1,file=x",
		"run=r1,attempt=-1,file=x",
		"run=r1,attempt=1.0,file=x",
		"run=r1,attempt=12345678,file=x",
		"attempt=1,run=r1,file=x",
	} {
		if _, err := parseInputSpec(bad); err == nil {
			t.Errorf("parseInputSpec(%q) succeeded, want error", bad)
		}
	}
}
