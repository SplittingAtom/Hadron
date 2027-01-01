package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// MaxMemoryBody is the longest project memory, in bytes.
const MaxMemoryBody = 4000

// MemoryService holds the rules for project memories: the notes that a later
// session's briefing starts with. In a project with coordinator's notes
// (models.ProjectSettings.KeepsNotes) they are reviewed, edited and pinned, and
// carry models.NoteFields. In every project a deleted one is kept, and can be
// restored or erased.
type MemoryService struct {
	tx   *repository.Transactor
	repo *repository.MemoryRepo
}

func NewMemoryService(tx *repository.Transactor, repo *repository.MemoryRepo) *MemoryService {
	return &MemoryService{tx: tx, repo: repo}
}

// NoteActor is who changes a note. The person behind them, if one is known, is
// in the context (models.WithPerson).
type NoteActor struct {
	Name string
	// Person says that no API key is used: it is somebody in the web UI, whose
	// role, where people have one, lets them work in the project.
	Person bool
	// Coordinator says that the caller stated they coordinate. Nobody checks it.
	Coordinator bool
}

func (a NoteActor) mayCoordinate() bool { return a.Person || a.Coordinator }

var (
	// ErrCoordinatorRequired refuses an agent what a coordinator or a person does.
	ErrCoordinatorRequired = errors.New(`this is for the project's coordinator or a person: if you coordinate, say so with "as_coordinator": true (--coordinator in the CLI). ` +
		"Without it an agent edits only its own note, under the name it was suggested with, while it is unreviewed")
	// ErrNoteNotAccepted refuses to pin a note nobody has accepted.
	ErrNoteNotAccepted = errors.New("only an accepted note can be pinned; accept it first")
	// ErrTooManyPins refuses one pin too many.
	ErrTooManyPins = fmt.Errorf("the project has %d pinned notes, which is the most it may have; unpin one first", models.MaxPinnedNotes)
)

// NoteChangedError refuses a change that started from an older version.
type NoteChangedError struct {
	Note *models.ProjectMemory
	From int
}

func (e *NoteChangedError) Error() string {
	return fmt.Sprintf("note %s is at version %d, changed by %s, and your change started from version %d; read it and try again",
		e.Note.DisplayID, e.Note.Version, e.Note.UpdatedBy, e.From)
}

// InvalidMemoryError says why a memory was refused. Handlers answer it with
// 400.
type InvalidMemoryError struct{ Message string }

func (e *InvalidMemoryError) Error() string { return e.Message }

// shown is a memory as the project shows it: without NoteFields when it does
// not keep notes.
func shown(project *models.Project, m *models.ProjectMemory) *models.ProjectMemory {
	if !project.Settings.KeepsNotes() {
		m.NoteFields = nil
	}
	return m
}

func checkMemoryBody(body string) error {
	if body == "" {
		return &InvalidMemoryError{Message: "body is required"}
	}
	if len(body) > MaxMemoryBody {
		return &InvalidMemoryError{Message: fmt.Sprintf("body must be %d characters or fewer — memories should be concise", MaxMemoryBody)}
	}
	return nil
}

// noteText is what is stored of a text that somebody sent.
func noteText(sent string) string { return strings.TrimSpace(models.WithoutKeys(sent)) }

func noteTitle(sent string) (string, error) {
	title := strings.Join(strings.Fields(models.WithoutKeys(sent)), " ")
	if n := utf8.RuneCountInString(title); n > models.MaxNoteTitle {
		return "", &InvalidFieldError{Field: "title", Message: fmt.Sprintf("expected %d characters or fewer, got %d", models.MaxNoteTitle, n)}
	}
	return title, nil
}

// noteReview is the review date of a note: the one sent, or for a plan without
// one the date models.PlanReviewDays after it was created.
func noteReview(sent string, kind models.NoteType, created time.Time) (string, error) {
	sent = strings.TrimSpace(sent)
	if sent == "" {
		if kind == models.NotePlan {
			return created.UTC().AddDate(0, 0, models.PlanReviewDays).Format(models.NoteDate), nil
		}
		return "", nil
	}
	if day, err := time.Parse(models.NoteDate, sent); err != nil || day.Year() < 1 {
		return "", &InvalidFieldError{Field: "review_on", Message: fmt.Sprintf("expected a date, such as 2026-01-31, got %q", sent)}
	}
	return sent, nil
}

// Create stores a memory, in a project with notes as a suggestion. A refusal is
// an InvalidMemoryError or an InvalidFieldError.
func (s *MemoryService) Create(ctx context.Context, project *models.Project, req models.CreateMemoryRequest) (*models.ProjectMemory, error) {
	m := &models.ProjectMemory{Body: strings.TrimSpace(req.Body), Author: req.Author}
	if project.Settings.KeepsNotes() {
		m.Body = noteText(req.Body)
		title, err := noteTitle(req.Title)
		if err != nil {
			return nil, err
		}
		review, err := noteReview(req.ReviewOn, req.Type, time.Now())
		if err != nil {
			return nil, err
		}
		m.NoteFields = &models.NoteFields{Title: title, Type: req.Type, ReviewOn: review}
	}
	if err := checkMemoryBody(m.Body); err != nil {
		return nil, err
	}
	m, err := s.repo.Create(ctx, project.ID, m)
	if err != nil {
		return nil, err
	}
	return shown(project, m), nil
}

// List returns a page of the memories a filter selects, newest first.
func (s *MemoryService) List(ctx context.Context, project *models.Project, f models.NoteFilter, page models.PaginationParams) ([]models.ProjectMemory, error) {
	memories, err := s.repo.List(ctx, project.ID, f, page)
	for i := range memories {
		shown(project, &memories[i])
	}
	return memories, err
}

// Page is List with how many the filter selects in all. Words are looked for in
// the titles too, where the project shows them.
func (s *MemoryService) Page(ctx context.Context, project *models.Project, f models.NoteFilter, page models.PaginationParams) ([]models.ProjectMemory, int, error) {
	f.InTitle = project.Settings.KeepsNotes()
	total, err := s.repo.Count(ctx, project.ID, f)
	if err != nil {
		return nil, 0, err
	}
	memories, err := s.List(ctx, project, f, page)
	return memories, total, err
}

// Counts returns how many notes the project has of each kind.
func (s *MemoryService) Counts(ctx context.Context, project *models.Project) (*models.NoteCounts, error) {
	return s.repo.Counts(ctx, project.ID)
}

// Get returns a memory, a removed one too. It returns pgx.ErrNoRows when the
// project has none with that id, as everything below does.
func (s *MemoryService) Get(ctx context.Context, project *models.Project, id uuid.UUID) (*models.ProjectMemory, error) {
	m, err := s.repo.Get(ctx, project.ID, id)
	if err != nil {
		return nil, err
	}
	return shown(project, m), nil
}

// History returns every version of a note, the newest first.
func (s *MemoryService) History(ctx context.Context, project *models.Project, id uuid.UUID) ([]models.NoteVersion, error) {
	if _, err := s.repo.Get(ctx, project.ID, id); err != nil {
		return nil, err
	}
	return s.repo.History(ctx, id)
}

// change locks a note and hands it to edit, which changes it or refuses. What
// edit returns false for is left as it is.
func (s *MemoryService) change(ctx context.Context, project *models.Project, id uuid.UUID, change models.NoteChange, by NoteActor, edit func(context.Context, *models.ProjectMemory) (bool, error)) (*models.ProjectMemory, error) {
	var m *models.ProjectMemory
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		if change == models.NoteChangePinned {
			if err := s.repo.LockPins(ctx, project.ID); err != nil {
				return err
			}
		}
		var err error
		if m, err = s.repo.Lock(ctx, project.ID, id); err != nil {
			return err
		}
		if changed, err := edit(ctx, m); err != nil || !changed {
			return err
		}
		m, err = s.repo.Save(ctx, m, change, by.Name, by.Coordinator)
		return err
	})
	if err != nil {
		return nil, err
	}
	return shown(project, m), nil
}

func removedNote(m *models.ProjectMemory) error {
	return &DeletedError{Kind: "note", Ref: m.DisplayID, At: m.UpdatedAt}
}

// wrote reports whether the note is a suggestion of by's. An agent is known by
// the name it gives, and where a person is behind the one or the other, by them
// too.
func (by NoteActor) wrote(ctx context.Context, m *models.ProjectMemory) bool {
	person := models.PersonID(ctx)
	same := person == nil && m.AuthorID == nil || person != nil && m.AuthorID != nil && *person == *m.AuthorID
	return same && m.Author != "" && m.Author == by.Name
}

// Edit changes what a note says. An agent may edit its own while it is
// unreviewed, and it stays so. A coordinator or a person may edit any, which
// accepts it. Besides the refusals of Create there are ErrCoordinatorRequired,
// DeletedError and NoteChangedError.
func (s *MemoryService) Edit(ctx context.Context, project *models.Project, id uuid.UUID, req models.UpdateMemoryRequest, by NoteActor) (*models.ProjectMemory, error) {
	if req.Version < 1 {
		return nil, &InvalidFieldError{Field: "version", Message: "is required: the version the edit started from, as the note was read"}
	}
	if req.Title == nil && req.Body == nil && req.Type == nil && req.ReviewOn == nil {
		return nil, &InvalidMemoryError{Message: "nothing to change: send title, body, type or review_on"}
	}
	return s.change(ctx, project, id, models.NoteChangeEdited, by, func(ctx context.Context, m *models.ProjectMemory) (bool, error) {
		switch {
		case !by.mayCoordinate() && !by.wrote(ctx, m):
			return false, ErrCoordinatorRequired
		case m.Status == models.NoteRemoved:
			return false, removedNote(m)
		case m.Version != req.Version:
			return false, &NoteChangedError{Note: m, From: req.Version}
		case !by.mayCoordinate() && m.Status != models.NoteUnreviewed:
			return false, ErrCoordinatorRequired
		}
		var err error
		if req.Body != nil {
			m.Body = noteText(*req.Body)
			if err := checkMemoryBody(m.Body); err != nil {
				return false, err
			}
		}
		if req.Title != nil {
			if m.Title, err = noteTitle(*req.Title); err != nil {
				return false, err
			}
		}
		if req.Type != nil {
			m.Type = *req.Type
		}
		if req.ReviewOn != nil {
			m.ReviewOn = *req.ReviewOn
		}
		if m.ReviewOn, err = noteReview(m.ReviewOn, m.Type, m.CreatedAt); err != nil {
			return false, err
		}
		if by.mayCoordinate() {
			m.Status = models.NoteAccepted
		}
		return true, nil
	})
}

// act is what Accept, Pin, Unpin and Restore have in common: who may, and that
// the note is the one the caller read, when they say which.
func (s *MemoryService) act(ctx context.Context, project *models.Project, id uuid.UUID, change models.NoteChange, version *int, by NoteActor, edit func(context.Context, *models.ProjectMemory) (bool, error)) (*models.ProjectMemory, error) {
	return s.change(ctx, project, id, change, by, func(ctx context.Context, m *models.ProjectMemory) (bool, error) {
		switch {
		case !by.mayCoordinate():
			return false, ErrCoordinatorRequired
		case m.Status == models.NoteRemoved && change != models.NoteChangeRestored:
			return false, removedNote(m)
		case version != nil && *version != m.Version:
			return false, &NoteChangedError{Note: m, From: *version}
		}
		return edit(ctx, m)
	})
}

// Accept marks a note as reviewed. One that is accepted stays as it is.
func (s *MemoryService) Accept(ctx context.Context, project *models.Project, id uuid.UUID, version *int, by NoteActor) (*models.ProjectMemory, error) {
	return s.act(ctx, project, id, models.NoteChangeAccepted, version, by, func(_ context.Context, m *models.ProjectMemory) (bool, error) {
		changed := m.Status != models.NoteAccepted
		m.Status = models.NoteAccepted
		return changed, nil
	})
}

// Pin pins an accepted note, at most models.MaxPinnedNotes of a project.
func (s *MemoryService) Pin(ctx context.Context, project *models.Project, id uuid.UUID, version *int, by NoteActor) (*models.ProjectMemory, error) {
	return s.act(ctx, project, id, models.NoteChangePinned, version, by, func(ctx context.Context, m *models.ProjectMemory) (bool, error) {
		if m.Pinned {
			return false, nil
		}
		if m.Status != models.NoteAccepted {
			return false, ErrNoteNotAccepted
		}
		counts, err := s.repo.Counts(ctx, project.ID)
		if err != nil {
			return false, err
		}
		if counts.Pinned >= models.MaxPinnedNotes {
			return false, ErrTooManyPins
		}
		m.Pinned = true
		return true, nil
	})
}

// Unpin undoes Pin.
func (s *MemoryService) Unpin(ctx context.Context, project *models.Project, id uuid.UUID, version *int, by NoteActor) (*models.ProjectMemory, error) {
	return s.act(ctx, project, id, models.NoteChangeUnpinned, version, by, func(_ context.Context, m *models.ProjectMemory) (bool, error) {
		changed := m.Pinned
		m.Pinned = false
		return changed, nil
	})
}

// Restore undoes Delete: the note has the status it had, and no pin. A note
// that is not removed stays as it is.
func (s *MemoryService) Restore(ctx context.Context, project *models.Project, id uuid.UUID, version *int, by NoteActor) (*models.ProjectMemory, error) {
	return s.act(ctx, project, id, models.NoteChangeRestored, version, by, func(ctx context.Context, m *models.ProjectMemory) (_ bool, err error) {
		if m.Status != models.NoteRemoved {
			return false, nil
		}
		m.RemovalReason = ""
		m.Status, err = s.repo.StatusBefore(ctx, m.ID)
		return true, err
	})
}

// Delete removes a memory from everywhere memories are read. Whoever may work
// in the project may. A memory that is removed is not there to delete.
func (s *MemoryService) Delete(ctx context.Context, project *models.Project, id uuid.UUID, reason models.NoteRemovalReason, by NoteActor) error {
	_, err := s.change(ctx, project, id, models.NoteChangeRemoved, by, func(_ context.Context, m *models.ProjectMemory) (bool, error) {
		if m.Status == models.NoteRemoved {
			return false, pgx.ErrNoRows
		}
		m.Status, m.Pinned, m.RemovalReason = models.NoteRemoved, false, reason
		return true, nil
	})
	return err
}

// Erase deletes a memory, removed or not, and its history for good, and returns
// its reference. Whether the caller is a Project Admin is settled before this
// is called.
func (s *MemoryService) Erase(ctx context.Context, project *models.Project, id uuid.UUID) (ref string, err error) {
	return s.repo.Erase(ctx, project.ID, id)
}
