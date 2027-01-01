package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
)

// The settings of how many keys there may be.
const (
	EnvPersonalKeyLimit = "HADRON_PERSONAL_KEY_LIMIT"
	EnvProjectKeyLimit  = "HADRON_PROJECT_KEY_LIMIT"
)

// KeyLimitsFromEnv reads the limits; getenv is os.Getenv.
func KeyLimitsFromEnv(getenv func(string) string) (models.KeyLimits, error) {
	limits := models.DefaultKeyLimits
	for name, limit := range map[string]*int{EnvPersonalKeyLimit: &limits.Personal, EnvProjectKeyLimit: &limits.Project} {
		value := strings.TrimSpace(getenv(name))
		if value == "" {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			return models.DefaultKeyLimits, fmt.Errorf("%s must be a whole number above zero", name)
		}
		*limit = n
	}
	return limits, nil
}

// WithKeyLimits sets how many keys there may be.
func (s *ProjectService) WithKeyLimits(limits models.KeyLimits) *ProjectService {
	s.limits = limits
	return s
}

// KeyOwners says what the owner of a personal key is in Hadron now, in which
// groups, and which role that gives them in a project.
type KeyOwners interface {
	Standing(ctx context.Context, userID uuid.UUID) (models.SiteRole, []string, error)
	Role(ctx context.Context, projectID, userID uuid.UUID, groupIDs []string) (models.ProjectRole, error)
}

// WithPeople lets people have keys of their own. Without it a personal key does
// not work: there is nobody to ask about its owner.
func (s *ProjectService) WithPeople(people KeyOwners) { s.people = people }

var (
	// ErrKeyLimitReached is wrapped by the refusal of one key too many.
	ErrKeyLimitReached = errors.New("the limit of API keys is reached")
	// ErrLastKey is returned when deleting a key would leave the project with none
	// of its own.
	ErrLastKey = errors.New("cannot delete the project's last API key")
	// ErrOwnerKeyRequired is returned when a caller that does not hold an owner
	// key of the project asks to create, rotate or change an owner key. An owner
	// key decides the owner-only actions, so an agent key or the keyless web UI
	// must not be able to mint one, take one over or remove one.
	ErrOwnerKeyRequired = errors.New("an owner key of this project is required to create, change, rotate or revoke an owner key; " +
		"the first owner key is created on the server with `hadron keys create --role owner`")
	// ErrInvalidKey refuses a key that is not known, or was revoked.
	ErrInvalidKey = errors.New("invalid API key")
	// ErrKeyExpired is returned by AuthenticateKey for a key whose expiry has
	// passed. The secret was correct, so the caller may be told why.
	ErrKeyExpired = errors.New("API key expired")
	// ErrKeySuspended is the same for a personal key whose owner has no role in
	// the project now. It works again when they do.
	ErrKeySuspended = errors.New("API key suspended: the person it belongs to has no access to this project now")
	// ErrPersonNeeded refuses a personal key to a request nobody is signed in to.
	ErrPersonNeeded = errors.New("a personal API key is made by somebody signed in to the web UI, for themselves")
	// ErrNotYourKey refuses a Project Admin what only the key's owner may do.
	ErrNotYourKey = errors.New("this is somebody else's personal key: only they can change or rotate it; you can revoke it")
)

// KeyCaller is who asks about a project's keys: somebody signed in with a role
// in the project, or a request with the key Key or, when that is nil, with none.
type KeyCaller struct {
	Key  *models.APIKey
	User *models.User
	Role models.ProjectRole
}

func (c KeyCaller) admin() bool { return c.User != nil && c.Role == models.RoleAdmin }

func (c KeyCaller) owns(k *models.APIKey) bool {
	return c.User != nil && k.Personal() && *k.OwnerID == c.User.ID
}

// sees says whether the caller may know of a key. People see their own, and a
// Project Admin every one. Without a person there are the project's keys only.
func (c KeyCaller) sees(k *models.APIKey) bool {
	if c.User == nil {
		return !k.Personal()
	}
	return c.admin() || c.owns(k)
}

// ListKeys returns those of a project's API keys the caller may know of
// (metadata only, never the secret).
func (s *ProjectService) ListKeys(ctx context.Context, slug string, by KeyCaller) ([]models.APIKey, error) {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	all, err := s.keyRepo.List(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	seen := []models.APIKey{}
	for _, k := range all {
		if by.sees(&k) {
			seen = append(seen, k)
		}
	}
	return seen, nil
}

// IsOwnerKey reports whether actor is an owner key of the given project.
// A nil actor is a request that carried no key: it is never an owner. This
// is the one place that decides it; the owner-only guard and the key rules
// both ask here.
func IsOwnerKey(actor *models.APIKey, projectID uuid.UUID) bool {
	return actor != nil && actor.Role == models.KeyRoleOwner && actor.ProjectID == projectID
}

// CreateKey mints a new named key on behalf of an API request, within the
// limits. The plaintext secret is returned exactly once.
//
// A personal key is made by somebody signed in, for themselves, and never does
// more than they may. A key of the project is made by a Project Admin or, with
// nobody signed in, by whoever may write; an owner key only by an owner key.
func (s *ProjectService) CreateKey(ctx context.Context, slug string, req models.CreateAPIKeyRequest, by KeyCaller) (*models.APIKeyWithSecret, error) {
	return s.createKey(ctx, slug, req, func(project *models.Project, k *models.APIKey) error {
		if !req.Personal {
			if by.User != nil {
				if err := policy.Check("", by.Role, policy.Manage); err != nil {
					return err
				}
			}
			if k.Role == models.KeyRoleOwner && !IsOwnerKey(by.Key, project.ID) {
				return ErrOwnerKeyRequired
			}
			return nil
		}
		if by.User == nil || s.people == nil {
			return ErrPersonNeeded
		}
		if k.Role == models.KeyRoleOwner {
			return &InvalidFieldError{Field: "role", Message: "a personal key cannot be an owner key"}
		}
		if k.Access == "" && by.Role == models.RoleViewer {
			k.Access = models.AccessViewer
		}
		if k.Access != models.AccessViewer {
			if err := policy.Check("", by.Role, policy.Work); err != nil {
				return err
			}
		}
		now := time.Now()
		if k.ExpiresAt == nil {
			expires := now.Add(models.PersonalKeyLife)
			k.ExpiresAt = &expires
		} else if k.ExpiresAt.After(now.Add(models.MaxPersonalKeyLife)) {
			return &InvalidFieldError{Field: "expires_at", Message: "a personal key works for 365 days at most"}
		}
		// The key is no use where its owner cannot be asked about, so that is
		// said now and not when an agent first uses it.
		if _, _, err := s.people.Standing(ctx, by.User.ID); err != nil {
			return err
		}
		k.OwnerID = &by.User.ID
		return nil
	})
}

// CreateKeyOnServer mints a key of the project for the server-side command
// `hadron keys create`, which works on the database directly. Whoever can run
// it already holds the database, so it may create an owner key with no key of
// its own: that is how a project gets its first one.
func (s *ProjectService) CreateKeyOnServer(ctx context.Context, slug string, req models.CreateAPIKeyRequest) (*models.APIKeyWithSecret, error) {
	return s.createKey(ctx, slug, req, func(*models.Project, *models.APIKey) error { return nil })
}

// createKey validates the request and stores the key. allow says whether the
// caller may have it, and completes it.
func (s *ProjectService) createKey(ctx context.Context, slug string, req models.CreateAPIKeyRequest, allow func(*models.Project, *models.APIKey) error) (*models.APIKeyWithSecret, error) {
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
	if req.Access != "" && !models.ValidEnum(req.Access, string(req.Access)) {
		return nil, &InvalidFieldError{Field: "access", Message: models.EnumMessage(req.Access, string(req.Access))}
	}
	if role == models.KeyRoleOwner && req.Access == models.AccessViewer {
		return nil, &InvalidFieldError{Field: "access", Message: "an owner key cannot be read-only"}
	}

	if req.ToolSet != "" {
		if err := checkToolSet(req.ToolSet); err != nil {
			return nil, err
		}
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
	k := &models.APIKey{Name: name, Role: role, Access: req.Access, AgentID: agentID, ToolSet: req.ToolSet, ExpiresAt: req.ExpiresAt}
	if err := allow(p, k); err != nil {
		return nil, err
	}
	// After allow, which says what access a personal key has when nobody does.
	if k.Access == models.AccessViewer && k.ToolSet == "" {
		k.ToolSet = models.ToolSetReader
	}
	if err := checkToolSetFor(k, k.ToolSet); err != nil {
		return nil, err
	}

	count, err := s.keyRepo.Count(ctx, p.ID, k.OwnerID)
	if err != nil {
		return nil, err
	}
	if k.Personal() && count >= s.limits.Personal {
		return nil, fmt.Errorf("%w: you have %d personal keys in this project, the most one person may; revoke one first", ErrKeyLimitReached, count)
	}
	if !k.Personal() && count >= s.limits.Project {
		return nil, fmt.Errorf("%w: the project has %d of its own, the most it may; revoke one first", ErrKeyLimitReached, count)
	}

	var secret string
	if secret, k.KeyPrefix, k.KeyHash, err = generateKey(models.ProjectKeyPrefix); err != nil {
		return nil, fmt.Errorf("generate API key: %w", err)
	}
	if err := s.keyRepo.Create(ctx, p.ID, k); err != nil {
		return nil, err
	}
	return &models.APIKeyWithSecret{APIKey: *k, Secret: secret}, nil
}

// keyFor finds a key the caller wants to change, and refuses one they may not.
// A key they may not know of is not found. revoke says it is to be taken away,
// which hands nobody a secret: a Project Admin may do that to any key.
func (s *ProjectService) keyFor(ctx context.Context, slug string, keyID uuid.UUID, by KeyCaller, revoke bool) (*models.APIKey, error) {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	k, err := s.keyRepo.GetByID(ctx, p.ID, keyID)
	if err != nil {
		return nil, err
	}
	switch {
	case !by.sees(k):
		return nil, pgx.ErrNoRows
	case by.owns(k) || revoke && by.admin():
		return k, nil
	case k.Personal():
		return nil, ErrNotYourKey
	case k.Role == models.KeyRoleOwner && !IsOwnerKey(by.Key, p.ID):
		return nil, ErrOwnerKeyRequired
	}
	return k, nil
}

func checkToolSet(set models.ToolSet) error {
	if !models.ValidEnum(set, string(set)) {
		return fmt.Errorf("tool_set must be one of %s", strings.Join(set.EnumValues(), ", "))
	}
	return nil
}

// checkToolSetFor refuses a read-only key a set with tools that write.
func checkToolSetFor(k *models.APIKey, set models.ToolSet) error {
	if k.Access == models.AccessViewer && set != models.ToolSetReader {
		return &InvalidFieldError{Field: "tool_set", Message: "a read-only key has the reader tools and no others"}
	}
	return nil
}

// UpdateKey changes the MCP tools a key sees.
func (s *ProjectService) UpdateKey(ctx context.Context, slug string, keyID uuid.UUID, req models.UpdateAPIKeyRequest, by KeyCaller) (*models.APIKey, error) {
	if err := checkToolSet(req.ToolSet); err != nil {
		return nil, err
	}
	k, err := s.keyFor(ctx, slug, keyID, by, false)
	if err != nil {
		return nil, err
	}
	if err := checkToolSetFor(k, req.ToolSet); err != nil {
		return nil, err
	}
	return s.keyRepo.UpdateToolSet(ctx, k.ProjectID, k.ID, req.ToolSet)
}

// RotateKey regenerates the secret for an existing key, keeping everything
// else. Rotating does not extend an expiry. It hands the caller a working
// secret, so a personal key is rotated only by its owner, and an owner key only
// by an owner key.
func (s *ProjectService) RotateKey(ctx context.Context, slug string, keyID uuid.UUID, by KeyCaller) (*models.APIKeyWithSecret, error) {
	k, err := s.keyFor(ctx, slug, keyID, by, false)
	if err != nil {
		return nil, err
	}
	secret, prefix, hash, err := generateKey(models.ProjectKeyPrefix)
	if err != nil {
		return nil, fmt.Errorf("generate API key: %w", err)
	}
	if k, err = s.keyRepo.UpdateSecret(ctx, k.ProjectID, k.ID, prefix, hash); err != nil {
		return nil, err
	}
	return &models.APIKeyWithSecret{APIKey: *k, Secret: secret}, nil
}

// DeleteKey revokes a key and returns what it was. A project always keeps one
// key of its own.
func (s *ProjectService) DeleteKey(ctx context.Context, slug string, keyID uuid.UUID, by KeyCaller) (*models.APIKey, error) {
	k, err := s.keyFor(ctx, slug, keyID, by, true)
	if err != nil {
		return nil, err
	}
	if !k.Personal() {
		count, err := s.keyRepo.Count(ctx, k.ProjectID, nil)
		if err != nil {
			return nil, err
		}
		if count <= 1 {
			return nil, ErrLastKey
		}
	}
	return k, s.keyRepo.Delete(ctx, k.ProjectID, k.ID)
}

// KeyRefused says whether an error of AuthenticateKey is an answer about the
// key. Any other is a fault, which says nothing about it.
func KeyRefused(err error) bool {
	return errors.Is(err, ErrInvalidKey) || errors.Is(err, ErrKeyExpired) || errors.Is(err, ErrKeySuspended)
}

// AuthenticateKey validates an API key and returns its project and the key
// itself, with what it may do now. Callers so know the role and agent label the
// request acts under. A key that is not known, or was revoked, gets
// ErrInvalidKey. A correct key that has expired gets an error wrapping
// ErrKeyExpired, whose text says when it expired. For a personal key the error
// may also be ErrKeySuspended, or signin.ErrUnavailable when its owner could
// not be checked for too long. Any other error is a fault: see KeyRefused.
func (s *ProjectService) AuthenticateKey(ctx context.Context, apiKey string) (*models.Project, *models.APIKey, error) {
	prefix := extractPrefix(apiKey)
	if prefix == "" {
		return nil, nil, ErrInvalidKey
	}

	k, err := s.keyRepo.GetByPrefix(ctx, prefix)
	if err != nil {
		return nil, nil, invalidOrFault(err, "find an API key")
	}

	same, err := s.checks.matches(ctx, k.KeyHash, apiKey)
	if err != nil {
		return nil, nil, err
	}
	if !same {
		return nil, nil, ErrInvalidKey
	}

	// Checked after the hash, so only a caller holding the secret learns that
	// the key exists and has expired.
	if k.Expired(time.Now()) {
		return nil, nil, fmt.Errorf("%w on %s", ErrKeyExpired, k.ExpiresAt.UTC().Format(time.RFC3339))
	}
	if k.Rights, err = s.rightsOf(ctx, k); err != nil {
		return nil, nil, invalidOrFault(err, "find what an API key may do")
	}

	// Best-effort usage timestamp; never fail auth on this.
	_ = s.keyRepo.TouchLastUsed(ctx, k.ID)

	p, err := s.repo.GetByID(ctx, k.ProjectID)
	if err != nil {
		return nil, nil, invalidOrFault(err, "find the project of an API key")
	}
	if s.peopleDecide {
		k.PeopleDecide, k.Role = true, models.KeyRoleAgent
	}
	return p, k, nil
}

// invalidOrFault is the error for a record of a key that was not found.
func invalidOrFault(err error, doing string) error {
	if NamesNothing(err) {
		return ErrInvalidKey
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// rightsOf works out what a key may do now: its access, and for a personal key
// no more than its owner.
func (s *ProjectService) rightsOf(ctx context.Context, k *models.APIKey) (models.ProjectRole, error) {
	rights := k.Access.Role()
	if !k.Personal() {
		return rights, nil
	}
	if s.people == nil {
		return "", ErrKeySuspended
	}
	site, groups, err := s.people.Standing(ctx, *k.OwnerID)
	if err != nil {
		return "", err
	}
	if site == "" {
		return "", ErrKeySuspended
	}
	given, err := s.people.Role(ctx, k.ProjectID, *k.OwnerID, groups)
	if err != nil {
		return "", err
	}
	role := policy.Role(site, given)
	if role == "" {
		return "", ErrKeySuspended
	}
	if role.Rank() < rights.Rank() {
		rights = role
	}
	return rights, nil
}
