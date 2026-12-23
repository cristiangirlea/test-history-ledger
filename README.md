# test-history-ledger

An offline command-line tool that turns JUnit XML files you explicitly hand it
into a deterministic test history: per-attempt results for every test, with
retries inside one run kept separate from independent reruns.

- Local-first: reads only the files named on the command line, writes one report.
- No network, no telemetry, no configuration files, no runtime services.
- Go standard library only; no third-party dependencies.
- Same inputs always produce byte-identical Markdown, CSV or JSON.

Status: v0.1.0. See [Verification](#verification) for how to check it yourself.

## What it answers

- Which tests failed, passed, were skipped or could not be identified, in each attempt?
- Which tests failed and then passed on an explicit retry **of the same run**?
- What is the pass rate of a test across attempts, with skips left out?

It only reports. It does not suppress, quarantine or rerun tests, and it does
not change any CI configuration.

## Install

Requires Go 1.22 or newer.

```
go build -o test-history-ledger ./cmd/test-history-ledger
```

On Windows use `-o test-history-ledger.exe`. You can also run it without
building: `go run ./cmd/test-history-ledger ...`.

## Usage

```
test-history-ledger [-report ledger|trend|compare] [-format md|csv|json]
                    [report-specific flags] [-out FILE] -in SPEC [-in SPEC ...]
```

| Flag | Meaning |
| --- | --- |
| `-in run=<id>,attempt=<n>,file=<path>` | One JUnit XML file and the attempt it belongs to. Repeatable. Keys must appear in this order; the path runs to the end of the value, so it may contain commas. |
| `-report ledger\|trend` | `ledger` (default) is the per-attempt history. `trend` is one line per test across independent runs; see [Trend report](#trend-report). |
| `-trend-runs N` | Trend only: consider the last `N` runs in run id order. Default 20, maximum 1000. Applied after the filters below. |
| `-trend-from-run ID`, `-trend-to-run ID` | Trend only: keep runs whose id sorts at or after / at or before `ID`. |
| `-trend-since TIME`, `-trend-until TIME` | Trend only: keep runs recorded at or after / before `TIME` (RFC 3339). Needs `-run-records`. |
| `-run-records FILE` | Trend and compare: CSV giving each run an explicit time. See [Filtering the trend](#filtering-the-trend). |
| `-report compare` | Failure rates of every test in two windows. See [Comparison report](#comparison-report). |
| `-baseline WINDOW`, `-candidate WINDOW` | Compare only, both required: `runs=<from>:<to>` or `time=<since>/<until>`. |
| `-compare-min-runs N` | Compare only: decisive runs a test needs in each window. Default 2. |
| `-format md\|csv\|json` | Report format. Default `md`. |
| `-out FILE` | Write the report to `FILE` instead of standard output. |
| `-version` | Print the version and exit. |

Exit codes: `0` success, `1` input or processing error, `2` usage error.

### Run and attempt identifiers

You supply the identifiers; the tool never guesses them from file names,
timestamps or file contents.

- `run` names one logical run, for example one pipeline execution of one
  commit. It must be 1-64 characters of `[A-Za-z0-9._-]` and start with a
  letter or digit.
- `attempt` is `1` for the first execution inside that run. A higher number is
  an explicit retry inside the same run.
- An independent rerun (a new pipeline, a nightly job, another commit) must use
  a different `run` value.
- Several files may share the same `run` and `attempt`; they are merged.

### Example

The repository ships synthetic fixtures. This example supplies the first
attempt of `run-a` twice to show duplicate handling:

```
go run ./cmd/test-history-ledger -format md \
  -in run=run-a,attempt=1,file=testdata/fixtures/run-a-attempt-1.xml \
  -in run=run-a,attempt=1,file=testdata/fixtures/run-a-attempt-1.xml \
  -in run=run-a,attempt=2,file=testdata/fixtures/run-a-attempt-2.xml \
  -in run=run-b,attempt=1,file=testdata/fixtures/run-b-attempt-1.xml
```

In PowerShell, put the command on one line or replace each trailing `\` with a
backtick.

The expected reports for this exact command are stored in
[`testdata/golden/`](testdata/golden) as `example.md`, `example.csv` and
`example.json`. In those files the four fingerprint values are written as
placeholders (`@FP_ADDS_ITEM@` and so on); every other byte is literal.

## How results are interpreted

### Test identity and fingerprint

A test is identified by four fields:

| Field | Source |
| --- | --- |
| suite | `name` of the nearest enclosing `<testsuite>` |
| class | `classname` of the `<testcase>` |
| case | `name` of the `<testcase>`, without a trailing `[...]` |
| params | the text inside a trailing `[...]` of the name, if any |

`test_add[1-2]` becomes case `test_add` with params `1-2`. Names without a
trailing bracket group have empty params. Control characters are replaced by
spaces and surrounding whitespace is trimmed.

The fingerprint is the first 16 hex characters of a SHA-256 over a versioned
domain string and the four fields, each length-prefixed. It does not depend on
the run, the attempt, the file, the machine or the time.

### Status per attempt

| Status | Rule |
| --- | --- |
| `failed` | the test case has a direct `<failure>` or `<error>` child |
| `skipped` | it has a direct `<skipped>` child and no failure or error |
| `passed` | none of the above |
| `unknown` | the test case has no name, so its result cannot be attributed to a logical test |

Unnamed test cases are grouped under their suite and class with an empty case.

If the same test appears more than once in one attempt, it is reported once
with the most severe status (`failed` > `unknown` > `passed` > `skipped`), an
`occurrences` count, and no duration.

### Recovered on retry

A test is **recovered on retry** in a run only when both hold:

1. its last recorded attempt in that run passed, and
2. an earlier attempt of the same run failed.

A failure in one run followed by a pass in another run is never a recovery.
The failed attempt stays in the history and in every count; nothing is hidden.

### Pass rate

`passed / (passed + failed)` over attempts, four decimals, rounded half up with
integer arithmetic. Skipped and unknown results are excluded. When there are no
passed or failed attempts the value is empty in CSV and JSON and `n/a` in Markdown.

### Durations

`duration_s` is the `time` attribute exactly as written in the XML, kept only
when it is a plain non-negative decimal (optionally with an exponent).
Durations are never summed, averaged or rounded.

### Duplicates and conflicts

| Situation | Result |
| --- | --- |
| The same file bytes supplied again for the same run and attempt | Counted once; reported under "Duplicate files ignored". |
| The same file bytes supplied for a different run or attempt | Rejected with exit code `1` (`conflicting duplicate`). No report is written. |
| A file that is not well-formed JUnit XML | Contributes no results; counted under "Unreadable files"; a count-only warning goes to standard error. |

### What never reaches a report

Only run ids, attempt numbers, the four identity fields, statuses, counts and
raw durations are emitted. Failure messages, stack traces, `system-out`,
`system-err`, properties, hostnames, timestamps and input file paths are not
read into the model and cannot appear in any report.

Test names themselves are emitted, so a report is only as free of personal
values as your test names are.

## Trend report

`-report trend` answers a different question from the ledger: across
independent runs, is a test failing again and again, or does it keep failing
and then passing on retry?

```
go run ./cmd/test-history-ledger -report trend -format md \
  -in run=run-a,attempt=1,file=testdata/fixtures/run-a-attempt-1.xml \
  -in run=run-a,attempt=2,file=testdata/fixtures/run-a-attempt-2.xml \
  -in run=run-b,attempt=1,file=testdata/fixtures/run-b-attempt-1.xml \
  -in run=run-c,attempt=1,file=testdata/fixtures/run-c-attempt-1.xml \
  -in run=run-c,attempt=2,file=testdata/fixtures/run-c-attempt-2.xml
```

The expected reports for this command are in `testdata/golden/trend.md`,
`trend.csv` and `trend.json`, with the same fingerprint placeholders as the
ledger example.

Each run counts once per test, whatever its number of attempts:

| Run outcome | Sequence | Rule |
| --- | --- | --- |
| recovered | `R` | an attempt failed, and the last passed or failed attempt in that run passed |
| failed | `F` | the last passed or failed attempt in that run failed |
| passed | `P` | the last recorded attempt passed and no attempt failed |
| skipped | `S` | the last recorded attempt was skipped and no attempt failed |
| unknown | `U` | the last recorded attempt was unknown and no attempt failed |
| not present | `.` | the test has no result in that run |

A skipped attempt never hides an earlier failure: failed then skipped is a
failed run, and failed, passed, then skipped is a recovered run. This differs
on purpose from the ledger report, where `final_status` is always the status
of the last recorded attempt (`skipped` in both cases) and
`recovered_on_retry` needs that attempt to have passed.

The trend of a test is the first rule that matches:

| Trend | Rule |
| --- | --- |
| `recurring_failure` | two or more failed runs |
| `recurring_recovery` | two or more recovered runs |
| `failed_once` | exactly one failed run |
| `recovered_once` | exactly one recovered run |
| `stable_pass` | at least one passed run, with no failed or recovered run |
| `no_signal` | only skipped or unknown runs |

A failure in one run followed by a pass in another run is one failed run and
one passed run; it is never a recovery. The per-outcome run counts are always
shown next to the trend, so a test that is both failing and recovering is
visible as such.

The window is bounded: only the last `-trend-runs` runs are considered, and
tests with no result in the window are omitted. The tool has no notion of
time, so the window and the sequence follow run id byte order. Use run ids
that sort in the order the runs happened, for example zero-padded build
numbers or ISO dates.

For the example above the result is:

| Case | Sequence | Trend |
| --- | --- | --- |
| `adds_item` | `PPP` | `stable_pass` |
| `applies_discount` `[code-SAVE10]` | `RPR` | `recurring_recovery` |
| `legacy_export` | `SSS` | `no_signal` |
| `authorizes_card` | `FPF` | `recurring_failure` |

### Incomplete evidence

The trend and comparison reports count the gaps in the evidence you supplied,
for the runs of each window:

| Markdown | JSON (`incomplete_evidence`) | Meaning |
| --- | --- | --- |
| Runs with incomplete evidence | `runs_affected` | runs with at least one of the gaps below |
| Unreadable files | `files_unreadable` | files that were not well-formed JUnit XML |
| Missing attempts | `attempts_missing` | attempt numbers below the highest supplied attempt of a run for which no file was supplied |

For example, a run supplied only as attempts 2 and 5 has three missing
attempts (1, 3 and 4). An attempt whose files are all unreadable was supplied,
so it counts under unreadable files and not as missing.

The counts are always present, also when they are zero. They describe whole
runs, because a gap cannot be attributed to a test, and they do not change any
sequence, trend, coverage or change: read them as a caution that a failure or
a recovery may be absent from the report. The tool cannot detect an attempt
after the highest one supplied, a file left out of an attempt that has other
files, or a run that was never supplied. The CSV reports have one row per test
and no window columns, so they do not carry these counts; use Markdown or JSON.

### Filtering the trend

The trend window can be narrowed by run id, by time, or both. Filters select
whole runs: a run is in the window with all of its attempts or not at all, so
"recovered" and "failed" mean exactly the same with and without a filter.

By run id, inclusive on both ends, in byte order. The bounds do not have to
name runs that exist:

```
... -report trend -trend-from-run run-b -trend-to-run run-c
```

By time. The tool never reads times from JUnit XML or from the clock, so each
run's time comes from a run-records file that you supply:

```
run,at
run-a,2001-01-01T00:00:00Z
run-b,2001-01-02T00:00:00Z
run-c,2001-01-03T00:00:00Z
```

```
... -report trend -run-records testdata/fixtures/run-records.csv \
    -trend-since 2001-01-02T00:00:00Z -trend-until 2001-01-04T00:00:00Z
```

- The file is CSV with the header `run,at`. Times are RFC 3339 with an
  explicit offset (`Z` or `+02:00`); a time without an offset is rejected.
- `-trend-since` is inclusive and `-trend-until` is exclusive.
- With a time window, a run that has no record is left out and counted under
  "Runs without a time record".
- A run listed twice with the same instant is fine; two different instants
  are rejected as a conflicting duplicate.
- Records for runs that were not supplied with `-in` are ignored.

Order of operations: run id range, then time window, then `-trend-runs` keeps
the last N of what matched. The sequence column still follows run id order;
times only decide which runs are in the window.

When a filter is used, the Markdown and JSON reports state it: the bounds
(times normalised to UTC), the number of matching runs and the number of runs
without a time record. The CSV layout is the same with and without a filter.
Without a filter, the reports do not mention filtering.

Invalid bounds (from-run sorting after to-run, since not earlier than until,
an unreadable records file) end with exit code `1` and no report.

## Comparison report

`-report compare` puts two windows of runs side by side and says, for every
test, whether its runs fail more often, less often or as often in the
candidate window as in the baseline window.

```
go run ./cmd/test-history-ledger -report compare -format md \
  -baseline runs=run-a:run-b -candidate runs=run-c:run-d \
  -in run=run-a,attempt=1,file=testdata/fixtures/run-a-attempt-1.xml \
  -in run=run-a,attempt=2,file=testdata/fixtures/run-a-attempt-2.xml \
  -in run=run-b,attempt=1,file=testdata/fixtures/run-b-attempt-1.xml \
  -in run=run-c,attempt=1,file=testdata/fixtures/run-c-attempt-1.xml \
  -in run=run-c,attempt=2,file=testdata/fixtures/run-c-attempt-2.xml \
  -in run=run-d,attempt=1,file=testdata/fixtures/run-d-attempt-1.xml
```

The expected reports for this command are in `testdata/golden/compare.md`,
`compare.csv` and `compare.json`.

### Selecting the windows

Both windows are required and each is selected explicitly, with both ends:

| Form | Meaning |
| --- | --- |
| `runs=<from>:<to>` | run ids, both inclusive, in byte order |
| `time=<since>/<until>` | RFC 3339 times, since inclusive and until exclusive; needs `-run-records` |

The windows must not overlap. Two run id ranges or two time ranges that
intersect are rejected, and so is any pair of windows that resolves to a
shared run (which can only happen when one is selected by run id and the
other by time). Adjacent time windows are fine because the end is exclusive.
The baseline does not have to come before the candidate. There is no default
window: nothing is compared unless you name both.

A window may resolve to no runs at all; every test is then reported with
insufficient data. With a time window, runs without a record are left out and
counted, as in the trend report.

### How a test is compared

Each run counts once per test and is classified as a whole, exactly as in the
[trend report](#trend-report): recovered, failed, passed, skipped or unknown,
with a skipped attempt never hiding an earlier failure. A run is **decisive**
when it is passed, recovered or failed.

The failure rate of a window is failed runs over decisive runs. A recovered
run is decisive but is not a failed run, so a test that starts to need
retries keeps its failure rate; that shift is reported separately as the
recovery change.

Coverage is stated for each window:

| Coverage | Meaning |
| --- | --- |
| `sufficient` | at least `-compare-min-runs` decisive runs |
| `insufficient` | some decisive runs, but fewer than the minimum |
| `unknown` | present in the window, but only with skipped or unknown runs |
| `absent` | no result in any run of the window |

Unreadable files and missing attempts are counted separately for each window;
see [Incomplete evidence](#incomplete-evidence). They do not lower the
coverage.

The change is decided only when both windows are `sufficient`:

| Change | Rule |
| --- | --- |
| `regressed` | the candidate failure rate is higher |
| `improved` | the candidate failure rate is lower |
| `unchanged` | the two failure rates are equal |
| `insufficient_data` | at least one window is not `sufficient` |

The recovery change (`more`, `fewer`, `same`) compares recovered runs over
decisive runs in the same way, and is `unknown` with insufficient data.

Rates are compared exactly with integer arithmetic. This is a plain
comparison of two rates, not a statistical significance test: with small
windows one run can flip the result. Raise `-compare-min-runs` to demand more
evidence, and read the sequences and counts next to the verdict.

For the example above the result is:

| Case | Baseline | Candidate | Change |
| --- | --- | --- | --- |
| `adds_item` | `PP`, 0/2 | `PP`, 0/2 | `unchanged` |
| `applies_discount` `[code-SAVE10]` | `RP`, 0/2 | `RP`, 0/2 | `unchanged` |
| `legacy_export` | `SS`, unknown | `SS`, unknown | `insufficient_data` |
| `authorizes_card` | `FP`, 1/2 | `FF`, 2/2 | `regressed` |
| `refunds_order` | `..`, absent | `.P`, insufficient | `insufficient_data` |

Tests with no result in either window are omitted. `-trend-runs` and the
trend filters do not apply to this report.

## Report formats

The formats below describe the ledger report. The trend and comparison
reports use the same three formats, escaping and ordering. Their JSON schemas
are `test-history-ledger/trend/v2` and `test-history-ledger/compare/v2`, and
their CSV has one row per test.


- **Markdown**: summary, attempts, tests and attempt-history tables. Table and
  HTML syntax in test names is escaped.
- **CSV**: one row per test, run and attempt, LF line endings. Columns:
  `fingerprint, suite, class, case, params, run, attempt, status, duration_s,
  occurrences, run_final_status, recovered_on_retry`. Identity values that start
  with `=`, `+`, `-`, `@`, tab or carriage return get a leading `'` so
  spreadsheets do not evaluate them.
- **JSON**: schema `test-history-ledger/v1`, fixed key order, two-space indent.

Ordering is fixed: runs by id (byte order), attempts numerically, tests by
suite, class, case, params.

## XML safety

- Parsing uses Go's `encoding/xml`, which does not process DTDs, does not
  resolve external entities and never opens files or network connections.
- Any document containing a directive such as `<!DOCTYPE` or `<!ENTITY` is
  treated as unreadable.
- Undeclared entities are rejected by strict parsing.
- Only UTF-8 documents are accepted.
- Input files larger than 64 MiB are rejected.

## Architecture

```
cmd/test-history-ledger/   main: passes arguments and streams to internal/cli
internal/cli/              flag parsing, file reading, exit codes
internal/ledger/
  junit.go                 streaming JUnit XML reader (names, classname, time only)
  fingerprint.go           test identity and fingerprint
  ledger.go                dedupe, conflict checks, per-run and per-test aggregation
  report.go                Markdown, CSV and JSON writers for the ledger
  tally.go                 per-run outcome and incomplete evidence, shared by trend and compare
  trend.go                 bounded cross-run trend, derived from the ledger, and its writers
  trendfilter.go           run id and time window selection, run-records parsing
  compare.go               two-window failure rate comparison and its writers
testdata/fixtures/         synthetic JUnit XML
testdata/golden/           expected reports for the documented examples
```

Data flow: `cli` reads each named file into memory and passes bytes plus the
run and attempt to `ledger.Build`. `Build` hashes each file for duplicate
detection, parses it, merges results per attempt, then sorts and aggregates
into a `Ledger` value. A writer renders that value. `internal/ledger` performs
no I/O, which keeps it testable and makes the offline guarantee easy to audit:
the only file access in the program is `os.Open` and `os.WriteFile` in
`internal/cli/cli.go`.

## Verification

All tests are offline and use only the synthetic fixtures in `testdata/`.

```
gofmt -l .
go vet ./...
go test -count=1 ./...
```

### Recorded results for the v0.1.0 ledger report

The project coordinator ran the commands below with a local Go toolchain and
module downloads disabled, and reported the results. They cover the ledger
report as accepted for v0.1.0. Later additions have their own sections
below; see Current local verification for the latest results.

First run:

| Command | Result |
| --- | --- |
| `gofmt -l .` | no file names printed |
| `go vet -p 1 ./...` | exit code 0 |
| `go test -p 1 -count=1 -v ./...` | exit code 0; every test in `internal/cli` and `internal/ledger` passed, including `TestExampleMatchesGoldenFiles` and `TestVersion` |

Second run, `go test` output as reported (exit code 0):

```
?   	github.com/cristiangirlea/test-history-ledger/cmd/test-history-ledger	[no test files]
ok  	github.com/cristiangirlea/test-history-ledger/internal/cli	0.279s
ok  	github.com/cristiangirlea/test-history-ledger/internal/ledger	0.276s
```

`go run ./cmd/test-history-ledger -version` printed (exit code 0):

```
test-history-ledger 0.1.0
```

The Markdown example command was run as a separate process (exit code 0) and
reported:

| Value | Reported |
| --- | --- |
| Runs | 2 |
| Attempts | 3 |
| Tests | 4 |
| Files ingested | 3 |
| Duplicate files ignored | 0 |
| Unreadable files | 0 |
| Attempt results | failed 3, passed 5, skipped 2, unknown 0 |
| Pass rate | 0.6250 |
| Recovered on retry | 1 |
| Fingerprints, in report order | `82c023d99e679e4d`, `5ac46d023a187502`, `42c62b884672dc48`, `981c919769414fbe` |

One difference from the documented [example](#example): that command supplies
the first attempt of `run-a` twice and therefore reports "Duplicate files
ignored" as 1, which is what `testdata/golden/example.md` contains and what
`TestExampleMatchesGoldenFiles` checked when it passed. A reported value of 0
means the recorded standalone run supplied each file once. Every other value
is the same either way.

### Recorded results for the trend report

After the trend report (`-report trend`, `-trend-runs`), its fixtures
`run-c-attempt-1.xml` and `run-c-attempt-2.xml`, the files
`testdata/golden/trend.*` and their tests were added, the coordinator ran the
checks again and reported:

| Command | Result |
| --- | --- |
| `gofmt -l .` | no file names printed |
| `go vet -p 1 ./...` | exit code 0 |
| `go test -p 1 -count=1 ./...` | exit code 0; `internal/cli` and `internal/ledger` passed; `cmd/test-history-ledger` has no test files |

### Recorded results for trend filtering

After trend filtering (`-trend-from-run`, `-trend-to-run`, `-trend-since`,
`-trend-until`, `-run-records`) and its tests were added, the coordinator ran
the checks again and reported:

| Command | Result |
| --- | --- |
| `gofmt -l .` | **not clean**: listed `internal/ledger/trend.go` |
| `go vet -p 1 ./...` | exit code 0 |
| `go test -p 1 -count=1 ./...` | exit code 0; `internal/cli` and `internal/ledger` passed |

The formatting defect was a missing space after `=` in the declaration of
`trendLegend` in `internal/ledger/trend.go`. It was corrected in the source; the latest verification below confirms formatting.

### Current local verification (2026-12-23)

Go 1.26.4 windows/amd64, with module and toolchain downloads disabled:

| Check | Result |
| --- | --- |
| `gofmt -l .` | no file names |
| `go vet -p 1 ./...` | exit 0 |
| `go test -p 1 -count=1 ./...` | exit 0; both tested packages |
| `go build -o <temporary-binary> ./cmd/test-history-ledger` | exit 0 |
| `-version` | `test-history-ledger 0.1.0` |
| Ledger, trend, comparison JSON reports on the six synthetic JUnit files | exit 0 and valid JSON |

The comparison used explicit baseline `runs=run-a:run-b` and candidate
`runs=run-c:run-d`. No real CI data was used.

### Retry and incomplete evidence verification

After the failed-then-skipped retry and incomplete-evidence counting change,
the coordinator ran the formatting check (no files), `go vet -p 1 ./...` and
`go test -p 1 -count=1 ./...` on Go 1.26.4 windows/amd64 on 2026-12-23 with
downloads disabled; both test packages passed. An independent source-and-test
review approved the changes with no functional blockers. Hosted CI remains
pending. Evidence counts report affected runs, unreadable supplied files, and
missing attempt numbers within each selected window; these are context flags,
not changes to an individual test's classification.

### Expected output

`gofmt -l .` and `go vet ./...` print nothing and exit with code 0.

`go test -count=1 ./...` (the timings vary):

```
?   	github.com/cristiangirlea/test-history-ledger/cmd/test-history-ledger	[no test files]
ok  	github.com/cristiangirlea/test-history-ledger/internal/cli	0.0XXs
ok  	github.com/cristiangirlea/test-history-ledger/internal/ledger	0.0XXs
```

Expected output of `go run ./cmd/test-history-ledger -version`:

```
test-history-ledger 0.1.0
```

Expected first two sections of the [example](#example) report. These sections
contain no fingerprints, so every byte is fixed:

```
# Test History Ledger

## Summary

| Metric | Value |
| --- | --- |
| Runs | 2 |
| Attempts | 3 |
| Tests | 4 |
| Files ingested | 3 |
| Duplicate files ignored | 1 |
| Unreadable files | 0 |
| Attempt results: failed | 3 |
| Attempt results: passed | 5 |
| Attempt results: skipped | 2 |
| Attempt results: unknown | 0 |
| Pass rate | 0.6250 |
| Recovered on retry | 1 |

## Attempts

| Run | Attempt | Files ingested | Duplicate files ignored | Unreadable files | Failed | Passed | Skipped | Unknown |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| run-a | 1 | 1 | 1 | 0 | 2 | 1 | 1 | 0 |
| run-a | 2 | 1 | 0 | 0 | 1 | 1 | 0 | 0 |
| run-b | 1 | 1 | 0 | 0 | 0 | 3 | 1 | 0 |
```

The full expected report, including the Tests and Attempt history sections, is
checked byte-for-byte against `testdata/golden/` by
`TestExampleMatchesGoldenFiles`.

The fingerprint values are written as placeholders in the golden files and
filled in by the test, so they are not listed here.

### What the tests cover

| Behaviour | Test |
| --- | --- |
| Fail then pass on an explicit retry is flagged as recovered; the failure stays counted | `TestRetryRecoveryIsFlagged` |
| Fail in one run and pass in another is not a retry | `TestIndependentRunsAreNotRetries` |
| Skips are excluded from the pass rate | `TestSkipExcludedFromPassRate` |
| A duplicate file counts once | `TestDuplicateFileCountsOnce` |
| The same file under another run or attempt is rejected | `TestConflictingDuplicateRejected` |
| Malformed files are unreadable; unnamed cases are unknown | `TestMalformedFileIsUnreadable`, `TestMissingIdentityIsUnknown` |
| No logs, hostnames, properties, timestamps or paths in reports | `TestReportsContainNoLogsOrPersonalValues`, `TestReportOmitsInputPaths` |
| DOCTYPE and external entities are refused | `TestExternalEntityFileIsRejected`, `TestInlineDoctypeIsRejected` |
| Output does not depend on input order | `TestOutputIsIndependentOfInputOrder`, `TestTrendOutputIsIndependentOfInputOrder` |
| Trend: recovery on retry and recurring failure are separate classes | `TestTrendDistinguishesRecoveryFromRecurringFailure` |
| Trend: fail in one run and pass in another is not a recovery | `TestTrendIndependentFailThenPassIsNotRecovery` |
| Trend: the window is bounded to the last N runs | `TestTrendWindowIsBounded`, `TestTrendRunsFlagBoundsWindow` |
| Trend: reports match the golden files | `TestTrendMatchesGoldenFiles` |
| Trend filter: run id range and time window select the expected runs | `TestTrendRunIDWindow`, `TestTrendTimeWindow`, `TestTrendFilterFlags` |
| Trend filter: a run stays whole, so retry and recovery mean the same | `TestTrendFilterKeepsRetryAttemptsTogether` |
| Trend filter: runs without a time record are left out and counted | `TestTrendTimeWindowLeavesOutRunsWithoutRecord` |
| Trend and comparison: a skipped retry does not hide a failure; the ledger final status is unaffected | `TestRunOutcomeKeepsEarlierFailure`, `TestSkippedRetryDoesNotHideFailureInReports` |
| Trend and comparison: unreadable files and missing attempts are counted per window | `TestTrendCountsIncompleteEvidence`, `TestComparisonCountsIncompleteEvidencePerWindow` |
| Trend filter: run records alone do not change unfiltered output | `TestUnfilteredTrendIsUnchanged`, `TestRunRecordsWithoutFilterChangeNothing` |
| Run records: header, times and conflicting duplicates are validated | `TestParseRunRecords`, `TestParseRunRecordsRejectsBadInput` |
| Comparison: regressed, improved, unchanged and every coverage class | `TestComparisonClassifiesEveryOutcome` |
| Comparison: a recovered run is not a failed run | `TestComparisonRecoveryIsNotAFailedRun` |
| Comparison: the minimum-runs gate yields insufficient data | `TestComparisonMinimumRunsGate`, `TestCompareMinRunsFlag` |
| Comparison: overlapping, open, reversed or unselected windows are rejected | `TestComparisonRejectsOverlapAndBadWindows`, `TestCompareErrors` |
| Comparison: selecting the same runs by id or by time gives the same result | `TestComparisonByTimeMatchesComparisonByRunID`, `TestCompareByTimeWindow` |
| Comparison: reports are stable and match the golden files | `TestComparisonOutputIsStable`, `TestCompareMatchesGoldenFiles` |

## Limits of v0.1

- In-file rerun markers written by some tools (`flakyFailure`, `rerunFailure`
  and similar) are not interpreted; only attempts you declare with `-in` count.
- Non-UTF-8 XML is reported as unreadable.
- A retry that re-uploads a byte-identical report from an earlier attempt is
  rejected as a conflicting duplicate; supply each file under one attempt only.
- There is no stored database; the ledger is rebuilt from the files on each run.

## Continuous integration

`.github/workflows/ci.yml` runs a `gofmt` check, `go vet` and `go test` on the
standard `ubuntu-latest` runner with the preinstalled Go toolchain and module
downloads disabled. The checkout does not persist credentials, the token is
read-only, and the workflow uses no secrets, artifacts, deployments or
self-hosted runners.

## Code style

- Format with `gofmt`; CI fails on unformatted files. Keep `go vet` clean.
- Standard library only. A new dependency needs a stated reason.
- `internal/ledger` performs no I/O and has no global state; file and stream
  access stays in `internal/cli`.
- Never carry log text, messages, properties, hostnames, timestamps or paths
  into the model or a report. Parse errors are fixed strings that do not quote
  input.
- Every map is sorted before it reaches a writer; output must not depend on
  input order or map iteration order.
- Fixtures are synthetic. Do not add real reports, names, hosts or credentials.
- A behaviour change comes with a test. If a report layout changes, update the
  files in `testdata/golden/` in the same change, keeping the fingerprint
  placeholders.

## Lifecycle

- v0.1.0 is the first version. It has not been tagged or released. The ledger
  report and the trend report are accepted on the recorded results above.
  Trend filtering and comparison passed the current local checks; public CI is pending.
- The trend and comparison reports have their own schema values
  (`test-history-ledger/trend/v2` and `test-history-ledger/compare/v2`) and
  follow the same rule as the ledger schema below.
- Version 2 of both changed the meaning of the run counts and the sequence: a
  run that failed and was then skipped used to count as skipped and now counts
  as failed, or as recovered if it passed in between. It also added
  `incomplete_evidence` to each window. The CSV columns are the same, but their
  run counts follow the new meaning. The ledger report is unchanged.
- Trend filtering added an optional `filter` object to the trend JSON window.
  It is present only when a filter is used.
- Before 1.0, flags and report layouts may change between minor versions.
- The JSON `schema` value (`test-history-ledger/v1`) changes whenever a field
  is renamed, removed or changes meaning. Adding a field does not change it.
- The fingerprint scheme is versioned by its domain string in
  `internal/ledger/fingerprint.go`. Changing how identity fields are derived
  or hashed requires a new domain string, because existing fingerprints would
  no longer match.
- The tool keeps no state between runs, so there is nothing to migrate.

## License

MIT. See [LICENSE](LICENSE).
