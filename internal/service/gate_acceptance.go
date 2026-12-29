package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// The rules of a gate's user acceptance list. Agents write it while the gate
// is open or rejected. People mark it while the gate is submitted: whether the
// caller is one, and whether they may skip, is settled before this is called.

// maxAcceptanceText bounds a step, an expected result, an address and a note.
const maxAcceptanceText = 2000

// acceptanceText checks a text of the list and returns it trimmed.
func acceptanceText(field, value, missing string) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "" && missing != "":
		return "", &InvalidFieldError{Field: field, Message: missing}
	case len(value) > maxAcceptanceText:
		return "", &InvalidFieldError{Field: field, Message: fmt.Sprintf("expected %d characters or fewer, got %d", maxAcceptanceText, len(value))}
	}
	return value, nil
}

const (
	stepMissing   = "an item needs a step: what the person does"
	expectMissing = "an item needs what to expect: what the person should then see"
)

// acceptanceURL checks an item's address. The page makes a link of it, so it
// is http or https and nothing else, and it carries no credentials.
func acceptanceURL(raw string) (string, error) {
	raw, err := acceptanceText("url", raw, "")
	if err != nil || raw == "" {
		return raw, err
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https"):
		return "", &InvalidFieldError{Field: "url", Message: "expected an http or https address"}
	case u.User != nil:
		return "", &InvalidFieldError{Field: "url", Message: "an address with a user name or password in it is not kept"}
	}
	return raw, nil
}

// AddAcceptance adds an item to the list of an open or rejected gate.
func (s *GateService) AddAcceptance(ctx context.Context, gate *models.Gate, req models.AddAcceptanceItemRequest, actor string) (*models.AcceptanceItem, error) {
	item := models.AcceptanceItem{CreatedBy: actor}
	var err error
	if item.Step, err = acceptanceText("step", req.Step, stepMissing); err != nil {
		return nil, err
	}
	if item.Expect, err = acceptanceText("expect", req.Expect, expectMissing); err != nil {
		return nil, err
	}
	if item.URL, err = acceptanceURL(req.URL); err != nil {
		return nil, err
	}
	if len(actor) > maxLaneName {
		return nil, &InvalidFieldError{Field: "agent_id", Message: fmt.Sprintf("expected %d characters or fewer, got %d", maxLaneName, len(actor))}
	}
	if strings.TrimSpace(req.SourceTicket) != "" {
		ticket, err := s.lanes.ticketRef(ctx, gate.ProjectID, "source_ticket", req.SourceTicket)
		if err != nil {
			return nil, err
		}
		item.SourceTicketID = &ticket.ID
	}
	added, err := s.gates.AddAcceptanceItem(ctx, gate.ProjectID, gate.ID, item)
	if errors.Is(err, repository.ErrGateItemSourceTicket) {
		return nil, &InvalidFieldError{Field: "source_ticket", Message: "no ticket " + strings.TrimSpace(req.SourceTicket)}
	}
	return added, s.acceptanceEdit(ctx, gate, err)
}

// UpdateAcceptance corrects an item of an open or rejected gate.
func (s *GateService) UpdateAcceptance(ctx context.Context, projectID, itemID uuid.UUID, req models.UpdateAcceptanceItemRequest) (*models.AcceptanceItem, error) {
	item, gate, err := s.acceptanceItem(ctx, projectID, itemID)
	if err != nil {
		return nil, err
	}
	if req.Step == nil && req.Expect == nil && req.URL == nil {
		return nil, errors.New("nothing to change: send step, expect or url")
	}
	for _, text := range []struct {
		field, missing string
		value          *string
	}{{"step", stepMissing, req.Step}, {"expect", expectMissing, req.Expect}} {
		if text.value == nil {
			continue
		}
		if *text.value, err = acceptanceText(text.field, *text.value, text.missing); err != nil {
			return nil, err
		}
	}
	if req.URL != nil {
		if *req.URL, err = acceptanceURL(*req.URL); err != nil {
			return nil, err
		}
	}
	updated, err := s.gates.UpdateAcceptanceItem(ctx, projectID, item, req.Step, req.Expect, req.URL)
	return updated, s.acceptanceEdit(ctx, gate, err)
}

// DeleteAcceptance takes an item off the list of an open or rejected gate.
func (s *GateService) DeleteAcceptance(ctx context.Context, projectID, itemID uuid.UUID, actor string) error {
	item, gate, err := s.acceptanceItem(ctx, projectID, itemID)
	if err != nil {
		return err
	}
	return s.acceptanceEdit(ctx, gate, s.gates.DeleteAcceptanceItem(ctx, projectID, item, actor))
}

// MarkAcceptance records what a person found.
func (s *GateService) MarkAcceptance(ctx context.Context, projectID, itemID uuid.UUID, req models.MarkAcceptanceRequest, actor string) (*models.AcceptanceItem, error) {
	item, gate, err := s.acceptanceItem(ctx, projectID, itemID)
	if err != nil {
		return nil, err
	}
	if req.Result == "" {
		return nil, &InvalidFieldError{Field: "result", Message: models.EnumMessage(req.Result, "")}
	}
	missing := map[models.AcceptanceResult]string{
		models.AcceptanceFailed:  "a failed item needs a note: say what went wrong",
		models.AcceptanceSkipped: "a skipped item needs a note: say why it cannot be tried",
	}[req.Result]
	note, err := acceptanceText("note", req.Note, missing)
	if err != nil {
		return nil, err
	}
	mark := &models.AcceptanceMark{Result: req.Result, Note: note, MarkedBy: actor}
	return s.mark(ctx, gate, item, req.Submission, mark)
}

// ClearAcceptance takes back the mark of a submission.
func (s *GateService) ClearAcceptance(ctx context.Context, projectID, itemID uuid.UUID, submission int) (*models.AcceptanceItem, error) {
	item, gate, err := s.acceptanceItem(ctx, projectID, itemID)
	if err != nil {
		return nil, err
	}
	return s.mark(ctx, gate, item, submission, nil)
}

func (s *GateService) mark(ctx context.Context, gate *models.Gate, item *models.AcceptanceItem, submission int, mark *models.AcceptanceMark) (*models.AcceptanceItem, error) {
	marked, err := s.gates.MarkAcceptance(ctx, gate.ProjectID, item, submission, mark)
	switch {
	case errors.Is(err, repository.ErrGateNotSubmitted):
		return nil, notSubmitted(s.current(ctx, gate), "tried and marked")
	case errors.Is(err, repository.ErrSubmissionChanged):
		return nil, &GateStateError{Refusal: GateRefusalSubmissionChanged, Message: fmt.Sprintf(
			"gate %s is at submission %d and this mark is for submission %d: the application may have changed, so read the gate and try the item again",
			gate.DisplayID, s.current(ctx, gate).Submission, submission)}
	}
	return marked, err
}

// acceptanceItem finds an item and its gate.
func (s *GateService) acceptanceItem(ctx context.Context, projectID, itemID uuid.UUID) (*models.AcceptanceItem, *models.Gate, error) {
	item, err := s.gates.GetAcceptanceItem(ctx, projectID, itemID)
	if err != nil {
		return nil, nil, err
	}
	gate, err := s.gates.GetByID(ctx, projectID, item.GateID)
	return item, gate, err
}

// acceptanceEdit words the refusal of a change to a list that is being tried.
func (s *GateService) acceptanceEdit(ctx context.Context, gate *models.Gate, err error) error {
	if errors.Is(err, repository.ErrGateNotEditable) {
		return notEditable(s.current(ctx, gate), "its user acceptance list does not change")
	}
	return err
}

// acceptanceIncomplete words the refusal of an approval.
func acceptanceIncomplete(gate *models.Gate, a models.GateAcceptance) error {
	var left []string
	for i, item := range a.Items {
		switch {
		case item.Mark == nil:
			left = append(left, fmt.Sprintf("%d. %q (not marked)", i+1, item.Step))
		case item.Mark.Result == models.AcceptanceFailed:
			left = append(left, fmt.Sprintf("%d. %q (failed: %s)", i+1, item.Step, item.Mark.Note))
		}
	}
	return &GateStateError{Refusal: GateRefusalAcceptance, Message: fmt.Sprintf(
		"gate %s cannot be approved: %d of its %d user acceptance items have not passed: %s; try them, or reject the gate with notes",
		gate.DisplayID, len(left), a.Total, strings.Join(left, "; "))}
}
