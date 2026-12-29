package middleware

import (
	"net/http"

	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/service"
)

// WriteArchived refuses a write to an archived project.
func WriteArchived(w http.ResponseWriter) {
	writeError(w, http.StatusConflict, "PROJECT_ARCHIVED", service.ErrProjectArchived.Error())
}

// RefuseArchived keeps an archived project read-only, whoever asks. Restoring
// and deleting it are for a Hadron Admin where people sign in, and for whoever
// may delete a project where they do not.
func RefuseArchived(actionOf ActionOf, peopleSignIn bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if project := GetProject(r.Context()); project != nil && project.ArchivedAt != nil && !isSafeMethod(r.Method) {
				action, matched, _ := actionOf(r)
				mayBe := action == policy.Site && (GetSession(r.Context()) != nil || !peopleSignIn)
				if matched && !mayBe {
					WriteArchived(w)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
