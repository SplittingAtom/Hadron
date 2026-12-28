package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/splittingatom/hadron/internal/models"
)

// AttachReferences sets t.References to the tickets of the project that the
// ticket's description, notes, completion summary, verification and evidence
// name by display id. A name with no ticket behind it is left out, so it stays text.
// The stored text is not changed.
func (s *TicketService) AttachReferences(ctx context.Context, projectID uuid.UUID, t *models.Ticket) error {
	texts := [][]string{referencesIn(append([]string{t.Description, t.AgentNotes, t.CompletionSummary, t.Verification}, t.Evidence...)...)}
	resolved, err := s.resolveReferences(ctx, projectID, texts)
	if err != nil {
		return err
	}
	t.References = resolved[0]
	return nil
}

// AttachLogReferences sets References on each entry to the tickets its
// message names. The whole page of entries is resolved with one query.
func (s *TicketService) AttachLogReferences(ctx context.Context, projectID uuid.UUID, entries []models.ExecutionLogEntry) error {
	texts := make([][]string, len(entries))
	for i := range entries {
		texts[i] = referencesIn(entries[i].Message)
	}
	resolved, err := s.resolveReferences(ctx, projectID, texts)
	if err != nil {
		return err
	}
	for i := range entries {
		entries[i].References = resolved[i]
	}
	return nil
}

// referencesIn returns the display ids written in the texts, each once.
func referencesIn(texts ...string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, text := range texts {
		for _, id := range models.FindTicketReferences(text) {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// resolveReferences takes a list of display ids per item and returns, per
// item and in the same order, the references that name a ticket. It makes one
// query for all items, and none when no item names anything.
func (s *TicketService) resolveReferences(ctx context.Context, projectID uuid.UUID, items [][]string) ([][]models.TicketReference, error) {
	var all []string
	seen := map[string]bool{}
	for _, ids := range items {
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				all = append(all, id)
			}
		}
	}
	out := make([][]models.TicketReference, len(items))
	if len(all) == 0 {
		return out, nil
	}
	found, err := s.repo.ResolveReferences(ctx, projectID, all)
	if err != nil {
		return nil, err
	}
	for i, ids := range items {
		for _, id := range ids {
			if ref, ok := found[id]; ok {
				out[i] = append(out[i], ref)
			}
		}
	}
	return out, nil
}
