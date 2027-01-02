package models

import (
	"regexp"
	"strconv"
	"strings"
)

// ShortRefKind is what a short reference names: a spec, an agent run, a note or a
// benchmark. Its
// value is what messages call the record.
type ShortRefKind string

const (
	ShortRefSpec ShortRefKind = "spec"
	ShortRefRun  ShortRefKind = "run"
	ShortRefNote ShortRefKind = "note"

	ShortRefBenchmark ShortRefKind = "benchmark"
)

// Example is a reference of the kind, for messages.
func (k ShortRefKind) Example() string {
	switch k {
	case ShortRefRun:
		return "HDN-R12"
	case ShortRefNote:
		return "HDN-N12"
	case ShortRefBenchmark:
		return "HDN-B3"
	}
	return "HDN-S3"
}

var shortRefPattern = regexp.MustCompile(`^(?:([A-Z][A-Z0-9]{1,9})-)?([SRNB])([1-9][0-9]{0,8})$`)

// ParseShortRef reads the reference of a spec (HDN-S3), a run (HDN-R12), a
// note (HDN-N12) or a benchmark (HDN-B3), in any case. The project's code may be left out, and code is then empty: a
// project from before codes were required has none. ok is false when s is not
// such a reference.
func ParseShortRef(s string) (kind ShortRefKind, code string, number int, ok bool) {
	m := shortRefPattern.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(s)))
	if m == nil {
		return "", "", 0, false
	}
	kind = ShortRefSpec
	switch m[2] {
	case "R":
		kind = ShortRefRun
	case "N":
		kind = ShortRefNote
	case "B":
		kind = ShortRefBenchmark
	}
	number, _ = strconv.Atoi(m[3])
	return kind, m[1], number, true
}
