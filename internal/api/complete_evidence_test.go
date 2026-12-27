package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

type evidenceTicket struct {
	Status            string     `json:"status"`
	CompletionSummary string     `json:"completion_summary"`
	Branch            string     `json:"branch"`
	PullRequestURL    string     `json:"pull_request_url"`
	CommitSHA         string     `json:"commit_sha"`
	Verification      string     `json:"verification"`
	CompletedAt       *time.Time `json:"completed_at"`
	ClosedAt          *time.Time `json:"closed_at"`
	ClosedBy          string     `json:"closed_by"`
	CriteriaResults   []struct {
		CriterionID string `json:"criterion_id"`
		Passed      bool   `json:"passed"`
	} `json:"criteria_results"`
}

func (l *lifecycle) evidence(t *testing.T, id string) evidenceTicket {
	t.Helper()
	var out evidenceTicket
	l.ts.do(http.MethodGet, l.base+"/"+id, l.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (l *lifecycle) logMessages(t *testing.T, id string) []string {
	t.Helper()
	var entries []struct {
		Message string `json:"message"`
	}
	l.ts.do(http.MethodGet, l.base+"/"+id+"/log", l.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	var out []string
	for _, e := range entries {
		out = append(out, e.Message)
	}
	return out
}

// inReviewWithEvidence completes a ticket the way an agent does when it opens
// its pull request, with one criterion reported.
func (l *lifecycle) inReviewWithEvidence(t *testing.T) (string, evidenceTicket) {
	t.Helper()
	id := l.ticketIn(t, "in_progress")
	l.post(t, id, "criteria/ac-1", map[string]any{"passed": true, "notes": "seen"}).expectStatus(t, http.StatusOK)
	l.post(t, id, "complete", map[string]any{
		"summary": "built on the branch", "branch": "hdn-1-thing",
		"pr_url": "https://github.com/example/repo/pull/7", "commit_sha": "feedbeef", "verification": "tests pass",
	}).expectStatus(t, http.StatusOK)
	return id, l.evidence(t, id)
}

func TestCompleteOnInReviewUpdatesEvidence(t *testing.T) {
	l := newLifecycle(t)
	id, before := l.inReviewWithEvidence(t)

	var returned evidenceTicket
	l.post(t, id, "complete", map[string]any{
		"summary": "Merged in pull request #7", "branch": "hdn-1-thing-2",
		"pr_url": "https://github.com/example/repo/pull/8", "commit_sha": "0123abcd", "verification": "merged",
	}).expectStatus(t, http.StatusOK).decodeData(t, &returned)

	after := l.evidence(t, id)
	if returned.CommitSHA != "0123abcd" || returned.Status != "in_review" {
		t.Errorf("response = %+v, want the updated ticket", returned)
	}
	if after.Status != "in_review" {
		t.Errorf("status = %s, want in_review", after.Status)
	}
	if after.CompletionSummary != "Merged in pull request #7" || after.Branch != "hdn-1-thing-2" ||
		after.PullRequestURL != "https://github.com/example/repo/pull/8" || after.CommitSHA != "0123abcd" || after.Verification != "merged" {
		t.Errorf("evidence = %+v, want every field replaced", after)
	}
	if before.CompletedAt == nil || after.CompletedAt == nil || !after.CompletedAt.Equal(*before.CompletedAt) {
		t.Errorf("completed_at = %v, want it kept at %v", after.CompletedAt, before.CompletedAt)
	}
	if after.ClosedAt != nil || after.ClosedBy != "" {
		t.Errorf("closed_at = %v, closed_by = %q; want neither set", after.ClosedAt, after.ClosedBy)
	}
	if len(after.CriteriaResults) != 1 || !after.CriteriaResults[0].Passed {
		t.Errorf("criteria results = %+v, want them untouched", after.CriteriaResults)
	}
	logged := false
	for _, m := range l.logMessages(t, id) {
		logged = logged || strings.Contains(m, "Completion evidence updated (commit 0123abcd)")
	}
	if !logged {
		t.Error("the evidence update was not logged")
	}

	// The ticket can still be moved on from in_review as before.
	l.transition(t, id, map[string]any{"status": "done"}).expectStatus(t, http.StatusOK)
}

func TestCompleteOnInReviewKeepsFieldsNotSent(t *testing.T) {
	l := newLifecycle(t)
	id, before := l.inReviewWithEvidence(t)

	l.post(t, id, "complete", map[string]any{"commit_sha": "0123abcd"}).expectStatus(t, http.StatusOK)

	after := l.evidence(t, id)
	if after.CommitSHA != "0123abcd" {
		t.Errorf("commit_sha = %q, want it replaced", after.CommitSHA)
	}
	if after.CompletionSummary != before.CompletionSummary || after.Branch != before.Branch ||
		after.PullRequestURL != before.PullRequestURL || after.Verification != before.Verification {
		t.Errorf("evidence = %+v, want the fields not sent kept from %+v", after, before)
	}
}

func TestCompleteOnInReviewWithNothingToUpdateIsRefused(t *testing.T) {
	l := newLifecycle(t)
	id, before := l.inReviewWithEvidence(t)

	l.post(t, id, "complete", map[string]any{}).expectStatus(t, http.StatusBadRequest)

	if after := l.evidence(t, id); after.CommitSHA != before.CommitSHA || after.CompletionSummary != before.CompletionSummary {
		t.Errorf("evidence changed: %+v", after)
	}
}

// Complete still refuses every status but in_progress and in_review, and a
// first completion still needs a summary.
func TestCompleteRefusesOtherStatuses(t *testing.T) {
	l := newLifecycle(t)
	body := map[string]any{"summary": "late evidence", "commit_sha": "0123abcd"}
	for _, status := range []string{"backlog", "ready", "assigned", "blocked", "changes_requested", "done", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			id := l.ticketIn(t, status)
			before := l.evidence(t, id)

			resp := l.post(t, id, "complete", body).expectStatus(t, http.StatusBadRequest)
			if !strings.Contains(string(resp.Body), "current: "+status) {
				t.Errorf("body = %s, want it to name the status", resp.Body)
			}

			after := l.evidence(t, id)
			if after.Status != status || after.CommitSHA != before.CommitSHA || after.CompletionSummary != before.CompletionSummary {
				t.Errorf("ticket changed: %+v", after)
			}
			if (after.ClosedAt == nil) != (before.ClosedAt == nil) || after.ClosedBy != before.ClosedBy ||
				(after.ClosedAt != nil && !after.ClosedAt.Equal(*before.ClosedAt)) {
				t.Errorf("close fields changed: %v by %q", after.ClosedAt, after.ClosedBy)
			}
		})
	}

	t.Run("in_progress without a summary", func(t *testing.T) {
		id := l.ticketIn(t, "in_progress")
		l.post(t, id, "complete", map[string]any{"commit_sha": "0123abcd"}).expectStatus(t, http.StatusBadRequest)
		if got := l.evidence(t, id).Status; got != "in_progress" {
			t.Errorf("status = %s, want in_progress", got)
		}
	})
}
