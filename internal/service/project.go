package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

type ProjectService struct {
	repo    *repository.ProjectRepo
	subRepo *repository.SubProjectRepo
	keyRepo *repository.APIKeyRepo
	limits  models.KeyLimits
	// people is who the owners of personal keys are; see WithPeople.
	people KeyOwners
	// peopleDecide: see LeaveDecisionsToPeople.
	peopleDecide bool
	// checks tells the secrets of keys, provisioning keys included.
	checks *keyChecks
}

// LeaveDecisionsToPeople ends what a key may do beyond a Contributor: deciding
// gates, reopening tickets, settings, keys, deleting and creating projects are
// then for people who are signed in. It is how a server runs that requires
// sign-in.
func (s *ProjectService) LeaveDecisionsToPeople() { s.peopleDecide = true }

func NewProjectService(repo *repository.ProjectRepo, subRepo *repository.SubProjectRepo, keyRepo *repository.APIKeyRepo) *ProjectService {
	return &ProjectService{repo: repo, subRepo: subRepo, keyRepo: keyRepo, limits: models.DefaultKeyLimits, checks: newKeyChecks()}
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

// ErrOwnerKeyForBenchmarkEnvironment is returned when benchmark_environment is
// changed by anyone but an owner key of the project. Handlers answer it with
// 403.
var ErrOwnerKeyForBenchmarkEnvironment = errors.New("settings.benchmark_environment: an owner API key for this project is required to change the environment that gates look at, " +
	"because a gate is approved on the benchmarks measured there; " +
	"an agent key and the web UI cannot change it. The owner changes it with `hadron settings set benchmark-environment NAME`")

// ownerSettings is what checkProjectSettings needs to know about the caller
// and the project when a request names a setting that is the owner's: whether
// the key is an owner key of the project, and what each such setting is now.
// A request that names the value in effect changes nothing, so it is taken
// from anyone, and a client may send back the settings it read.
type ownerSettings struct {
	owner      bool
	agentCap   int
	githubSync bool
	gatesLook  string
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
	if settings.BenchmarkEnvironment != nil && !owner {
		if *settings.BenchmarkEnvironment != now.gatesLook {
			return ErrOwnerKeyForBenchmarkEnvironment
		}
		settings.BenchmarkEnvironment = nil
	}
	return nil
}

// Create makes a project and its first key. by is the provisioning key that
// asks for it, which may then revoke that key, or nil.
func (s *ProjectService) Create(ctx context.Context, req models.CreateProjectRequest, by *models.ProvisioningKey) (*models.ProjectWithKey, error) {
	if req.Name == "" {
		return nil, invalidProject("name", "name is required")
	}
	if req.Slug == "" {
		return nil, invalidProject("slug", "slug is required")
	}
	if !models.ValidProjectSlug(req.Slug) {
		return nil, invalidProject("slug", "slug %q is not valid: %s", req.Slug, models.ProjectSlugRule)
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
	if err := checkLengths(req); err != nil {
		return nil, err
	}
	if req.DefaultBranch == "" {
		req.DefaultBranch = "main"
	}
	// A project has no owner key until one is created on the server, so
	// nobody creating it can set what only an owner key may.
	if err := checkProjectSettings(req.Settings, ownerSettings{agentCap: models.DefaultAgentCap, gatesLook: models.DefaultBenchmarkEnvironment}); err != nil {
		return nil, err
	}

	apiKey, prefix, hash, err := generateKey(models.ProjectKeyPrefix)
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
	if by != nil {
		k.ProvisionedBy = &by.ID
	}
	if err := s.keyRepo.Create(ctx, p.ID, k); err != nil {
		return nil, fmt.Errorf("create default API key: %w", err)
	}

	return &models.ProjectWithKey{
		Project: *p,
		APIKey:  apiKey,
		KeyID:   k.ID,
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
		if req.Settings.DefaultAgentCap != nil || req.Settings.GitHubSync != nil || req.Settings.BenchmarkEnvironment != nil {
			p, err := s.repo.GetBySlug(ctx, slug)
			if err != nil {
				return nil, err
			}
			now = ownerSettings{owner: owner, agentCap: p.Settings.NewLaneAgentCap(), githubSync: p.Settings.SyncsGitHub(), gatesLook: p.Settings.GateEnvironment()}
		}
		// The request's settings are checked on a copy: the check drops a
		// cap that changes nothing.
		settings := *req.Settings
		req.Settings = &settings
		if err := checkProjectSettings(req.Settings, now); err != nil {
			return nil, err
		}
	}
	if err := checkLengths(req); err != nil {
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

// generateKey creates a new key with the format {kind}{random}_{checksum}, where
// kind is one of the prefixes in models.
func generateKey(kind string) (plaintext, prefix, hash string, err error) {
	randomBytes := make([]byte, 24)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", "", err
	}
	randomPart := base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString(randomBytes)

	// CRC-8 checksum (simplified: take low byte of CRC32)
	crc := crc32.ChecksumIEEE([]byte(randomPart))
	checksum := fmt.Sprintf("%02x", byte(crc))

	plaintext = fmt.Sprintf("%s%s_%s", kind, randomPart, checksum)
	prefix = plaintext[:17] // the kind + first 8 chars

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
