package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/signin"
)

// candidatesEach is how many people, and how many groups, a search returns.
const candidatesEach = 10

// MemberService gives people and Catalyst groups their roles in a project.
type MemberService struct {
	tx        *repository.Transactor
	repo      *repository.MemberRepo
	audit     *repository.AuditRepo
	directory signin.Directory
}

// NewMemberService returns the service. directory is nil when people do not
// sign in.
func NewMemberService(tx *repository.Transactor, repo *repository.MemberRepo, audit *repository.AuditRepo, directory signin.Directory) *MemberService {
	return &MemberService{tx: tx, repo: repo, audit: audit, directory: directory}
}

// Role returns the highest role a person has been given in a project.
func (s *MemberService) Role(ctx context.Context, projectID, userID uuid.UUID, groupIDs []string) (models.ProjectRole, error) {
	return s.repo.Role(ctx, projectID, userID, groupIDs)
}

// Visited writes to the audit log, once in a session, that a Hadron Admin
// opened a project they are not a member of.
func (s *MemberService) Visited(ctx context.Context, project *models.Project, session *models.Session) error {
	seen, err := s.repo.Visited(ctx, session.ID, project.ID)
	if err != nil || seen {
		return err
	}
	return s.tx.InTx(ctx, func(ctx context.Context) error {
		first, err := s.repo.NoteVisit(ctx, session.ID, project.ID)
		if err != nil || !first {
			return err
		}
		return s.record(ctx, models.AuditAdminVisit, project, session.User, map[string]any{})
	})
}

// List returns a project's members. A group Catalyst no longer has is marked;
// while Catalyst cannot be asked none is.
func (s *MemberService) List(ctx context.Context, projectID uuid.UUID) ([]models.Member, error) {
	members, err := s.repo.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, m := range members {
		if m.Kind == models.MemberGroup {
			ids = append(ids, m.PrincipalID)
		}
	}
	if len(ids) == 0 {
		return members, nil
	}
	found, err := s.directory.Groups(ctx, ids)
	if err != nil {
		if !errors.Is(err, signin.ErrNoDirectory) {
			slog.Warn("could not ask Catalyst about the groups of a project", "error", err)
		}
		return members, nil
	}
	names := map[uuid.UUID]string{}
	for _, g := range found {
		names[g.ID] = g.Name
	}
	for i, m := range members {
		if m.Kind != models.MemberGroup {
			continue
		}
		if name, there := names[m.PrincipalID]; there {
			members[i].Name = name
		} else {
			members[i].Missing = true
		}
	}
	return members, nil
}

// Search finds people and groups in Catalyst by a part of a name or an email.
func (s *MemberService) Search(ctx context.Context, text string) (*models.Candidates, error) {
	text = strings.TrimSpace(text)
	if n := len([]rune(text)); n < 2 || n > 100 {
		return nil, &InvalidFieldError{Field: "q", Message: "must be 2 to 100 characters"}
	}
	people, morePeople, err := s.directory.SearchPeople(ctx, text, candidatesEach)
	if err != nil {
		return nil, err
	}
	groups, moreGroups, err := s.directory.SearchGroups(ctx, text, candidatesEach)
	if err != nil {
		return nil, err
	}
	out := &models.Candidates{Items: []models.Candidate{}, More: morePeople || moreGroups}
	for _, p := range people {
		out.Items = append(out.Items, models.Candidate{Kind: models.MemberPerson, PrincipalID: p.ID, Name: p.Name, Email: p.Email})
	}
	for _, g := range groups {
		out.Items = append(out.Items, models.Candidate{Kind: models.MemberGroup, PrincipalID: g.ID, Name: g.Name})
	}
	return out, nil
}

// Add gives a person or a group a role. Catalyst has to know them.
func (s *MemberService) Add(ctx context.Context, project *models.Project, by models.User, req models.AddMemberRequest) (*models.Member, error) {
	if err := checkRole(req.Role); err != nil {
		return nil, err
	}
	m := &models.Member{Kind: req.Kind, PrincipalID: req.PrincipalID, Role: req.Role}
	switch req.Kind {
	case models.MemberPerson:
		p, err := s.directory.Lookup(ctx, req.PrincipalID)
		if errors.Is(err, signin.ErrUnknown) || err == nil && !p.Active {
			return nil, &InvalidFieldError{Field: "principal_id", Message: "no active person in Catalyst has this id"}
		}
		if err != nil {
			return nil, err
		}
		m.Name, m.Email = p.Name, p.Email
	case models.MemberGroup:
		found, err := s.directory.Groups(ctx, []uuid.UUID{req.PrincipalID})
		if err != nil {
			return nil, err
		}
		if len(found) != 1 || found[0].ID != req.PrincipalID {
			return nil, &InvalidFieldError{Field: "principal_id", Message: "no group in Catalyst has this id"}
		}
		m.Name = found[0].Name
	default:
		return nil, &InvalidFieldError{Field: "kind", Message: models.EnumMessage(req.Kind, string(req.Kind))}
	}
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.Add(ctx, project.ID, m); err != nil {
			return err
		}
		return s.record(ctx, models.AuditMemberAdded, project, by, memberDetail(m))
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// SetRole changes a member's role.
func (s *MemberService) SetRole(ctx context.Context, project *models.Project, by models.User, id uuid.UUID, role models.ProjectRole) (*models.Member, error) {
	if err := checkRole(role); err != nil {
		return nil, err
	}
	var m *models.Member
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		before, err := s.repo.Lock(ctx, project.ID, id)
		if err != nil {
			return err
		}
		if m = before; before.Role == role {
			return nil
		}
		was := before.Role
		if m, err = s.repo.SetRole(ctx, id, role); err != nil {
			return err
		}
		detail := memberDetail(m)
		detail["was"] = was
		return s.record(ctx, models.AuditMemberChanged, project, by, detail)
	})
	return m, err
}

// Remove takes a member out of a project. The last Admin may go too: Hadron
// Admins still have the project.
func (s *MemberService) Remove(ctx context.Context, project *models.Project, by models.User, id uuid.UUID) error {
	return s.tx.InTx(ctx, func(ctx context.Context) error {
		m, err := s.repo.Remove(ctx, project.ID, id)
		if err != nil {
			return err
		}
		return s.record(ctx, models.AuditMemberRemoved, project, by, memberDetail(m))
	})
}

func (s *MemberService) record(ctx context.Context, action models.AuditAction, project *models.Project, by models.User, detail map[string]any) error {
	return s.audit.Add(ctx, &models.AuditEntry{Action: action, UserID: &by.ID, Actor: by.Name(),
		ProjectID: &project.ID, ProjectSlug: project.Slug, Detail: detail})
}

func memberDetail(m *models.Member) map[string]any {
	return map[string]any{"kind": m.Kind, "principal_id": m.PrincipalID, "name": m.Name, "role": m.Role}
}

func checkRole(role models.ProjectRole) error {
	if role.Rank() == 0 {
		return &InvalidFieldError{Field: "role", Message: models.EnumMessage(role, string(role))}
	}
	return nil
}
