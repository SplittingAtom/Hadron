package mcpserver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// The statuses hadron_update offers are those a transition can lead to.
func TestTaskMovesAreTheTransitions(t *testing.T) {
	want := map[string]bool{}
	for _, to := range models.ValidTicketTransitions {
		for _, status := range to {
			want[string(status)] = true
		}
	}
	got := taskMove("").EnumValues()
	for _, status := range got {
		if !want[status] {
			t.Errorf("%s is offered and nothing leads to it", status)
		}
	}
	if len(got) != len(want) {
		t.Errorf("offered %v, want %v", got, want)
	}
}

func TestChangedText(t *testing.T) {
	done := service.ChangedTicket{Ref: "HDN-1", Ticket: &models.Ticket{DisplayID: "HDN-1", Status: "ready", Title: "One", Labels: []string{"a", "b"}}, CriteriaIDs: []string{"ac-3"}}
	refused := service.ChangedTicket{Ref: "HDN-2", Err: errors.New("HDN-2 was not closed: commit_sha required")}
	fault := service.ChangedTicket{Ref: "HDN-3", Err: context.Canceled}

	text, any := changedText([]service.ChangedTicket{done, refused, fault}, true)
	lines := strings.Split(text, "\n")
	if !any || !slices.Equal(lines[:2], []string{"1 of 3 changed.", "HDN-2 not changed: commit required"}) ||
		!strings.HasPrefix(lines[2], "HDN-3 not changed: Hadron could not carry this out") || lines[3] != "HDN-1 [ready] One; labels a, b; added ac-3" {
		t.Errorf("%v:\n%s", any, text)
	}
	if text, any := changedText([]service.ChangedTicket{refused}, false); any || text != "HDN-2 not changed: commit required" {
		t.Errorf("%v: %s", any, text)
	}
	many := slices.Repeat([]service.ChangedTicket{done}, models.MaxBulkTickets)
	many = append(many, refused)
	if text, _ := changedText(many, true); countTokens(text) > maxTokens+30 || !strings.Contains(text, "HDN-2 not changed") {
		t.Errorf("%d tokens", countTokens(text))
	}
}
