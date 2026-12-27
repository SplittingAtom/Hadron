package service

import (
	"fmt"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

// DeletedError reports that a request tried to change, or to build on, a
// record that has been deleted. A deleted ticket or spec can still be read by
// id and nothing else. Handlers map it to 409.
type DeletedError struct {
	Kind string // "ticket" or "spec"
	Ref  string // display id when there is one, otherwise the id
	At   time.Time
}

func (e *DeletedError) Error() string {
	return fmt.Sprintf("%s %s was deleted on %s: a deleted %s can be read but not changed",
		e.Kind, e.Ref, e.At.UTC().Format("2006-01-02"), e.Kind)
}

func deletedTicket(t *models.Ticket) *DeletedError {
	ref := t.DisplayID
	if ref == "" {
		ref = t.ID.String()
	}
	return &DeletedError{Kind: "ticket", Ref: ref, At: *t.DeletedAt}
}

func deletedSpec(s *models.Spec) *DeletedError {
	return &DeletedError{Kind: "spec", Ref: s.ID.String(), At: *s.DeletedAt}
}
