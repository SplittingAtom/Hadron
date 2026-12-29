package models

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
