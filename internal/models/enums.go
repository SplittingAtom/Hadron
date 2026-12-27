package models

// The enum types list their own values here. The OpenAPI document
// (GET /api/v1/openapi.json) reads each list through EnumValues, so a value
// added to a list below is in the document without another edit.

// Efforts, SpecStatuses and TicketLinkTypes list every value of their enum.
// TicketStatuses, TicketTypes and Priorities are in ticket.go, LogKinds in
// log_kind.go.
var (
	Efforts         = []Effort{EffortTrivial, EffortSmall, EffortMedium, EffortLarge, EffortEpic}
	SpecStatuses    = []SpecStatus{SpecStatusDraft, SpecStatusReview, SpecStatusApproved, SpecStatusInProgress, SpecStatusComplete}
	TicketLinkTypes = []TicketLinkType{LinkTypeDuplicates, LinkTypeSupersedes, LinkTypeRelated}
)

func enumStrings[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

// EnumValues returns every value of the type.
func (TicketStatus) EnumValues() []string   { return enumStrings(TicketStatuses) }
func (TicketType) EnumValues() []string     { return enumStrings(TicketTypes) }
func (Priority) EnumValues() []string       { return enumStrings(Priorities) }
func (Effort) EnumValues() []string         { return enumStrings(Efforts) }
func (SpecStatus) EnumValues() []string     { return enumStrings(SpecStatuses) }
func (TicketLinkType) EnumValues() []string { return enumStrings(TicketLinkTypes) }
func (LogKind) EnumValues() []string        { return enumStrings(LogKinds) }
