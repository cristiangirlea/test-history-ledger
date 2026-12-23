package ledger

import "strings"

// Sequence characters, one per run of a window.
const (
	seqPassed    = 'P'
	seqRecovered = 'R'
	seqFailed    = 'F'
	seqSkipped   = 'S'
	seqUnknown   = 'U'
	seqAbsent    = '.'
)

// RunTally counts the runs of one window by their outcome for one test. The
// trend and comparison reports share it, so an outcome means the same in both.
type RunTally struct {
	// Sequence has one character per run of the window, in run order:
	// P passed, R recovered on retry, F failed, S skipped, U unknown,
	// "." not present in that run.
	Sequence      string `json:"sequence"`
	RunsPresent   int    `json:"runs_present"`
	RunsPassed    int    `json:"runs_passed"`
	RunsRecovered int    `json:"runs_recovered"`
	RunsFailed    int    `json:"runs_failed"`
	RunsSkipped   int    `json:"runs_skipped"`
	RunsUnknown   int    `json:"runs_unknown"`
}

// decisive is the number of runs in which the test passed, was recovered or
// failed.
func (t RunTally) decisive() int {
	return t.RunsPassed + t.RunsRecovered + t.RunsFailed
}

// IncompleteEvidence counts the gaps in the evidence supplied for a window.
// The counts describe whole runs, not single tests, and never change how a
// test is classified.
type IncompleteEvidence struct {
	// RunsAffected is the number of runs with at least one unreadable file
	// or missing attempt.
	RunsAffected int `json:"runs_affected"`
	// FilesUnreadable is the number of files that were not well-formed JUnit XML.
	FilesUnreadable int `json:"files_unreadable"`
	// AttemptsMissing is the number of attempt numbers below the highest
	// supplied attempt of a run for which no file was supplied.
	AttemptsMissing int `json:"attempts_missing"`
}

// positions maps each run id of a window to its index in the sequence.
func positions(runs []string) map[string]int {
	pos := make(map[string]int, len(runs))
	for i, run := range runs {
		pos[run] = i
	}
	return pos
}

// tallyRuns counts the outcomes of one test over the runs of one window.
func tallyRuns(t Test, pos map[string]int) RunTally {
	var tally RunTally
	seq := []byte(strings.Repeat(string(seqAbsent), len(pos)))
	for _, r := range t.Runs {
		i, ok := pos[r.Run]
		if !ok {
			continue
		}
		tally.RunsPresent++
		seq[i] = runOutcome(r)
		switch seq[i] {
		case seqRecovered:
			tally.RunsRecovered++
		case seqPassed:
			tally.RunsPassed++
		case seqFailed:
			tally.RunsFailed++
		case seqSkipped:
			tally.RunsSkipped++
		default:
			tally.RunsUnknown++
		}
	}
	tally.Sequence = string(seq)
	return tally
}

// runOutcome classifies one run of one test as a sequence character.
//
// Once an attempt has failed, the last passed or failed attempt decides
// between recovered and failed: a later skip is no evidence that the failure
// went away. Without a failed attempt the final status decides. The ledger's
// FinalStatus and RecoveredOnRetry keep describing the last recorded attempt.
func runOutcome(r TestRun) byte {
	failedBefore := false
	lastDecisive := StatusUnknown
	for _, a := range r.Attempts {
		switch a.Status {
		case StatusFailed:
			failedBefore = true
			lastDecisive = StatusFailed
		case StatusPassed:
			lastDecisive = StatusPassed
		}
	}
	switch {
	case failedBefore && lastDecisive == StatusPassed:
		return seqRecovered
	case failedBefore:
		return seqFailed
	case r.FinalStatus == StatusPassed:
		return seqPassed
	case r.FinalStatus == StatusSkipped:
		return seqSkipped
	default:
		return seqUnknown
	}
}

// incompleteEvidence counts the evidence gaps in the runs of one window.
func incompleteEvidence(runs []RunSummary, pos map[string]int) IncompleteEvidence {
	var e IncompleteEvidence
	for _, r := range runs {
		if _, ok := pos[r.Run]; !ok {
			continue
		}
		unreadable, highest := 0, 0
		for _, a := range r.Attempts {
			unreadable += a.FilesUnreadable
			highest = max(highest, a.Attempt)
		}
		// Attempts are numbered from 1 and listed once each.
		missing := highest - len(r.Attempts)
		if unreadable > 0 || missing > 0 {
			e.RunsAffected++
		}
		e.FilesUnreadable += unreadable
		e.AttemptsMissing += missing
	}
	return e
}
