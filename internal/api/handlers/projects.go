package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
)

type ProjectHandler struct {
	svc     *service.ProjectService
	members *repository.MemberRepo
	audit   *service.AuditService
}

// WithAudit records what signed-in people do here.
func (h *ProjectHandler) WithAudit(audit *service.AuditService) *ProjectHandler {
	h.audit = audit
	return h
}

// changedFields names what a project update changes, for the audit log: the
// names of the fields and of the settings, and not their values.
func changedFields(req models.UpdateProjectRequest) map[string]any {
	fields := map[string]any{}
	raw, _ := json.Marshal(req)
	_ = json.Unmarshal(raw, &fields)
	names := []string{}
	for name, value := range fields {
		if settings, ok := value.(map[string]any); ok && name == "settings" {
			for setting := range settings {
				names = append(names, "settings."+setting)
			}
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return map[string]any{"fields": names}
}

// WithMembers lets a Hadron Admin see which projects have no Admin.
func (h *ProjectHandler) WithMembers(members *repository.MemberRepo) *ProjectHandler {
	h.members = members
	return h
}

// markWithoutAdmin tells a Hadron Admin which of the projects have no Admin.
func (h *ProjectHandler) markWithoutAdmin(r *http.Request, projects []models.Project) error {
	session := middleware.GetSession(r.Context())
	if session == nil || session.SiteRole != models.SiteAdmin {
		return nil
	}
	ids := make([]uuid.UUID, len(projects))
	for i, p := range projects {
		ids[i] = p.ID
	}
	without, err := h.members.WithoutAdmin(r.Context(), ids)
	for i, p := range projects {
		projects[i].NoAdmin = without[p.ID]
	}
	return err
}

func NewProjectHandler(svc *service.ProjectService) *ProjectHandler {
	return &ProjectHandler{svc: svc}
}

func (h *ProjectHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.CreateProjectRequest
	if !decodeBody(w, r, &req) {
		return
	}

	var result *models.ProjectWithKey
	created, detail, by := &models.Project{}, map[string]any{"name": req.Name}, middleware.GetProvisioningKey(r.Context())
	create := func(ctx context.Context) (err error) {
		if result, err = h.svc.Create(ctx, req, by); err == nil {
			*created = result.Project
			detail["key_id"] = result.KeyID
		}
		return err
	}
	var err error
	if by != nil {
		err = h.audit.DoWithKey(r.Context(), by, created, models.AuditProjectCreated, detail, create)
	} else {
		err = h.audit.Do(r.Context(), signedIn(r), created, models.AuditProjectCreated, detail, create)
	}
	if err != nil {
		writeProjectError(w, r, err, "failed to create project")
		return
	}

	result.Settings = result.Settings.WithDefaults()
	writeJSON(w, r, http.StatusCreated, result)
}

func (h *ProjectHandler) List(w http.ResponseWriter, r *http.Request) {
	params := parsePagination(r)
	own, err := ownProjectsOf(r, h.members)
	if err != nil {
		writeInternal(w, r, err, "failed to list projects")
		return
	}
	projects, total, err := h.svc.List(r.Context(), params, own.filter(repository.ProjectFilter{Archived: r.URL.Query().Get("archived") == "true"}))
	if err != nil {
		writeInternal(w, r, err, "failed to list projects")
		return
	}
	if projects == nil {
		projects = []models.Project{}
	}
	// Settings are returned as they are in effect: one that was never set
	// carries its default.
	for i := range projects {
		projects[i].Settings = projects[i].Settings.WithDefaults()
		projects[i].YourRole = own.role(projects[i].Slug)
	}
	if err := h.markWithoutAdmin(r, projects); err != nil {
		writeInternal(w, r, err, "failed to list projects")
		return
	}
	writePaginated(w, r, projects, total, params)
}

func (h *ProjectHandler) Get(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	project, err := h.svc.GetBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "project not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to get project")
		return
	}
	project.Settings = project.Settings.WithDefaults()
	project.YourRole = middleware.GetRole(r.Context())
	writeJSON(w, r, http.StatusOK, project)
}

func (h *ProjectHandler) Update(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	var req models.UpdateProjectRequest
	if !decodeBody(w, r, &req) {
		return
	}

	var project *models.Project
	err := h.audit.Do(r.Context(), signedIn(r), middleware.GetProject(r.Context()), models.AuditSettings, changedFields(req), func(ctx context.Context) (err error) {
		project, err = h.svc.Update(ctx, slug, req, middleware.IsOwner(ctx))
		return err
	})
	if err != nil {
		writeProjectError(w, r, err, "failed to update project")
		return
	}
	project.Settings = project.Settings.WithDefaults()
	project.YourRole = middleware.GetRole(r.Context())
	writeJSON(w, r, http.StatusOK, project)
}

// writeProjectError answers a failed project create, update or delete. A
// refused field is 400, an unknown project 404, and a slug or code that is
// taken, or a code that tickets already use, 409. Anything else is 500 with
// fallback as the message: the cause is logged and not sent, because it may be
// the database's own text.
func writeProjectError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var invalid *service.ProjectValidationError
	var duplicate *repository.DuplicateProjectError
	var codeInUse *service.ProjectCodeInUseError
	switch {
	case errors.As(err, &invalid):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	case errors.Is(err, service.ErrOwnerKeyForAgentCap):
		middleware.WriteOwnerRefused(w, r.Context(), err.Error())
	case errors.Is(err, service.ErrOwnerKeyForGitHubSync):
		middleware.WriteOwnerRefused(w, r.Context(), err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "project not found")
	case errors.As(err, &duplicate):
		writeError(w, r, http.StatusConflict, "DUPLICATE_PROJECT_"+strings.ToUpper(duplicate.Field), err.Error())
	case errors.As(err, &codeInUse):
		writeError(w, r, http.StatusConflict, "PROJECT_CODE_IN_USE", err.Error())
	default:
		slog.Error(fallback, "error", err)
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", fallback)
	}
}

// Delete deletes a project and everything in it. Somebody signed in deletes
// only an archived one, and names it.
func (h *ProjectHandler) Delete(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	who, confirm := signedIn(r), r.URL.Query().Get("confirm")
	if who != nil && project.ArchivedAt == nil {
		writeError(w, r, http.StatusConflict, "PROJECT_NOT_ARCHIVED", service.ErrProjectNotArchived.Error())
		return
	}
	if (who != nil || confirm != "") && confirm != project.Name {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "confirm: expected the project's name, exactly as it is written; deleting cannot be undone")
		return
	}
	err := h.audit.Do(r.Context(), who, project, models.AuditProjectDeleted, map[string]any{"name": project.Name}, func(ctx context.Context) error {
		if who != nil {
			return h.svc.DeleteArchived(ctx, project.ID)
		}
		return h.svc.Delete(ctx, project.Slug)
	})
	if errors.Is(err, service.ErrProjectNotArchived) { // restored a moment ago
		writeError(w, r, http.StatusConflict, "PROJECT_NOT_ARCHIVED", err.Error())
		return
	}
	if err != nil {
		writeProjectError(w, r, err, "failed to delete project")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Archive makes a project read-only and takes it out of the lists.
func (h *ProjectHandler) Archive(w http.ResponseWriter, r *http.Request) {
	h.setArchived(w, r, true, models.AuditProjectArchived)
}

// Restore undoes Archive.
func (h *ProjectHandler) Restore(w http.ResponseWriter, r *http.Request) {
	h.setArchived(w, r, false, models.AuditProjectRestored)
}

// setArchived answers with the project. Asked for what is so already, it
// changes and records nothing.
func (h *ProjectHandler) setArchived(w http.ResponseWriter, r *http.Request, archived bool, action models.AuditAction) {
	project := middleware.GetProject(r.Context())
	if (project.ArchivedAt != nil) != archived {
		err := h.audit.Do(r.Context(), signedIn(r), project, action, map[string]any{}, func(ctx context.Context) (err error) {
			project, err = h.svc.SetArchived(ctx, project.ID, archived)
			return err
		})
		if err != nil {
			writeProjectError(w, r, err, "failed to archive or restore the project")
			return
		}
	}
	project.Settings = project.Settings.WithDefaults()
	project.YourRole = middleware.GetRole(r.Context())
	writeJSON(w, r, http.StatusOK, project)
}

// archivedParam is the archived parameter of the project list.
type archivedParam string

func (archivedParam) EnumName() string     { return "archived" }
func (archivedParam) EnumValues() []string { return []string{"true", "false"} }

// keyCaller says who asks about the project's keys.
func keyCaller(r *http.Request) service.KeyCaller {
	return service.KeyCaller{Key: middleware.GetAPIKey(r.Context()), User: signedIn(r), Role: middleware.GetRole(r.Context())}
}

// auditKey runs do, and records what it did to a key when somebody signed in did it.
func (h *ProjectHandler) auditKey(r *http.Request, action models.AuditAction, do func(context.Context) (*models.APIKey, error)) error {
	detail := map[string]any{}
	return h.audit.Do(r.Context(), signedIn(r), middleware.GetProject(r.Context()), action, detail, func(ctx context.Context) error {
		k, err := do(ctx)
		if err != nil {
			return err
		}
		detail["key_id"], detail["name"], detail["access"] = k.ID, k.Name, k.Access
		if k.Personal() {
			detail["owner_id"] = k.OwnerID
		}
		return nil
	})
}

func (h *ProjectHandler) ListKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.svc.ListKeys(r.Context(), chi.URLParam(r, "slug"), keyCaller(r))
	if err != nil {
		writeKeyProblem(w, r, err, "failed to list keys")
		return
	}
	writeJSON(w, r, http.StatusOK, keys)
}

func (h *ProjectHandler) CreateKey(w http.ResponseWriter, r *http.Request) {
	var req models.CreateAPIKeyRequest
	if !decodeBody(w, r, &req) {
		return
	}
	var key *models.APIKeyWithSecret
	err := h.auditKey(r, models.AuditKeyCreated, func(ctx context.Context) (_ *models.APIKey, err error) {
		if key, err = h.svc.CreateKey(ctx, chi.URLParam(r, "slug"), req, keyCaller(r)); err != nil {
			return nil, err
		}
		return &key.APIKey, nil
	})
	if err != nil {
		writeKeyProblem(w, r, err, "")
		return
	}
	writeJSON(w, r, http.StatusCreated, key)
}

func (h *ProjectHandler) RotateKey(w http.ResponseWriter, r *http.Request) {
	keyID, ok := keyIDOf(w, r)
	if !ok {
		return
	}
	var key *models.APIKeyWithSecret
	err := h.auditKey(r, models.AuditKeyRotated, func(ctx context.Context) (_ *models.APIKey, err error) {
		if key, err = h.svc.RotateKey(ctx, chi.URLParam(r, "slug"), keyID, keyCaller(r)); err != nil {
			return nil, err
		}
		return &key.APIKey, nil
	})
	if err != nil {
		writeKeyProblem(w, r, err, "failed to rotate key")
		return
	}
	writeJSON(w, r, http.StatusOK, key)
}

// UpdateKey changes the MCP tools a key sees.
func (h *ProjectHandler) UpdateKey(w http.ResponseWriter, r *http.Request) {
	keyID, ok := keyIDOf(w, r)
	if !ok {
		return
	}
	var req models.UpdateAPIKeyRequest
	if !decodeBody(w, r, &req) {
		return
	}
	var key *models.APIKey
	err := h.auditKey(r, models.AuditKeyChanged, func(ctx context.Context) (_ *models.APIKey, err error) {
		key, err = h.svc.UpdateKey(ctx, chi.URLParam(r, "slug"), keyID, req, keyCaller(r))
		return key, err
	})
	if err != nil {
		writeKeyProblem(w, r, err, "")
		return
	}
	writeJSON(w, r, http.StatusOK, key)
}

func (h *ProjectHandler) DeleteKey(w http.ResponseWriter, r *http.Request) {
	keyID, ok := keyIDOf(w, r)
	if !ok {
		return
	}
	err := h.auditKey(r, models.AuditKeyRevoked, func(ctx context.Context) (*models.APIKey, error) {
		return h.svc.DeleteKey(ctx, chi.URLParam(r, "slug"), keyID, keyCaller(r))
	})
	if err != nil {
		writeKeyProblem(w, r, err, "failed to delete key")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func keyIDOf(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "keyID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid key ID")
	}
	return id, err == nil
}

// writeKeyProblem answers for an error of the key rules. fallback words a fault
// of the server; without one, an error that is not known here is about the
// request.
func writeKeyProblem(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var role *policy.RoleError
	switch {
	case errors.Is(err, service.ErrKeyLimitReached):
		writeError(w, r, http.StatusConflict, "KEY_LIMIT_REACHED", err.Error())
	case errors.Is(err, service.ErrLastKey):
		writeError(w, r, http.StatusConflict, "LAST_KEY", err.Error())
	case errors.Is(err, repository.ErrDuplicateKeyName):
		writeError(w, r, http.StatusConflict, "DUPLICATE_KEY_NAME", err.Error())
	case errors.Is(err, service.ErrOwnerKeyRequired):
		writeError(w, r, http.StatusForbidden, middleware.OwnerKeyRequiredCode, err.Error())
	case errors.Is(err, service.ErrPersonNeeded):
		writeError(w, r, http.StatusForbidden, middleware.SignInRequiredCode, err.Error())
	case errors.Is(err, service.ErrNotYourKey):
		writeError(w, r, http.StatusForbidden, "NOT_YOUR_KEY", err.Error())
	case errors.As(err, &role):
		middleware.WriteRefused(w, err)
	case errors.Is(err, signin.ErrUnavailable):
		writeError(w, r, http.StatusServiceUnavailable, "DIRECTORY_UNAVAILABLE",
			"Catalyst cannot be asked about people now, and a personal key depends on it; try again shortly, or ask the operator whether "+signin.EnvDirectoryKey+" is set")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "key not found")
	case fallback != "":
		writeInternal(w, r, err, fallback)
	default:
		writeRefusal(w, r, err)
	}
}
