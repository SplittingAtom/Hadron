package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

type ProjectService struct {
	repo    *repository.ProjectRepo
	subRepo *repository.SubProjectRepo
	keyRepo *repository.APIKeyRepo
	// peopleDecide: see LeaveDecisionsToPeople.
	peopleDecide bool
}

// LeaveDecisionsToPeople ends what an owner key may do beyond an agent key:
// deciding gates, reopening tickets and setting agent caps are then for a
// signed-in Project Admin. It is how a server runs that requires sign-in.
func (s *ProjectService) LeaveDecisionsToPeople() { s.peopleDecide = true }

func NewProjectService(repo *repository.ProjectRepo, subRepo *repository.SubProjectRepo, keyRepo *repository.APIKeyRepo) *ProjectService {
	return &ProjectService{repo: repo, subRepo: subRepo, keyRepo: keyRepo}
}

// ProjectValidationError says that a field of a project create or update
// request was refused, and why. Handlers answer it with 400.
type ProjectValidationError struct {
	Field   string
	Message string
}

func (e *ProjectValidationError) Error() string { return e.Message }

func invalidProject(field, format string, args ...any) error {
	return &ProjectValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// The longest value each project column holds. A longer one is refused here,
// so it is a 400 that names the field and not a database error.
var projectFieldLimits = []struct {
	field string
	max   int
}{{"name", 255}, {"slug", 100}, {"repository", 500}, {"default_branch", 100}}

// checkProjectLengths takes the values of the fields in projectFieldLimits,
// in that order.
func checkProjectLengths(values ...string) error {
	for i, limit := range projectFieldLimits {
		if n := utf8.RuneCountInString(values[i]); n > limit.max {
			return invalidProject(limit.field, "%s is too long: %d characters, the limit is %d", limit.field, n, limit.max)
		}
	}
	return nil
}

// ProjectCodeInUseError is returned when a project's code would change while
// the project has tickets. Handlers answer it with 409.
type ProjectCodeInUseError struct {
	Current   string
	Requested string
}

func (e *ProjectCodeInUseError) Error() string {
	return fmt.Sprintf("code cannot change from %s to %s: the project has tickets, and their ids (%s-1, ...) keep the code they were created with, "+
		"so a new code would leave two prefixes in one project; a code can change only while the project has no tickets",
		e.Current, e.Requested, e.Current)
}

// ErrOwnerKeyForAgentCap is returned when default_agent_cap is changed by
// anyone but an owner key of the project. Handlers answer it with 403.
var ErrOwnerKeyForAgentCap = errors.New("settings.default_agent_cap: an owner API key for this project is required to change the default agent cap; " +
	"an agent key and the web UI cannot change it. The owner changes it with `hadron settings set default-agent-cap N`")

// ErrOwnerKeyForGitHubSync is returned when github_sync is changed by anyone
// but an owner key of the project. Handlers answer it with 403.
var ErrOwnerKeyForGitHubSync = errors.New("settings.github_sync: an owner API key for this project is required to turn the GitHub sync on or off, " +
	"because with merged_means_done it lets merges on GitHub close this project's tickets; " +
	"an agent key and the web UI cannot change it. The owner changes it with `hadron settings set github-sync on`")

// ownerSettings is what checkProjectSettings needs to know about the caller
// and the project when a request names a setting that is the owner's: whether
// the key is an owner key of the project, and what each such setting is now.
// A request that names the value in effect changes nothing, so it is taken
// from anyone, and a client may send back the settings it read.
type ownerSettings struct {
	owner      bool
	agentCap   int
	githubSync bool
}

// checkProjectSettings checks the settings a create or update request sent:
// each value against its range (models.ProjectSettings.Validate), and that a
// new default_agent_cap comes with an owner key. current is the cap new lanes
// get now: a request that names it changes nothing, so it is taken from
// anyone, and a client may send back the settings it read. A refused value is
// a ProjectValidationError naming the setting.
func checkProjectSettings(settings *models.ProjectSettings, now ownerSettings) error {
	owner, current := now.owner, now.agentCap
	if settings == nil {
		return nil
	}
	if err := settings.Validate(); err != nil {
		var refused *models.SettingError
		if errors.As(err, &refused) {
			return &ProjectValidationError{Field: refused.Field, Message: refused.Error()}
		}
		return err
	}
	if settings.DefaultAgentCap != nil && !owner {
		if *settings.DefaultAgentCap != current {
			return ErrOwnerKeyForAgentCap
		}
		// Nothing changes, and nothing is stored: the project keeps
		// following the default until its owner sets a cap.
		settings.DefaultAgentCap = nil
	}
	if settings.GitHubSync != nil && !owner {
		if *settings.GitHubSync != now.githubSync {
			return ErrOwnerKeyForGitHubSync
		}
		settings.GitHubSync = nil
	}
	return nil
}

func (s *ProjectService) Create(ctx context.Context, req models.CreateProjectRequest) (*models.ProjectWithKey, error) {
	if req.Name == "" {
		return nil, invalidProject("name", "name is required")
	}
	if req.Slug == "" {
		return nil, invalidProject("slug", "slug is required")
	}
	// Tickets take their display ids from the code, so a project needs one
	// from the start. A project that predates this rule gets its code from
	// `hadron project import --code`.
	if req.Code == "" {
		return nil, invalidProject("code", "code is required: the short prefix of the project's ticket ids, such as HDN for HDN-1; %s", models.ProjectCodeRule)
	}
	if !models.ValidProjectCode(req.Code) {
		return nil, invalidProject("code", "code %q is not valid: %s", req.Code, models.ProjectCodeRule)
	}
	if err := checkProjectLengths(req.Name, req.Slug, req.Repository, req.DefaultBranch); err != nil {
		return nil, err
	}
	if req.DefaultBranch == "" {
		req.DefaultBranch = "main"
	}
	// A project has no owner key until one is created on the server, so
	// nobody creating it can set what only an owner key may.
	if err := checkProjectSettings(req.Settings, ownerSettings{agentCap: models.DefaultAgentCap}); err != nil {
		return nil, err
	}

	apiKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("generate API key: %w", err)
	}

	p := &models.Project{
		Name:          req.Name,
		Slug:          req.Slug,
		Code:          req.Code,
		Description:   req.Description,
		Repository:    req.Repository,
		DefaultBranch: req.DefaultBranch,
		Settings:      req.Settings,
	}

	if err := s.repo.Create(ctx, p); err != nil {
		return nil, err
	}

	// Every project starts with one key named "default".
	k := &models.APIKey{Name: "default", KeyPrefix: prefix, KeyHash: hash}
	if err := s.keyRepo.Create(ctx, p.ID, k); err != nil {
		return nil, fmt.Errorf("create default API key: %w", err)
	}

	return &models.ProjectWithKey{
		Project: *p,
		APIKey:  apiKey,
	}, nil
}

func (s *ProjectService) GetBySlug(ctx context.Context, slug string) (*models.Project, error) {
	return s.repo.GetBySlug(ctx, slug)
}

func (s *ProjectService) List(ctx context.Context, params models.PaginationParams, only repository.ProjectFilter) ([]models.Project, int, error) {
	return s.repo.List(ctx, params, only)
}

// Update changes the fields the request names.
//
// A project always has a name and a code, so neither can be emptied. The code
// is the prefix of the display ids stored on the project's tickets, so it can
// change only while the project has no tickets; a project that predates codes
// and has none yet may still be given its first.
//
// owner says the request came with an owner key of the project, or from a
// signed-in Project Admin. Any writer of the project may change
// merged_means_done and the thresholds; default_agent_cap takes an owner.
func (s *ProjectService) Update(ctx context.Context, slug string, req models.UpdateProjectRequest, owner bool) (*models.Project, error) {
	if req.Name != nil && strings.TrimSpace(*req.Name) == "" {
		return nil, invalidProject("name", "name cannot be empty")
	}
	if req.Settings != nil {
		now := ownerSettings{agentCap: models.DefaultAgentCap}
		if req.Settings.DefaultAgentCap != nil || req.Settings.GitHubSync != nil {
			p, err := s.repo.GetBySlug(ctx, slug)
			if err != nil {
				return nil, err
			}
			now = ownerSettings{owner: owner, agentCap: p.Settings.NewLaneAgentCap(), githubSync: p.Settings.SyncsGitHub()}
		}
		// The request's settings are checked on a copy: the check drops a
		// cap that changes nothing.
		settings := *req.Settings
		req.Settings = &settings
		if err := checkProjectSettings(req.Settings, now); err != nil {
			return nil, err
		}
	}
	value := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	if err := checkProjectLengths(value(req.Name), "", value(req.Repository), value(req.DefaultBranch)); err != nil {
		return nil, err
	}
	if req.Code != nil {
		code := *req.Code
		if code == "" {
			return nil, invalidProject("code", "code cannot be removed: every project has a code, the prefix of its ticket ids")
		}
		if !models.ValidProjectCode(code) {
			return nil, invalidProject("code", "code %q is not valid: %s", code, models.ProjectCodeRule)
		}
		p, err := s.repo.GetBySlug(ctx, slug)
		if err != nil {
			return nil, err
		}
		if p.Code != "" && p.Code != code {
			hasTickets, err := s.repo.HasTickets(ctx, p.ID)
			if err != nil {
				return nil, err
			}
			if hasTickets {
				return nil, &ProjectCodeInUseError{Current: p.Code, Requested: code}
			}
		}
	}
	return s.repo.Update(ctx, slug, req)
}

func (s *ProjectService) Delete(ctx context.Context, slug string) error {
	return s.repo.Delete(ctx, slug)
}

// ErrKeyLimitReached is returned when a project already holds the maximum
// number of API keys.
var ErrKeyLimitReached = fmt.Errorf("project has reached the maximum of %d API keys", models.MaxAPIKeysPerProject)

// ErrLastKey is returned when deleting a key would leave the project with none.
var ErrLastKey = fmt.Errorf("cannot delete the last remaining API key")

// ErrOwnerKeyRequired is returned when a caller that does not hold an owner
// key of the project asks to create, rotate or revoke an owner key. An owner
// key decides the owner-only actions, so an agent key or the keyless web UI
// must not be able to mint one, take one over or remove one.
var ErrOwnerKeyRequired = errors.New("an owner key of this project is required to create, change, rotate or revoke an owner key; " +
	"the first owner key is created on the server with `hadron keys create --role owner`")

// ErrKeyExpired is returned by AuthenticateKey for a key whose expiry has
// passed. The secret was correct, so the caller may be told why.
var ErrKeyExpired = errors.New("API key expired")

// ListKeys returns a project's API keys (metadata only — never the secret).
func (s *ProjectService) ListKeys(ctx context.Context, slug string) ([]models.APIKey, error) {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	return s.keyRepo.List(ctx, p.ID)
}

// IsOwnerKey reports whether actor is an owner key of the given project.
// A nil actor is a request that carried no key: it is never an owner. This
// is the one place that decides it; the owner-only guard and the key rules
// both ask here.
func IsOwnerKey(actor *models.APIKey, projectID uuid.UUID) bool {
	return actor != nil && actor.Role == models.KeyRoleOwner && actor.ProjectID == projectID
}

// CreateKey mints a new named key for the project on behalf of an API
// request, enforcing the per-project cap. The plaintext secret is returned
// exactly once.
//
// actor is the key the request authenticated with, nil when it carried none.
// An owner key is created only for an owner key: see ErrOwnerKeyRequired.
func (s *ProjectService) CreateKey(ctx context.Context, slug string, req models.CreateAPIKeyRequest, actor *models.APIKey) (*models.APIKeyWithSecret, error) {
	return s.createKey(ctx, slug, req, func(projectID uuid.UUID) bool { return IsOwnerKey(actor, projectID) })
}

// CreateKeyOnServer mints a key for the server-side command `hadron keys
// create`, which works on the database directly. Whoever can run it already
// holds the database, so it may create an owner key with no key of its own:
// that is how a project gets its first one.
func (s *ProjectService) CreateKeyOnServer(ctx context.Context, slug string, req models.CreateAPIKeyRequest) (*models.APIKeyWithSecret, error) {
	return s.createKey(ctx, slug, req, func(uuid.UUID) bool { return true })
}

// createKey validates the request and stores the key. mayCreateOwner is asked
// only when the request is for an owner key.
func (s *ProjectService) createKey(ctx context.Context, slug string, req models.CreateAPIKeyRequest, mayCreateOwner func(projectID uuid.UUID) bool) (*models.APIKeyWithSecret, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("key name is required")
	}
	if len(name) > 100 {
		return nil, fmt.Errorf("key name must be 100 characters or fewer")
	}

	role := req.Role
	switch role {
	case "":
		role = models.KeyRoleAgent
	case models.KeyRoleAgent, models.KeyRoleOwner:
	default:
		return nil, fmt.Errorf("role must be %q or %q", models.KeyRoleAgent, models.KeyRoleOwner)
	}

	if err := checkToolSet(req.ToolSet); req.ToolSet != "" && err != nil {
		return nil, err
	}

	var agentID *string
	if label := strings.TrimSpace(req.AgentID); label != "" {
		if len(label) > models.MaxKeyAgentIDLength {
			return nil, fmt.Errorf("agent_id must be %d characters or fewer", models.MaxKeyAgentIDLength)
		}
		agentID = &label
	}

	if req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now()) {
		return nil, fmt.Errorf("expires_at must be in the future")
	}

	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}

	if role == models.KeyRoleOwner && !mayCreateOwner(p.ID) {
		return nil, ErrOwnerKeyRequired
	}

	count, err := s.keyRepo.Count(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if count >= models.MaxAPIKeysPerProject {
		return nil, ErrKeyLimitReached
	}

	apiKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("generate API key: %w", err)
	}

	k := &models.APIKey{
		Name: name, KeyPrefix: prefix, KeyHash: hash,
		Role: role, AgentID: agentID, ToolSet: req.ToolSet, ExpiresAt: req.ExpiresAt,
	}
	if err := s.keyRepo.Create(ctx, p.ID, k); err != nil {
		return nil, err
	}

	return &models.APIKeyWithSecret{APIKey: *k, Secret: apiKey}, nil
}

// requireOwnerForOwnerKey refuses a change to an owner key by anyone but an
// owner key of the same project. Agent keys are managed as before, by any key
// of the project or the web UI.
func (s *ProjectService) requireOwnerForOwnerKey(ctx context.Context, projectID, keyID uuid.UUID, actor *models.APIKey) error {
	target, err := s.keyRepo.GetByID(ctx, projectID, keyID)
	if err != nil {
		return err
	}
	if target.Role == models.KeyRoleOwner && !IsOwnerKey(actor, projectID) {
		return ErrOwnerKeyRequired
	}
	return nil
}

func checkToolSet(set models.ToolSet) error {
	if !models.ValidEnum(set, string(set)) {
		return fmt.Errorf("tool_set must be one of %s", strings.Join(set.EnumValues(), ", "))
	}
	return nil
}

// UpdateKey changes the MCP tools a key sees. actor is the key the request
// authenticated with, nil when it carried none; an owner key is changed only
// by an owner key.
func (s *ProjectService) UpdateKey(ctx context.Context, slug string, keyID uuid.UUID, req models.UpdateAPIKeyRequest, actor *models.APIKey) (*models.APIKey, error) {
	if err := checkToolSet(req.ToolSet); err != nil {
		return nil, err
	}
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if err := s.requireOwnerForOwnerKey(ctx, p.ID, keyID, actor); err != nil {
		return nil, err
	}
	return s.keyRepo.UpdateToolSet(ctx, p.ID, keyID, req.ToolSet)
}

// RotateKey regenerates the secret for an existing key, keeping its id, name,
// role, agent label, tool set and expiry. Rotating does not extend an expiry.
//
// actor is the key the request authenticated with, nil when it carried none.
// Rotating hands the caller a working secret for the key, so an owner key is
// rotated only by an owner key.
func (s *ProjectService) RotateKey(ctx context.Context, slug string, keyID uuid.UUID, actor *models.APIKey) (*models.APIKeyWithSecret, error) {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if err := s.requireOwnerForOwnerKey(ctx, p.ID, keyID, actor); err != nil {
		return nil, err
	}

	apiKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("generate API key: %w", err)
	}

	k, err := s.keyRepo.UpdateSecret(ctx, p.ID, keyID, prefix, hash)
	if err != nil {
		return nil, err
	}

	return &models.APIKeyWithSecret{APIKey: *k, Secret: apiKey}, nil
}

// DeleteKey revokes a key. A project must always retain at least one key, and
// an owner key is revoked only by an owner: an owner key, or a signed-in
// Project Admin, who may take a key away and never gets its secret.
func (s *ProjectService) DeleteKey(ctx context.Context, slug string, keyID uuid.UUID, owner bool) error {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return err
	}
	if !owner {
		if err := s.requireOwnerForOwnerKey(ctx, p.ID, keyID, nil); err != nil {
			return err
		}
	}

	count, err := s.keyRepo.Count(ctx, p.ID)
	if err != nil {
		return err
	}
	if count <= 1 {
		return ErrLastKey
	}

	return s.keyRepo.Delete(ctx, p.ID, keyID)
}

// AuthenticateKey validates an API key and returns its project and the key
// itself, so callers know the role and agent label the request acts under.
// A correct key that has expired gets an error wrapping ErrKeyExpired, whose
// text says when it expired.
func (s *ProjectService) AuthenticateKey(ctx context.Context, apiKey string) (*models.Project, *models.APIKey, error) {
	prefix := extractPrefix(apiKey)
	if prefix == "" {
		return nil, nil, fmt.Errorf("invalid API key format")
	}

	k, err := s.keyRepo.GetByPrefix(ctx, prefix)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid API key")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(k.KeyHash), []byte(apiKey)); err != nil {
		return nil, nil, fmt.Errorf("invalid API key")
	}

	// Checked after the hash, so only a caller holding the secret learns that
	// the key exists and has expired.
	if k.Expired(time.Now()) {
		return nil, nil, fmt.Errorf("%w on %s", ErrKeyExpired, k.ExpiresAt.UTC().Format(time.RFC3339))
	}

	// Best-effort usage timestamp; never fail auth on this.
	_ = s.keyRepo.TouchLastUsed(ctx, k.ID)

	p, err := s.repo.GetByID(ctx, k.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	if s.peopleDecide {
		k.PeopleDecide, k.Role = true, models.KeyRoleAgent
	}
	return p, k, nil
}

// generateAPIKey creates a new API key with format: hdn_proj_{random}_{checksum}
func generateAPIKey() (plaintext, prefix, hash string, err error) {
	randomBytes := make([]byte, 24)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", "", err
	}
	randomPart := base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString(randomBytes)

	// CRC-8 checksum (simplified: take low byte of CRC32)
	crc := crc32.ChecksumIEEE([]byte(randomPart))
	checksum := fmt.Sprintf("%02x", byte(crc))

	plaintext = fmt.Sprintf("hdn_proj_%s_%s", randomPart, checksum)
	prefix = plaintext[:17] // "hdn_proj_" + first 8 chars

	hashBytes, err := bcrypt.GenerateFromPassword([]byte(plaintext), bcrypt.DefaultCost)
	if err != nil {
		return "", "", "", err
	}
	hash = string(hashBytes)

	return plaintext, prefix, hash, nil
}

// extractPrefix gets the lookup prefix from an API key.
func extractPrefix(apiKey string) string {
	if len(apiKey) < 17 {
		return ""
	}
	return apiKey[:17]
}
