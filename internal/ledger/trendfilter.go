package ledger

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"time"
)

// TrendOptions selects which runs a trend report covers.
//
// Filters select whole runs. A run is either inside the window with all of
// its attempts or outside it, so retry and recovery semantics are the same
// with and without a filter.
type TrendOptions struct {
	// MaxRuns bounds the window to the last MaxRuns matching runs.
	MaxRuns int
	// FromRun and ToRun bound the window by run id, inclusive, in byte
	// order. Empty means unbounded. Neither needs to name an existing run.
	FromRun string
	ToRun   string
	// Since (inclusive) and Until (exclusive) bound the window by run time.
	// The zero time means unbounded. Run times come only from RunTimes.
	Since time.Time
	Until time.Time
	// RunTimes maps run ids to explicitly recorded times, as returned by
	// ParseRunRecords. With a time window, runs without an entry are
	// excluded and counted.
	RunTimes map[string]time.Time
}

// TrendFilter records the filter that was applied to a trend report. It is
// present only when a run id or time filter was requested.
type TrendFilter struct {
	FromRun         string `json:"from_run"`
	ToRun           string `json:"to_run"`
	Since           string `json:"since"`
	Until           string `json:"until"`
	RunsMatched     int    `json:"runs_matched"`
	RunsWithoutTime int    `json:"runs_without_time"`
}

// selectRuns returns the ids of the runs that pass the filters, in run id
// order, and a description of the filter, or nil when none was requested.
func selectRuns(runs []RunSummary, opt TrendOptions) ([]string, *TrendFilter, error) {
	byID := opt.FromRun != "" || opt.ToRun != ""
	byTime := !opt.Since.IsZero() || !opt.Until.IsZero()

	names := make([]string, 0, len(runs))
	if !byID && !byTime {
		for _, r := range runs {
			names = append(names, r.Run)
		}
		return names, nil, nil
	}

	if (opt.FromRun != "" && !validRunID(opt.FromRun)) || (opt.ToRun != "" && !validRunID(opt.ToRun)) {
		return nil, nil, fmt.Errorf("%w: trend run id bounds must be valid run ids", ErrInvalidInput)
	}
	if opt.FromRun != "" && opt.ToRun != "" && opt.FromRun > opt.ToRun {
		return nil, nil, fmt.Errorf("%w: trend from-run sorts after to-run", ErrInvalidInput)
	}
	if byTime && len(opt.RunTimes) == 0 {
		return nil, nil, fmt.Errorf("%w: a trend time window needs run records", ErrInvalidInput)
	}
	if !opt.Since.IsZero() && !opt.Until.IsZero() && !opt.Since.Before(opt.Until) {
		return nil, nil, fmt.Errorf("%w: trend since must be earlier than until", ErrInvalidInput)
	}

	f := &TrendFilter{
		FromRun: opt.FromRun,
		ToRun:   opt.ToRun,
		Since:   formatTime(opt.Since),
		Until:   formatTime(opt.Until),
	}
	for _, r := range runs {
		if opt.FromRun != "" && r.Run < opt.FromRun {
			continue
		}
		if opt.ToRun != "" && r.Run > opt.ToRun {
			continue
		}
		if byTime {
			at, ok := opt.RunTimes[r.Run]
			if !ok {
				f.RunsWithoutTime++
				continue
			}
			if !opt.Since.IsZero() && at.Before(opt.Since) {
				continue
			}
			if !opt.Until.IsZero() && !at.Before(opt.Until) {
				continue
			}
		}
		names = append(names, r.Run)
	}
	f.RunsMatched = len(names)
	return names, f, nil
}

// formatTime renders a time in UTC so that output never depends on the local
// time zone. The zero time renders as an empty string.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// ParseRunRecords reads explicit run times from CSV with the header "run,at".
// Each following record holds a run id and an RFC 3339 time with an explicit
// offset. Times are never taken from JUnit XML or from the clock.
//
// A run may be listed more than once with the same instant. Listing it with
// two different instants is rejected with ErrConflictingDuplicate.
func ParseRunRecords(data []byte) (map[string]time.Time, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = 2
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%w: run records must be CSV with exactly two columns", ErrInvalidInput)
	}
	if len(rows) == 0 || rows[0][0] != "run" || rows[0][1] != "at" {
		return nil, fmt.Errorf("%w: run records must start with the header run,at", ErrInvalidInput)
	}
	out := make(map[string]time.Time, len(rows)-1)
	for i, row := range rows[1:] {
		run := row[0]
		if !validRunID(run) {
			return nil, fmt.Errorf("%w: run record %d: invalid run id", ErrInvalidInput, i+1)
		}
		at, err := time.Parse(time.RFC3339, row[1])
		if err != nil {
			return nil, fmt.Errorf("%w: run record %d: time must be RFC 3339, for example 2001-01-02T00:00:00Z", ErrInvalidInput, i+1)
		}
		if prev, seen := out[run]; seen && !prev.Equal(at) {
			return nil, fmt.Errorf("%w: run record %d: run %q is listed with two different times", ErrConflictingDuplicate, i+1, run)
		}
		out[run] = at
	}
	return out, nil
}
