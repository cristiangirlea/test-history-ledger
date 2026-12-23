// Package cli implements the test-history-ledger command line.
package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cristiangirlea/test-history-ledger/internal/ledger"
)

// Version is the tool version reported by -version.
const Version = "0.1.0"

// MaxFileBytes is the largest input file the tool will read.
const MaxFileBytes = 64 << 20

const usage = `test-history-ledger ` + Version + `

Builds a deterministic test history report from explicitly supplied JUnit XML
files. Works offline; reads only the files named with -in.

Usage:
  test-history-ledger [-report ledger|trend|compare] [-format md|csv|json]
                      [-baseline WINDOW] [-candidate WINDOW]
                      [-compare-min-runs N]
                      [-trend-runs N] [-trend-from-run ID] [-trend-to-run ID]
                      [-trend-since TIME] [-trend-until TIME]
                      [-run-records FILE] [-out FILE] -in SPEC [-in SPEC ...]

Flags:
  -in SPEC        input as run=<id>,attempt=<n>,file=<path> (repeatable, in
                  that key order). <id> names a logical run; <n> is 1 for the
                  first execution in that run and higher for an explicit retry
                  inside the same run. Use a different <id> for independent
                  reruns.
  -report KIND    ledger (default): per-attempt history of every test
                  trend: one line per test across independent runs, telling
                  recovery on retry apart from recurring failures
  -trend-runs N   trend only: consider the last N runs in run id order
                  (default 20, maximum 1000); applied after the filters below

Trend filters (need -report trend; whole runs are selected, never attempts):
  -trend-from-run ID   only runs whose id sorts at or after ID
  -trend-to-run ID     only runs whose id sorts at or before ID
  -trend-since TIME    only runs recorded at or after TIME (RFC 3339)
  -trend-until TIME    only runs recorded before TIME (RFC 3339)
  -run-records FILE    CSV with the header run,at giving each run an explicit
                       RFC 3339 time; required by -trend-since/-trend-until.
                       Runs without a record are left out of a time window.

Comparison (-report compare): failure rates of every test in two windows
that must not overlap. Each window is selected explicitly:
  -baseline WINDOW     runs=<from>:<to>      run ids, both inclusive
  -candidate WINDOW    time=<since>/<until>  RFC 3339, until exclusive;
                                             needs -run-records
  -compare-min-runs N  runs with a passed, recovered or failed result that a
                       test needs in each window to be compared (default 2);
                       below that the change is insufficient_data

Other flags:
  -format FMT     report format: md (default), csv or json
  -out FILE       write the report to FILE instead of standard output
  -version        print the version and exit

Exit codes: 0 success, 1 input or processing error, 2 usage error.
`

type inputSpec struct {
	run     string
	attempt int
	path    string
}

type inputFlags []inputSpec

func (f *inputFlags) String() string { return strconv.Itoa(len(*f)) + " input(s)" }

func (f *inputFlags) Set(v string) error {
	spec, err := parseInputSpec(v)
	if err != nil {
		return err
	}
	*f = append(*f, spec)
	return nil
}

// parseInputSpec parses "run=<id>,attempt=<n>,file=<path>". The file value is
// taken verbatim to the end of the string, so paths may contain commas.
func parseInputSpec(v string) (inputSpec, error) {
	const form = "expected run=<id>,attempt=<n>,file=<path>"
	parts := strings.SplitN(v, ",", 3)
	if len(parts) != 3 ||
		!strings.HasPrefix(parts[0], "run=") ||
		!strings.HasPrefix(parts[1], "attempt=") ||
		!strings.HasPrefix(parts[2], "file=") {
		return inputSpec{}, errors.New(form)
	}
	run := strings.TrimPrefix(parts[0], "run=")
	num := strings.TrimPrefix(parts[1], "attempt=")
	path := strings.TrimPrefix(parts[2], "file=")
	if run == "" || path == "" || num == "" || len(num) > 7 {
		return inputSpec{}, errors.New(form)
	}
	for i := 0; i < len(num); i++ {
		if num[i] < '0' || num[i] > '9' {
			return inputSpec{}, errors.New("attempt must be a positive integer; " + form)
		}
	}
	attempt, err := strconv.Atoi(num)
	if err != nil || attempt < 1 {
		return inputSpec{}, errors.New("attempt must be a positive integer; " + form)
	}
	return inputSpec{run: run, attempt: attempt, path: path}, nil
}

// Run executes the command line and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("test-history-ledger", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }

	var inputs inputFlags
	fs.Var(&inputs, "in", "input as run=<id>,attempt=<n>,file=<path> (repeatable)")
	report := fs.String("report", "ledger", "report kind: ledger, trend or compare")
	trendRuns := fs.Int("trend-runs", ledger.DefaultTrendRuns, "trend only: number of most recent runs to consider")
	fromRun := fs.String("trend-from-run", "", "trend only: first run id of the window, inclusive")
	toRun := fs.String("trend-to-run", "", "trend only: last run id of the window, inclusive")
	sinceText := fs.String("trend-since", "", "trend only: RFC 3339 start of the time window, inclusive")
	untilText := fs.String("trend-until", "", "trend only: RFC 3339 end of the time window, exclusive")
	recordsPath := fs.String("run-records", "", "trend and compare: CSV file with the header run,at")
	baselineText := fs.String("baseline", "", "compare only: baseline window as runs=<from>:<to> or time=<since>/<until>")
	candidateText := fs.String("candidate", "", "compare only: candidate window as runs=<from>:<to> or time=<since>/<until>")
	minRuns := fs.Int("compare-min-runs", ledger.DefaultCompareMinRuns, "compare only: decisive runs needed per window")
	format := fs.String("format", "md", "report format: md, csv or json")
	outPath := fs.String("out", "", "write the report to this file instead of standard output")
	version := fs.Bool("version", false, "print the version and exit")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *version {
		fmt.Fprintf(stdout, "test-history-ledger %s\n", Version)
		return 0
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q; inputs must be supplied with -in\n", fs.Arg(0))
		return 2
	}

	var (
		write        func(io.Writer, *ledger.Ledger) error
		writeTrend   func(io.Writer, *ledger.TrendReport) error
		writeCompare func(io.Writer, *ledger.CompareReport) error
	)
	switch *format {
	case "md":
		write, writeTrend, writeCompare = ledger.WriteMarkdown, ledger.WriteTrendMarkdown, ledger.WriteCompareMarkdown
	case "csv":
		write, writeTrend, writeCompare = ledger.WriteCSV, ledger.WriteTrendCSV, ledger.WriteCompareCSV
	case "json":
		write, writeTrend, writeCompare = ledger.WriteJSON, ledger.WriteTrendJSON, ledger.WriteCompareJSON
	default:
		fmt.Fprintf(stderr, "error: unknown format %q; use md, csv or json\n", *format)
		return 2
	}
	if *report != "ledger" && *report != "trend" && *report != "compare" {
		fmt.Fprintf(stderr, "error: unknown report %q; use ledger, trend or compare\n", *report)
		return 2
	}
	if *trendRuns < 1 || *trendRuns > ledger.MaxTrendRuns {
		fmt.Fprintf(stderr, "error: -trend-runs must be between 1 and %d\n", ledger.MaxTrendRuns)
		return 2
	}
	trendFiltered := *fromRun != "" || *toRun != "" || *sinceText != "" || *untilText != ""
	if trendFiltered && *report != "trend" {
		fmt.Fprint(stderr, "error: trend filters need -report trend\n")
		return 2
	}
	if *recordsPath != "" && *report == "ledger" {
		fmt.Fprint(stderr, "error: -run-records needs -report trend or -report compare\n")
		return 2
	}
	if (*baselineText != "" || *candidateText != "") && *report != "compare" {
		fmt.Fprint(stderr, "error: -baseline and -candidate need -report compare\n")
		return 2
	}
	var baseline, candidate ledger.WindowSpec
	if *report == "compare" {
		if *minRuns < 1 || *minRuns > ledger.MaxTrendRuns {
			fmt.Fprintf(stderr, "error: -compare-min-runs must be between 1 and %d\n", ledger.MaxTrendRuns)
			return 2
		}
		var werr error
		if baseline, werr = parseWindowSpec("-baseline", *baselineText); werr == nil {
			candidate, werr = parseWindowSpec("-candidate", *candidateText)
		}
		if werr != nil {
			fmt.Fprintf(stderr, "error: %v\n", werr)
			return 2
		}
		if (!baseline.Since.IsZero() || !candidate.Since.IsZero()) && *recordsPath == "" {
			fmt.Fprint(stderr, "error: a time= window needs -run-records\n")
			return 2
		}
	}
	since, err := parseTimeFlag("-trend-since", *sinceText)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	until, err := parseTimeFlag("-trend-until", *untilText)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if (*sinceText != "" || *untilText != "") && *recordsPath == "" {
		fmt.Fprint(stderr, "error: -trend-since and -trend-until need -run-records\n")
		return 2
	}
	if len(inputs) == 0 {
		fmt.Fprint(stderr, "error: at least one -in is required\n\n", usage)
		return 2
	}

	data := make([]ledger.Input, 0, len(inputs))
	for _, spec := range inputs {
		b, err := readLimited(spec.path)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		data = append(data, ledger.Input{Run: spec.run, Attempt: spec.attempt, Data: b})
	}

	var runTimes map[string]time.Time
	if *recordsPath != "" {
		b, err := readLimited(*recordsPath)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		runTimes, err = ledger.ParseRunRecords(b)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	}

	l, err := ledger.Build(data)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	var buf bytes.Buffer
	if *report == "compare" {
		cr, cerr := ledger.BuildComparison(l, ledger.CompareOptions{
			Baseline:  baseline,
			Candidate: candidate,
			MinRuns:   *minRuns,
			RunTimes:  runTimes,
		})
		if cerr == nil {
			cerr = writeCompare(&buf, cr)
		}
		err = cerr
	} else if *report == "trend" {
		tr, terr := ledger.BuildTrendWithOptions(l, ledger.TrendOptions{
			MaxRuns:  *trendRuns,
			FromRun:  *fromRun,
			ToRun:    *toRun,
			Since:    since,
			Until:    until,
			RunTimes: runTimes,
		})
		if terr == nil {
			terr = writeTrend(&buf, tr)
		}
		err = terr
	} else {
		err = write(&buf, l)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if l.Totals.FilesUnreadable > 0 {
		fmt.Fprintf(stderr, "warning: %d file(s) were not well-formed JUnit XML and are recorded as unreadable\n", l.Totals.FilesUnreadable)
	}

	if *outPath != "" {
		if err := os.WriteFile(*outPath, buf.Bytes(), 0o644); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}
	if _, err := stdout.Write(buf.Bytes()); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

// parseWindowSpec parses a comparison window: "runs=<from>:<to>" (run ids,
// both inclusive) or "time=<since>/<until>" (RFC 3339, until exclusive).
func parseWindowSpec(name, v string) (ledger.WindowSpec, error) {
	const form = " must be runs=<from>:<to> or time=<since>/<until>"
	switch {
	case strings.HasPrefix(v, "runs="):
		from, to, ok := strings.Cut(strings.TrimPrefix(v, "runs="), ":")
		if !ok || from == "" || to == "" {
			return ledger.WindowSpec{}, errors.New(name + form)
		}
		return ledger.WindowSpec{FromRun: from, ToRun: to}, nil
	case strings.HasPrefix(v, "time="):
		sinceText, untilText, ok := strings.Cut(strings.TrimPrefix(v, "time="), "/")
		if !ok || sinceText == "" || untilText == "" {
			return ledger.WindowSpec{}, errors.New(name + form)
		}
		since, err := parseTimeFlag(name, sinceText)
		if err != nil {
			return ledger.WindowSpec{}, err
		}
		until, err := parseTimeFlag(name, untilText)
		if err != nil {
			return ledger.WindowSpec{}, err
		}
		return ledger.WindowSpec{Since: since, Until: until}, nil
	}
	return ledger.WindowSpec{}, errors.New(name + form)
}

// parseTimeFlag parses an optional RFC 3339 flag value. Empty means unset.
func parseTimeFlag(name, v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s must be an RFC 3339 time with an offset, for example 2001-01-02T00:00:00Z", name)
	}
	return t, nil
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(b) > MaxFileBytes {
		return nil, fmt.Errorf("%s: file exceeds the %d byte limit", path, MaxFileBytes)
	}
	return b, nil
}
