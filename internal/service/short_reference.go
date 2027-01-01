package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// ShortReferenceService turns the short reference of a spec (HDN-S3), an agent
// run (HDN-R12) or a note (HDN-N12) into the UUID the record is stored under.
type ShortReferenceService struct {
	repo *repository.ShortReferenceRepo
}

func NewShortReferenceService(repo *repository.ShortReferenceRepo) *ShortReferenceService {
	return &ShortReferenceService{repo: repo}
}

// Resolve returns the UUID that ref names: ref itself when it is a UUID,
// which is not looked up, or that of the project's record with that
// reference. What names nothing gives an UnknownReferenceError.
func (s *ShortReferenceService) Resolve(ctx context.Context, project *models.Project, kind models.ShortRefKind, ref string) (uuid.UUID, error) {
	if id, err := uuid.Parse(ref); err == nil {
		return id, nil
	}
	named, code, number, ok := models.ParseShortRef(ref)
	if !ok || named != kind {
		return uuid.Nil, &UnknownReferenceError{Kind: kind, Ref: ref, Malformed: true}
	}
	if code != "" && code != project.Code {
		return uuid.Nil, &UnknownReferenceError{Kind: kind, Ref: ref}
	}
	id, err := s.repo.Find(ctx, project.ID, kind, number)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, &UnknownReferenceError{Kind: kind, Ref: ref}
	}
	return id, err
}

// UnknownReferenceError says that a reference names no record of the project.
type UnknownReferenceError struct {
	Kind models.ShortRefKind
	Ref  string
	// Malformed is true when Ref does not have the shape of a reference.
	Malformed bool
}

func (e *UnknownReferenceError) Error() string {
	if e.Malformed {
		return fmt.Sprintf("expected a %s's display id (such as %s) or UUID, got %q", e.Kind, e.Kind.Example(), e.Ref)
	}
	return fmt.Sprintf("no %s %s in this project", e.Kind, e.Ref)
}
