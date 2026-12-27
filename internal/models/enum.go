package models

import (
	"fmt"
	"strings"
)

// Enum is a string type with a fixed set of values. Request decoding checks
// every field of such a type against EnumValues, so an error that refuses a
// value lists the valid ones from the same place the code reads them.
type Enum interface {
	// EnumName is what one value is called in a message: "priority".
	EnumName() string
	// EnumValues lists every valid value, in the order a message shows them.
	EnumValues() []string
}

// Efforts, LinkTypes, SpecStatuses and SuggestionStatuses list every value of
// their enum. TicketStatuses, TicketTypes and Priorities are in ticket.go and
// LogKinds in log_kind.go. LaneStatuses, WaveStatuses and LaneLogKinds are in
// lane.go, RunRoles and RunStatuses in agent_run.go, and EventTypes and
// EventSources in ticket_event.go. DecisionStatuses are in decision.go and
// Stages in stage.go.
var (
	Efforts            = []Effort{EffortTrivial, EffortSmall, EffortMedium, EffortLarge, EffortEpic}
	LinkTypes          = []TicketLinkType{LinkTypeDuplicates, LinkTypeSupersedes, LinkTypeRelated}
	SpecStatuses       = []SpecStatus{SpecStatusDraft, SpecStatusReview, SpecStatusApproved, SpecStatusInProgress, SpecStatusComplete}
	SuggestionStatuses = []SuggestionStatus{"open", "accepted", "dismissed"}
)

// SuggestionStatus is where a suggestion stands.
type SuggestionStatus string

func (TicketStatus) EnumName() string     { return "ticket status" }
func (TicketStatus) EnumValues() []string { return enumStrings(TicketStatuses) }

func (TicketType) EnumName() string     { return "ticket type" }
func (TicketType) EnumValues() []string { return enumStrings(TicketTypes) }

func (Priority) EnumName() string     { return "priority" }
func (Priority) EnumValues() []string { return enumStrings(Priorities) }

func (Effort) EnumName() string     { return "effort" }
func (Effort) EnumValues() []string { return enumStrings(Efforts) }

func (TicketLinkType) EnumName() string     { return "link type" }
func (TicketLinkType) EnumValues() []string { return enumStrings(LinkTypes) }

func (SpecStatus) EnumName() string     { return "spec status" }
func (SpecStatus) EnumValues() []string { return enumStrings(SpecStatuses) }

func (SuggestionStatus) EnumName() string     { return "suggestion status" }
func (SuggestionStatus) EnumValues() []string { return enumStrings(SuggestionStatuses) }

func (LogKind) EnumName() string     { return "log kind" }
func (LogKind) EnumValues() []string { return enumStrings(LogKinds) }

func (LaneStatus) EnumName() string     { return "lane status" }
func (LaneStatus) EnumValues() []string { return enumStrings(LaneStatuses) }

func (WaveStatus) EnumName() string     { return "wave status" }
func (WaveStatus) EnumValues() []string { return enumStrings(WaveStatuses) }

func (LaneLogKind) EnumName() string     { return "lane log kind" }
func (LaneLogKind) EnumValues() []string { return enumStrings(LaneLogKinds) }

func (RunRole) EnumName() string     { return "run role" }
func (RunRole) EnumValues() []string { return enumStrings(RunRoles) }

func (RunStatus) EnumName() string     { return "run status" }
func (RunStatus) EnumValues() []string { return enumStrings(RunStatuses) }

func (EventType) EnumName() string     { return "event type" }
func (EventType) EnumValues() []string { return enumStrings(EventTypes) }

func (EventSource) EnumName() string     { return "event source" }
func (EventSource) EnumValues() []string { return enumStrings(EventSources) }

func enumStrings[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

// ValidEnum reports whether value is one of the enum's values.
func ValidEnum(e Enum, value string) bool {
	for _, v := range e.EnumValues() {
		if v == value {
			return true
		}
	}
	return false
}

// EnumMessage is the refusal of a value that is not in an enum, without the
// field it was sent in: `"urgent" is not a valid priority; valid values are
// critical, high, medium, low`.
func EnumMessage(e Enum, got string) string {
	return fmt.Sprintf("%q is not a valid %s; valid values are %s", got, e.EnumName(), strings.Join(e.EnumValues(), ", "))
}
