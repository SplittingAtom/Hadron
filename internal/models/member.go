package models

import (
	"time"

	"github.com/google/uuid"
)

// ProjectRole is what a person may do in a project.
type ProjectRole string

const (
	RoleViewer      ProjectRole = "viewer"
	RoleContributor ProjectRole = "contributor"
	RoleAdmin       ProjectRole = "admin"
)

// ProjectRoles lists the roles, the least first.
var ProjectRoles = []ProjectRole{RoleViewer, RoleContributor, RoleAdmin}

// EnumValues lists the roles for the OpenAPI document.
func (ProjectRole) EnumValues() []string {
	return []string{string(RoleViewer), string(RoleContributor), string(RoleAdmin)}
}

// EnumName is what an error message calls the field.
func (ProjectRole) EnumName() string { return "role" }

// Rank orders the roles: each may do all that a lower one may. It is 0 for no
// role, and for a value that is none.
func (r ProjectRole) Rank() int {
	for i, known := range ProjectRoles {
		if r == known {
			return i + 1
		}
	}
	return 0
}

// Title is the role's name for a person to read.
func (r ProjectRole) Title() string {
	switch r {
	case RoleViewer:
		return "Viewer"
	case RoleContributor:
		return "Contributor"
	case RoleAdmin:
		return "Project Admin"
	}
	return "none"
}

// MemberKind says what a member is.
type MemberKind string

const (
	MemberPerson MemberKind = "person"
	MemberGroup  MemberKind = "group"
)

// EnumValues lists the kinds for the OpenAPI document.
func (MemberKind) EnumValues() []string { return []string{string(MemberPerson), string(MemberGroup)} }

// EnumName is what an error message calls the field.
func (MemberKind) EnumName() string { return "kind" }

// Member is a person or a Catalyst group with a role in a project. PrincipalID
// is Catalyst's id for them; the name and email are what Catalyst said when
// they were added.
type Member struct {
	ID          uuid.UUID   `json:"id"`
	Kind        MemberKind  `json:"kind"`
	PrincipalID uuid.UUID   `json:"principal_id"`
	Role        ProjectRole `json:"role"`
	Name        string      `json:"name"`
	Email       string      `json:"email,omitempty"`
	// Missing says Catalyst has no such group any more, so it matches nobody.
	Missing   bool      `json:"missing,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AddMemberRequest gives somebody, or a group, a role in a project.
type AddMemberRequest struct {
	Kind        MemberKind  `json:"kind" openapi:"required"`
	PrincipalID uuid.UUID   `json:"principal_id" openapi:"required"`
	Role        ProjectRole `json:"role" openapi:"required"`
}

// UpdateMemberRequest changes a member's role.
type UpdateMemberRequest struct {
	Role ProjectRole `json:"role" openapi:"required"`
}

// Candidate is a person or a group in Catalyst who could be added.
type Candidate struct {
	Kind        MemberKind `json:"kind"`
	PrincipalID uuid.UUID  `json:"principal_id"`
	Name        string     `json:"name"`
	Email       string     `json:"email,omitempty"`
}

// Candidates answers a search: people first, then groups, some of each. More
// says there are others that a longer text would narrow down.
type Candidates struct {
	Items []Candidate `json:"items"`
	More  bool        `json:"more"`
}
