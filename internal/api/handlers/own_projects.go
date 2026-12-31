package handlers

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/repository"
)

// RolesOf finds the projects a person has a role in, by slug.
type RolesOf interface {
	Roles(ctx context.Context, userID uuid.UUID, groupIDs []string) (map[string]models.ProjectRole, error)
}

// ownProjects is which projects a request that spans projects is answered for.
type ownProjects struct {
	session *models.Session
	roles   map[string]models.ProjectRole
}

// ownProjectsOf finds them. A signed-in person sees the projects they have a
// role in, and a Hadron Admin every one. A request without a session sees
// every one too, as without sign-in, unless sign-in is required: then it has a
// key, and sees the key's project.
func ownProjectsOf(r *http.Request, roles RolesOf) (ownProjects, error) {
	own := ownProjects{session: middleware.GetSession(r.Context())}
	if key, project := middleware.GetAPIKey(r.Context()), middleware.GetProject(r.Context()); own.session == nil && key != nil && key.PeopleDecide && project != nil {
		own.roles = map[string]models.ProjectRole{project.Slug: key.Rights}
		return own, nil
	}
	if own.session == nil || own.session.SiteRole == models.SiteAdmin {
		return own, nil
	}
	var err error
	own.roles, err = roles.Roles(r.Context(), own.session.User.ID, own.session.GroupIDs)
	return own, err
}

// role is the person's role in a project, and empty with nobody signed in.
func (o ownProjects) role(slug string) models.ProjectRole {
	if o.session == nil {
		return ""
	}
	return policy.Role(o.session.SiteRole, o.roles[slug])
}

// allowed says whether they may do this in a project.
func (o ownProjects) allowed(slug string, action policy.Action) error {
	if o.session == nil {
		return nil
	}
	return policy.Check(o.session.SiteRole, o.role(slug), action)
}

// filter narrows what was asked for to what they may see. A project that was
// asked for and is hidden from them is left out, as one that does not exist is.
func (o ownProjects) filter(asked repository.ProjectFilter) repository.ProjectFilter {
	if o.roles == nil {
		return asked
	}
	mine := repository.ProjectFilter{On: true, Archived: asked.Archived}
	for slug := range o.roles {
		if !asked.On || slices.Contains(asked.Slugs, slug) {
			mine.Slugs = append(mine.Slugs, slug)
		}
	}
	return mine
}
