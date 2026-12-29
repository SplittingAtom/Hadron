package policy

import (
	"errors"
	"testing"

	"github.com/splittingatom/hadron/internal/models"
)

func TestCheck(t *testing.T) {
	const user, admin = models.SiteUser, models.SiteAdmin
	for _, tc := range []struct {
		site   models.SiteRole
		role   models.ProjectRole
		action Action
		want   string
	}{
		{user, "", Public, ""}, {user, "", Own, ""},
		{user, "", Read, "project not found"}, {user, "viewer", Read, ""},
		{user, "viewer", Work, "this takes the role Contributor"}, {user, "contributor", Work, ""},
		{user, "contributor", Delete, "this takes the role Project Admin"}, {user, "admin", Delete, ""},
		{user, "contributor", ApproveSpec, "this takes the role Project Admin"}, {user, "admin", Decide, ""}, {user, "admin", Manage, ""},
		{user, "admin", Site, "this takes the role Hadron Admin"}, {admin, "", Site, ""},
		{user, "owner", Read, "project not found"}, // not a role
		{admin, "admin", "made up", "this takes the role nobody has: this action has no rule"},
	} {
		got := ""
		if err := Check(tc.site, tc.role, tc.action); err != nil {
			got = err.Error()
			if tc.want == "project not found" && !errors.Is(err, ErrHidden) {
				t.Errorf("%v is not ErrHidden", err)
			}
		}
		if got != tc.want {
			t.Errorf("%s %s %s: %q, want %q", tc.site, tc.role, tc.action, got, tc.want)
		}
	}
	if Role(admin, "") != models.RoleAdmin || Role(user, "viewer") != models.RoleViewer {
		t.Error("Role")
	}
	if models.ProjectRole("x").Title() != "none" || len(models.RoleAdmin.EnumValues()) != 3 {
		t.Error("the roles' names")
	}
}
