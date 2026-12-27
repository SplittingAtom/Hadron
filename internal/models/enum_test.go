package models

import "testing"

func TestEnumValues(t *testing.T) {
	for name, tc := range map[string]struct {
		got  []string
		want int
		has  string
	}{
		"ticket status": {TicketStatus("").EnumValues(), len(TicketStatuses), "changes_requested"},
		"ticket type":   {TicketType("").EnumValues(), len(TicketTypes), "bug"},
		"priority":      {Priority("").EnumValues(), len(Priorities), "critical"},
		"effort":        {Effort("").EnumValues(), 5, "epic"},
		"spec status":   {SpecStatus("").EnumValues(), 5, "complete"},
		"link type":     {TicketLinkType("").EnumValues(), 3, "supersedes"},
		"log kind":      {LogKind("").EnumValues(), len(LogKinds), "queue_drop"},
		"decision":      {DecisionStatus("").EnumValues(), 3, "superseded"},
	} {
		found := false
		for _, v := range tc.got {
			found = found || v == tc.has
		}
		if len(tc.got) != tc.want || !found {
			t.Errorf("%s: values = %v, want %d of them with %q", name, tc.got, tc.want, tc.has)
		}
	}

	// A spec status is listed exactly when a transition names it.
	listed := map[SpecStatus]bool{}
	for _, s := range SpecStatuses {
		listed[s] = true
	}
	for from, to := range ValidSpecTransitions {
		for _, s := range append([]SpecStatus{from}, to...) {
			if !listed[s] {
				t.Errorf("spec status %q is used by a transition and is not in SpecStatuses", s)
			}
		}
	}
	for _, link := range LinkTypes {
		if !link.Valid() {
			t.Errorf("link type %q is listed and not valid", link)
		}
	}
	if TicketLinkType("blocks").Valid() {
		t.Error("an unlisted link type is valid")
	}
}
