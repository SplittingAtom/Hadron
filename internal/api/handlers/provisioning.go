package handlers

import (
	"context"
	"net/http"

	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// ProvisioningHandler is the provisioning keys, for Hadron Admins, and the
// revoking that such a key does itself. Creating a project with one is
// ProjectHandler.Create.
type ProvisioningHandler struct {
	svc   *service.ProvisioningService
	audit *service.AuditService
}

func NewProvisioningHandler(svc *service.ProvisioningService, audit *service.AuditService) *ProvisioningHandler {
	return &ProvisioningHandler{svc: svc, audit: audit}
}

func (h *ProvisioningHandler) List(w http.ResponseWriter, r *http.Request) {
	keys, err := h.svc.List(r.Context())
	if err != nil {
		writeInternal(w, r, err, "failed to list provisioning keys")
		return
	}
	writeJSON(w, r, http.StatusOK, keys)
}

func (h *ProvisioningHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.CreateProvisioningKeyRequest
	if !decodeBody(w, r, &req) {
		return
	}
	who, detail := signedIn(r), map[string]any{}
	var key *models.ProvisioningKeyWithSecret
	err := h.audit.Do(r.Context(), who, nil, models.AuditProvisioningKeyCreated, detail, func(ctx context.Context) (err error) {
		if key, err = h.svc.CreateKey(ctx, req, who.ID); err == nil {
			detail["provisioning_key_id"], detail["name"], detail["expires_at"] = key.ID, key.Name, key.ExpiresAt
		}
		return err
	})
	if err != nil {
		writeKeyProblem(w, r, err, "")
		return
	}
	writeJSON(w, r, http.StatusCreated, key)
}

func (h *ProvisioningHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	id, ok := keyIDOf(w, r)
	if !ok {
		return
	}
	detail := map[string]any{"provisioning_key_id": id}
	err := h.audit.Do(r.Context(), signedIn(r), nil, models.AuditProvisioningKeyRevoked, detail, func(ctx context.Context) error {
		key, err := h.svc.RevokeKey(ctx, id)
		if err == nil {
			detail["name"] = key.Name
		}
		return err
	})
	if err != nil {
		writeKeyProblem(w, r, err, "failed to revoke the provisioning key")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RevokeMade revokes a project's key that the request's provisioning key made.
func (h *ProvisioningHandler) RevokeMade(w http.ResponseWriter, r *http.Request) {
	id, ok := keyIDOf(w, r)
	if !ok {
		return
	}
	by, project, detail := middleware.GetProvisioningKey(r.Context()), &models.Project{}, map[string]any{"key_id": id}
	err := h.audit.DoWithKey(r.Context(), by, project, models.AuditKeyRevoked, detail, func(ctx context.Context) error {
		key, of, err := h.svc.RevokeMade(ctx, by, id)
		if err == nil {
			*project = *of
			detail["name"], detail["access"] = key.Name, key.Access
		}
		return err
	})
	if err != nil {
		writeKeyProblem(w, r, err, "failed to revoke the key")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
