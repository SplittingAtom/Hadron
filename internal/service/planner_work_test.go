package service

import (
	"slices"
	"testing"

	"github.com/splittingatom/hadron/internal/models"
)

func TestAddCriteria(t *testing.T) {
	ticket := &models.Ticket{
		AcceptanceCriteria: []models.AcceptanceCriterion{{ID: "ac-1", Description: "One"}, {ID: "speed", Description: "Fast"}},
		// The criterion of this result was taken out over REST.
		CriteriaResults: []models.CriterionResult{{CriterionID: "ac-4", Passed: true}},
	}
	all, ids, err := addCriteria(ticket, []string{" One ", "Two", "Two", "Three"})
	if err != nil || !slices.Equal(ids, []string{"ac-5", "ac-6"}) || len(all) != 4 || all[2].Description != "Two" || len(ticket.AcceptanceCriteria) != 2 {
		t.Errorf("%v %v %v", all, ids, err)
	}
	if _, _, err := addCriteria(ticket, []string{"x", " "}); err == nil || err.Error() != "criteria[1]: expected a statement, got an empty value" {
		t.Errorf("%v", err)
	}
}

func TestFilingKey(t *testing.T) {
	key := func(title, actor string) string {
		k, err := filingKey(models.CreateTicketRequest{Title: title}, actor)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	if key("a", "x") != key("a", "x") || key("a", "x") == key("b", "x") || key("a", "x") == key("a", "y") {
		t.Error("the key does not follow the content and the agent")
	}
}
