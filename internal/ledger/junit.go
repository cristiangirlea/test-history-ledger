package ledger

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Status is the outcome of one test in one attempt.
type Status string

const (
	StatusFailed  Status = "failed"
	StatusPassed  Status = "passed"
	StatusSkipped Status = "skipped"
	StatusUnknown Status = "unknown"
)

// Parse errors are fixed strings on purpose: they never quote file content.
var (
	errMalformedXML = errors.New("malformed XML")
	errDirective    = errors.New("XML directives such as DOCTYPE are not accepted")
	errNotJUnit     = errors.New("root element is not testsuites or testsuite")
)

// maxDurationLen bounds the raw time attribute that is carried into reports.
const maxDurationLen = 32

type caseResult struct {
	id       TestID
	status   Status
	duration string
}

// parseJUnit extracts test case results from one JUnit XML document.
//
// Only element names and the name, classname and time attributes are read.
// Failure messages, stack traces, system-out, properties, hostnames and
// timestamps are never retained.
//
// encoding/xml does not process DTDs, does not resolve external entities and
// performs no I/O beyond the supplied bytes. Any directive (DOCTYPE, ENTITY)
// is rejected outright, and strict mode rejects undeclared entities.
func parseJUnit(data []byte) ([]caseResult, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true

	var (
		results   []caseResult
		suites    []string
		depth     int
		sawRoot   bool
		inCase    bool
		caseDepth int
		cur       caseResult
		failed    bool
		skipped   bool
	)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errMalformedXML
		}
		switch t := tok.(type) {
		case xml.Directive:
			return nil, errDirective
		case xml.StartElement:
			name := t.Name.Local
			if depth == 0 {
				if sawRoot || (name != "testsuites" && name != "testsuite") {
					return nil, errNotJUnit
				}
				sawRoot = true
			}
			depth++
			switch {
			case inCase:
				// Only direct children of <testcase> decide its outcome.
				if depth == caseDepth+1 {
					switch name {
					case "failure", "error":
						failed = true
					case "skipped":
						skipped = true
					}
				}
			case name == "testsuite":
				suites = append(suites, cleanField(attr(t, "name")))
			case name == "testcase":
				inCase = true
				caseDepth = depth
				failed, skipped = false, false
				cur = newCase(t, suites)
			}
		case xml.EndElement:
			switch {
			case inCase && depth == caseDepth:
				inCase = false
				results = append(results, finishCase(cur, failed, skipped))
			case !inCase && t.Name.Local == "testsuite" && len(suites) > 0:
				suites = suites[:len(suites)-1]
			}
			depth--
		}
	}
	if !sawRoot {
		return nil, errNotJUnit
	}
	return results, nil
}

func newCase(t xml.StartElement, suites []string) caseResult {
	var c caseResult
	if len(suites) > 0 {
		c.id.Suite = suites[len(suites)-1]
	}
	c.id.Class = cleanField(attr(t, "classname"))
	c.id.Case, c.id.Params = splitParams(cleanField(attr(t, "name")))
	if d := strings.TrimSpace(attr(t, "time")); validDuration(d) {
		c.duration = d
	}
	return c
}

func finishCase(c caseResult, failed, skipped bool) caseResult {
	switch {
	case c.id.Case == "":
		// Without a name the result cannot be attributed to a logical test.
		c.status = StatusUnknown
	case failed:
		c.status = StatusFailed
	case skipped:
		c.status = StatusSkipped
	default:
		c.status = StatusPassed
	}
	return c
}

func attr(t xml.StartElement, name string) string {
	for _, a := range t.Attr {
		if a.Name.Space == "" && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// cleanField replaces control characters with spaces and trims the result.
func cleanField(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// splitParams separates a trailing bracketed parameter set from a case name,
// e.g. "test_add[1-2]" becomes ("test_add", "1-2"). Names without a trailing
// "[...]" suffix are returned unchanged with empty parameters.
func splitParams(name string) (string, string) {
	if !strings.HasSuffix(name, "]") {
		return name, ""
	}
	i := strings.Index(name, "[")
	if i <= 0 {
		return name, ""
	}
	return name[:i], name[i+1 : len(name)-1]
}

// validDuration reports whether s is a plain non-negative decimal number,
// optionally with an exponent. Anything else is treated as "no duration".
func validDuration(s string) bool {
	if len(s) > maxDurationLen {
		return false
	}
	i, n := 0, len(s)
	digits := func() int {
		start := i
		for i < n && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i - start
	}
	if digits() == 0 {
		return false
	}
	if i < n && s[i] == '.' {
		i++
		if digits() == 0 {
			return false
		}
	}
	if i < n && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < n && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if digits() == 0 {
			return false
		}
	}
	return i == n
}
