// Package ledger builds a deterministic test history from JUnit XML documents
// that are explicitly tagged with a logical run id and an attempt number.
//
// The package performs no I/O: callers hand it bytes and receive a Ledger.
package ledger

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
)

// Schema identifies the report layout emitted by this version.
const Schema = "test-history-ledger/v1"

// MaxAttempt is the largest accepted attempt number.
const MaxAttempt = 1000000

var (
	// ErrInvalidInput marks inputs whose run id or attempt number is unusable.
	ErrInvalidInput = errors.New("invalid input")
	// ErrConflictingDuplicate marks byte-identical files that were supplied
	// under two different run/attempt identities.
	ErrConflictingDuplicate = errors.New("conflicting duplicate")
)

// Input is one JUnit XML document tagged with the attempt it belongs to.
//
// Run names a logical run (for example one pipeline execution of one commit).
// Attempt is 1 for the first execution inside that run; a higher number is an
// explicit retry inside the same run. Independent reruns must use a different
// Run value.
type Input struct {
	Run     string
	Attempt int
	Data    []byte
}

// Counts holds per-attempt result counts by status.
type Counts struct {
	Failed  int `json:"failed"`
	Passed  int `json:"passed"`
	Skipped int `json:"skipped"`
	Unknown int `json:"unknown"`
}

func (c *Counts) add(s Status, n int) {
	switch s {
	case StatusFailed:
		c.Failed += n
	case StatusPassed:
		c.Passed += n
	case StatusSkipped:
		c.Skipped += n
	default:
		c.Unknown += n
	}
}

// AttemptSummary describes one attempt of one run.
type AttemptSummary struct {
	Attempt               int    `json:"attempt"`
	FilesIngested         int    `json:"files_ingested"`
	FilesDuplicateIgnored int    `json:"files_duplicate_ignored"`
	FilesUnreadable       int    `json:"files_unreadable"`
	Results               Counts `json:"results"`
}

// RunSummary lists the attempts of one logical run in attempt order.
type RunSummary struct {
	Run      string           `json:"run"`
	Attempts []AttemptSummary `json:"attempts"`
}

// TestAttempt is the result of one test in one attempt.
type TestAttempt struct {
	Attempt int    `json:"attempt"`
	Status  Status `json:"status"`
	// DurationS is the raw time attribute as supplied, or empty when it was
	// absent, not a plain decimal number, or the test occurred more than once
	// in the attempt. Durations are never summed or rounded.
	DurationS   string `json:"duration_s"`
	Occurrences int    `json:"occurrences"`
}

// TestRun is the history of one test inside one logical run.
type TestRun struct {
	Run              string        `json:"run"`
	FinalStatus      Status        `json:"final_status"`
	RecoveredOnRetry bool          `json:"recovered_on_retry"`
	Attempts         []TestAttempt `json:"attempts"`
}

// Test is the full history of one logical test.
type Test struct {
	Fingerprint          string    `json:"fingerprint"`
	Suite                string    `json:"suite"`
	Class                string    `json:"class"`
	Case                 string    `json:"case"`
	Params               string    `json:"params"`
	Results              Counts    `json:"results"`
	PassRate             string    `json:"pass_rate"`
	RunsRecoveredOnRetry int       `json:"runs_recovered_on_retry"`
	Runs                 []TestRun `json:"runs"`
}

// Totals aggregates the whole ledger.
type Totals struct {
	Runs                  int    `json:"runs"`
	Attempts              int    `json:"attempts"`
	Tests                 int    `json:"tests"`
	FilesIngested         int    `json:"files_ingested"`
	FilesDuplicateIgnored int    `json:"files_duplicate_ignored"`
	FilesUnreadable       int    `json:"files_unreadable"`
	Results               Counts `json:"results"`
	PassRate              string `json:"pass_rate"`
	RecoveredOnRetry      int    `json:"recovered_on_retry"`
}

// Ledger is the complete, deterministically ordered report model.
type Ledger struct {
	Schema string       `json:"schema"`
	Totals Totals       `json:"totals"`
	Runs   []RunSummary `json:"runs"`
	Tests  []Test       `json:"tests"`
}

type attemptKey struct {
	run     string
	attempt int
}

type attemptData struct {
	summary AttemptSummary
	results map[TestID]*TestAttempt
}

// Build ingests the inputs and returns the ledger. The result depends only on
// the set of inputs, never on their order.
//
// Rules:
//   - A file whose bytes were already supplied for the same run and attempt is
//     counted once and reported as an ignored duplicate.
//   - A file whose bytes were already supplied for a different run or attempt
//     is rejected with ErrConflictingDuplicate.
//   - A file that is not well-formed JUnit XML contributes no results and is
//     counted as unreadable for its attempt.
func Build(inputs []Input) (*Ledger, error) {
	if len(inputs) == 0 {
		return nil, fmt.Errorf("%w: no inputs supplied", ErrInvalidInput)
	}

	owners := make(map[[sha256.Size]byte]attemptKey)
	attempts := make(map[attemptKey]*attemptData)

	for i, in := range inputs {
		if !validRunID(in.Run) {
			return nil, fmt.Errorf("%w: input %d: run id must be 1-64 characters of [A-Za-z0-9._-] and start with a letter or digit", ErrInvalidInput, i+1)
		}
		if in.Attempt < 1 || in.Attempt > MaxAttempt {
			return nil, fmt.Errorf("%w: input %d: attempt must be between 1 and %d", ErrInvalidInput, i+1, MaxAttempt)
		}
		key := attemptKey{run: in.Run, attempt: in.Attempt}
		ad := attempts[key]
		if ad == nil {
			ad = &attemptData{
				summary: AttemptSummary{Attempt: in.Attempt},
				results: make(map[TestID]*TestAttempt),
			}
			attempts[key] = ad
		}

		sum := sha256.Sum256(in.Data)
		if owner, seen := owners[sum]; seen {
			if owner != key {
				return nil, fmt.Errorf("%w: input %d: identical file content was supplied for run %q attempt %d and for run %q attempt %d",
					ErrConflictingDuplicate, i+1, owner.run, owner.attempt, in.Run, in.Attempt)
			}
			ad.summary.FilesDuplicateIgnored++
			continue
		}
		owners[sum] = key

		cases, err := parseJUnit(in.Data)
		if err != nil {
			ad.summary.FilesUnreadable++
			continue
		}
		ad.summary.FilesIngested++
		for _, c := range cases {
			ta := ad.results[c.id]
			if ta == nil {
				ad.results[c.id] = &TestAttempt{
					Attempt:     in.Attempt,
					Status:      c.status,
					DurationS:   c.duration,
					Occurrences: 1,
				}
				continue
			}
			// The same test occurred more than once in one attempt: keep the
			// most severe status and drop the duration, which is ambiguous.
			ta.Occurrences++
			ta.DurationS = ""
			if severity(c.status) > severity(ta.Status) {
				ta.Status = c.status
			}
		}
	}

	return assemble(attempts), nil
}

func assemble(attempts map[attemptKey]*attemptData) *Ledger {
	keys := make([]attemptKey, 0, len(attempts))
	for k := range attempts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		if keys[a].run != keys[b].run {
			return keys[a].run < keys[b].run
		}
		return keys[a].attempt < keys[b].attempt
	})

	l := &Ledger{Schema: Schema, Runs: []RunSummary{}, Tests: []Test{}}
	tests := make(map[TestID]*Test)

	// Attempts are visited in (run, attempt) order, so every test's history is
	// appended in that order regardless of map iteration order.
	for _, k := range keys {
		ad := attempts[k]
		for id, ta := range ad.results {
			ad.summary.Results.add(ta.Status, 1)
			t := tests[id]
			if t == nil {
				t = &Test{
					Fingerprint: Fingerprint(id),
					Suite:       id.Suite,
					Class:       id.Class,
					Case:        id.Case,
					Params:      id.Params,
					Runs:        []TestRun{},
				}
				tests[id] = t
			}
			if n := len(t.Runs); n == 0 || t.Runs[n-1].Run != k.run {
				t.Runs = append(t.Runs, TestRun{Run: k.run, Attempts: []TestAttempt{}})
			}
			r := &t.Runs[len(t.Runs)-1]
			r.Attempts = append(r.Attempts, *ta)
		}

		if n := len(l.Runs); n == 0 || l.Runs[n-1].Run != k.run {
			l.Runs = append(l.Runs, RunSummary{Run: k.run, Attempts: []AttemptSummary{}})
		}
		rs := &l.Runs[len(l.Runs)-1]
		rs.Attempts = append(rs.Attempts, ad.summary)

		l.Totals.FilesIngested += ad.summary.FilesIngested
		l.Totals.FilesDuplicateIgnored += ad.summary.FilesDuplicateIgnored
		l.Totals.FilesUnreadable += ad.summary.FilesUnreadable
	}

	ids := make([]TestID, 0, len(tests))
	for id := range tests {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool { return lessID(ids[a], ids[b]) })

	for _, id := range ids {
		t := tests[id]
		finalize(t)
		l.Totals.Results.Failed += t.Results.Failed
		l.Totals.Results.Passed += t.Results.Passed
		l.Totals.Results.Skipped += t.Results.Skipped
		l.Totals.Results.Unknown += t.Results.Unknown
		l.Totals.RecoveredOnRetry += t.RunsRecoveredOnRetry
		l.Tests = append(l.Tests, *t)
	}

	l.Totals.Runs = len(l.Runs)
	l.Totals.Attempts = len(keys)
	l.Totals.Tests = len(l.Tests)
	l.Totals.PassRate = passRate(l.Totals.Results.Passed, l.Totals.Results.Failed)
	return l
}

// finalize derives per-run outcomes and counts for one test.
//
// A test is "recovered on retry" in a run only when its last recorded attempt
// in that run passed and an earlier attempt of the same run failed. Results
// from other runs never contribute, and the failed attempts stay counted.
func finalize(t *Test) {
	for i := range t.Runs {
		r := &t.Runs[i]
		last := len(r.Attempts) - 1
		r.FinalStatus = r.Attempts[last].Status
		failedEarlier := false
		for j, a := range r.Attempts {
			t.Results.add(a.Status, 1)
			if j < last && a.Status == StatusFailed {
				failedEarlier = true
			}
		}
		r.RecoveredOnRetry = failedEarlier && r.FinalStatus == StatusPassed
		if r.RecoveredOnRetry {
			t.RunsRecoveredOnRetry++
		}
	}
	t.PassRate = passRate(t.Results.Passed, t.Results.Failed)
}

// passRate returns passed/(passed+failed) with four decimals, rounded half up
// using integer arithmetic. Skipped and unknown results are excluded. It
// returns "" when there is nothing to divide by.
func passRate(passed, failed int) string {
	den := passed + failed
	if den == 0 {
		return ""
	}
	scaled := (passed*20000 + den) / (2 * den)
	return fmt.Sprintf("%d.%04d", scaled/10000, scaled%10000)
}

func severity(s Status) int {
	switch s {
	case StatusFailed:
		return 3
	case StatusUnknown:
		return 2
	case StatusPassed:
		return 1
	default:
		return 0
	}
}

func lessID(a, b TestID) bool {
	if a.Suite != b.Suite {
		return a.Suite < b.Suite
	}
	if a.Class != b.Class {
		return a.Class < b.Class
	}
	if a.Case != b.Case {
		return a.Case < b.Case
	}
	return a.Params < b.Params
}

func validRunID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case i > 0 && (c == '.' || c == '_' || c == '-'):
		default:
			return false
		}
	}
	return true
}
