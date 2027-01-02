// Package policy answers one question in one place: may this person do this in
// this project. Every route names its action in internal/api/access.go, and a
// handler whose rule depends on the body of a request asks here too.
//
// It is about people who are signed in, and the API keys that are held to their
// rights (models.APIKey.Held). Any other key and, while sign-in is not required,
// a request with neither keep the rules in internal/api/middleware.
package policy

import (
	"errors"

	"github.com/splittingatom/hadron/internal/models"
)

// Action is a kind of thing a request does, as far as roles tell them apart.
type Action string

const (
	// Public holds nothing of any project.
	Public Action = "public"
	// Own spans projects, and is answered for those the caller may see.
	Own Action = "own"
	// Read is anything that changes nothing in a project.
	Read Action = "read"
	// Work is creating and editing: tickets, specs, decisions, notes,
	// sub-projects, lanes and everything that runs in them.
	Work Action = "work"
	// Delete is deleting a ticket, a spec or a sub-project.
	Delete Action = "delete"
	// ApproveSpec is moving a spec to approved.
	ApproveSpec Action = "approve_spec"
	// Decide is deciding a gate, reopening a ticket, changing an agent cap,
	// erasing a note and approving what makes a benchmark looser.
	Decide Action = "decide"
	// OwnKeys is what everyone with a role does with API keys of their own. The
	// project's keys, and other people's, take Manage.
	OwnKeys Action = "own_keys"
	// Manage is the project's settings, members and keys.
	Manage Action = "manage"
	// Site is creating, archiving, restoring and deleting projects.
	Site Action = "site"
)

// needs is the least role in the project each action takes. An action that is
// not here takes no role in a project.
var needs = map[Action]models.ProjectRole{
	Read:        models.RoleViewer,
	OwnKeys:     models.RoleViewer,
	Work:        models.RoleContributor,
	Delete:      models.RoleAdmin,
	ApproveSpec: models.RoleAdmin,
	Decide:      models.RoleAdmin,
	Manage:      models.RoleAdmin,
}

// ErrHidden is the answer for a project the person has no role in. It is told
// as if there were no such project.
var ErrHidden = errors.New("project not found")

// RoleError refuses an action that takes more than the person's role.
type RoleError struct{ Needed string }

func (e *RoleError) Error() string { return "this takes the role " + e.Needed }

// Role is the role a person has in a project: the one they were given, unless
// they are a Hadron Admin, who is an Admin of every project.
func Role(site models.SiteRole, given models.ProjectRole) models.ProjectRole {
	if site == models.SiteAdmin {
		return models.RoleAdmin
	}
	return given
}

// ErrNoKey refuses what takes a person: no API key has a Project Admin's rights.
var ErrNoKey = errors.New("this takes a Project Admin who is signed in to the web UI; no API key can do it")

// CheckKey says whether an API key with these rights may do this. The error is
// ErrNoKey or a RoleError.
func CheckKey(rights models.ProjectRole, action Action) error {
	least, inProject := needs[action]
	switch {
	case action == Public || action == Own:
		return nil
	case !inProject || action == OwnKeys || least == models.RoleAdmin:
		return ErrNoKey
	case rights.Rank() < least.Rank():
		return &RoleError{Needed: least.Title()}
	}
	return nil
}

// Check says whether a person may do this. role is what Role returned for the
// project, empty for none and for an action outside a project. The error is
// ErrHidden or a RoleError.
func Check(site models.SiteRole, role models.ProjectRole, action Action) error {
	switch action {
	case Public, Own:
		return nil
	case Site:
		if site == models.SiteAdmin {
			return nil
		}
		return &RoleError{Needed: "Hadron Admin"}
	}
	least, known := needs[action]
	switch {
	case !known:
		// Refused rather than let through: a mistake must not open anything.
		return &RoleError{Needed: "nobody has: this action has no rule"}
	case role.Rank() == 0:
		return ErrHidden
	case role.Rank() < least.Rank():
		return &RoleError{Needed: least.Title()}
	}
	return nil
}
