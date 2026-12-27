package models

import (
	"fmt"
	"strings"
)

// LogKind says what sort of note an execution log entry is. It is separate
// from the entry's event type, which says what happened in the ticket's
// lifecycle (claimed, progress, completed and so on): a "progress" event can
// be a warning, a decision or a flaky test.
type LogKind string

const (
	LogKindInfo      LogKind = "info"
	LogKindWarning   LogKind = "warning"
	LogKindDecision  LogKind = "decision"
	LogKindQueueDrop LogKind = "queue_drop"
	LogKindFlake     LogKind = "flake"
)

// LogKinds lists the valid kinds in the order they are documented. The check
// constraint on execution_log.kind holds the same list.
var LogKinds = []LogKind{LogKindInfo, LogKindWarning, LogKindDecision, LogKindQueueDrop, LogKindFlake}

// InvalidLogKindError is the refusal of a kind that is not in LogKinds. Its
// message lists the valid ones.
type InvalidLogKindError struct {
	Kind string
}

func (e *InvalidLogKindError) Error() string {
	valid := make([]string, len(LogKinds))
	for i, k := range LogKinds {
		valid[i] = string(k)
	}
	return fmt.Sprintf("kind: %q is not a log kind; valid kinds are %s", e.Kind, strings.Join(valid, ", "))
}

// ParseLogKind reads the kind of a new log entry. An entry that names no kind
// is info.
func ParseLogKind(raw string) (LogKind, error) {
	if raw == "" {
		return LogKindInfo, nil
	}
	for _, k := range LogKinds {
		if raw == string(k) {
			return k, nil
		}
	}
	return "", &InvalidLogKindError{Kind: raw}
}

// ParseLogKindFilter reads the kind filter of a log query: one kind or several
// separated by commas. Empty means no filter.
func ParseLogKindFilter(raw string) ([]LogKind, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var kinds []LogKind
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, &InvalidLogKindError{Kind: part}
		}
		k, err := ParseLogKind(part)
		if err != nil {
			return nil, err
		}
		kinds = append(kinds, k)
	}
	return kinds, nil
}
