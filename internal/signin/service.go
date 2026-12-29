package signin

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

const (
	// signInTime is how long a person has to come back from Catalyst.
	signInTime = 10 * time.Minute
	// checkEvery is how old Catalyst's last answer about a person may be. A
	// change there can take 30 seconds to show in its answers, and a person
	// must be out within 60 seconds of losing access.
	checkEvery = 25 * time.Second
	// checkLease is how long one server has to ask before another may.
	checkLease = 15 * time.Second
	// refreshBefore is how long before its end an access token is replaced.
	refreshBefore = time.Minute
)

// Problem is why a sign-in did not succeed: a code the sign-in page words.
type Problem string

const (
	// ProblemExpired: the visit took too long, was already used, or did not
	// start in this browser.
	ProblemExpired Problem = "expired"
	// ProblemCancelled: the person, or Catalyst, said no.
	ProblemCancelled Problem = "cancelled"
	// ProblemUnavailable: Catalyst gave no usable answer.
	ProblemUnavailable Problem = "unavailable"
	// ProblemRefused: the person has an account and is in neither of the
	// groups that may use Hadron.
	ProblemRefused Problem = "refused"
)

func (p Problem) Error() string { return "sign-in failed: " + string(p) }

// ErrNoSession means the cookie's session does not exist or has ended.
var ErrNoSession = errors.New("the session has ended")

// Service signs people in and says who a session belongs to.
type Service struct {
	cfg       Config
	provider  Provider
	repo      *repository.SignInRepo
	audit     *repository.AuditRepo
	sealer    *sealer
	directory Directory
}

// Open returns the service for cfg, or nil when sign-in is off.
func Open(cfg Config, pool *pgxpool.Pool) (*Service, error) {
	if !cfg.On() {
		return nil, nil
	}
	sealer, err := newSealer(cfg.SessionKey)
	if err != nil {
		return nil, err
	}
	catalyst := NewCatalyst(cfg)
	return &Service{cfg: cfg, provider: catalyst, directory: catalyst, repo: repository.NewSignInRepo(pool),
		audit: repository.NewAuditRepo(pool), sealer: sealer}, nil
}

// Directory answers about people and groups who are not signed in.
func (s *Service) Directory() Directory { return s.directory }

// Config returns the settings the service runs with.
func (s *Service) Config() Config { return s.cfg }

// Start begins a sign-in. It returns where to send the browser, and the state
// to leave with it: only the browser that started may finish.
func (s *Service) Start(ctx context.Context, returnTo string) (address, state string, err error) {
	state, verifier := newSecret(), newSecret()
	err = s.repo.StartSignIn(ctx, hashSecret(state),
		models.SignInRequest{Verifier: s.sealer.seal(verifier, "verifier"), ReturnTo: SafeReturn(returnTo)}, signInTime)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	return s.provider.SignInURL(state, base64.RawURLEncoding.EncodeToString(sum[:])), state, nil
}

// Finish ends the sign-in a browser came back from. back is the query Catalyst
// sent it with, and state what Start left with the browser. It returns the
// value of the session cookie and the page the person asked for. Its error is
// a Problem, or a fault of Hadron's own.
func (s *Service) Finish(ctx context.Context, back url.Values, state string) (cookie, returnTo string, err error) {
	sent := back.Get("state")
	if state == "" || subtle.ConstantTimeCompare([]byte(sent), []byte(state)) != 1 {
		// Not in the audit log, here and below: anyone can send this request,
		// as often as they like, and nobody has signed in or been refused.
		slog.Warn("a sign-in came back to a browser that did not start it")
		return "", "", ProblemExpired
	}
	started, err := s.repo.TakeSignIn(ctx, hashSecret(state), signInTime)
	if err != nil {
		return "", "", err
	}
	if started == nil {
		slog.Warn("a sign-in came back late or a second time")
		return "", "", ProblemExpired
	}
	if back.Get("iss") != s.provider.Issuer() {
		return "", "", s.refuse(ctx, ProblemCancelled, "issuer")
	}
	if back.Get("error") != "" {
		// Any text could be here, so none of it is kept.
		if back.Get("error") == "access_denied" {
			return "", "", s.refuse(ctx, ProblemCancelled, "access_denied")
		}
		slog.Error("Catalyst refused to start a sign-in; check Hadron's registration there", "code", clip(back.Get("error")))
		return "", "", s.refuse(ctx, ProblemUnavailable, "catalyst_error")
	}
	verifier, err := s.sealer.open(started.Verifier, "verifier")
	if err != nil {
		return "", "", err
	}
	tokens, err := s.provider.Exchange(ctx, back.Get("code"), verifier)
	if err != nil {
		return "", "", s.providerProblem(ctx, err)
	}
	person, err := s.provider.Person(ctx, tokens.Access)
	if err != nil {
		return "", "", s.providerProblem(ctx, err)
	}

	user := models.User{ID: person.ID, Email: person.Email, DisplayName: person.Name}
	recovered, err := s.repo.AdminRecovered(ctx, user.Email)
	if err != nil {
		return "", "", err
	}
	role := s.siteRole(person.GroupIDs, recovered)
	if role == "" {
		s.revoke(ctx, tokens.Refresh)
		if err := s.record(ctx, models.AuditSignInRefused, &user, map[string]any{"reason": "no_group"}); err != nil {
			return "", "", err
		}
		return "", "", ProblemRefused
	}
	if err := s.repo.SaveUser(ctx, &user); err != nil {
		return "", "", err
	}
	session := &models.Session{ID: uuid.New(), User: user, AccessExpiresAt: tokens.ExpiresAt, GroupIDs: person.GroupIDs}
	session.AccessToken, session.RefreshToken = s.sealTokens(session.ID, tokens)
	cookie = newSecret()
	if err := s.repo.CreateSession(ctx, hashSecret(cookie), session, s.cfg.SessionMax); err != nil {
		return "", "", err
	}
	if err := s.record(ctx, models.AuditSignIn, &user, map[string]any{"site_role": role, "recovered": recovered}); err != nil {
		return "", "", err
	}
	return cookie, started.ReturnTo, nil
}

// Current says who a session cookie belongs to. Its error is ErrNoSession when
// there is nobody, and ErrUnavailable when Catalyst has not vouched for the
// person for too long to go on without it.
func (s *Service) Current(ctx context.Context, cookie string) (*models.Session, error) {
	session, err := s.repo.Session(ctx, hashSecret(cookie), s.cfg.SessionIdle, s.cfg.SessionMax)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, ErrNoSession
	}
	mine, err := s.repo.BeginCheck(ctx, session.ID, checkEvery, checkLease)
	if err != nil {
		return nil, err
	}
	if mine {
		// Not cut short when the browser goes away: a refresh token that was
		// used and not replaced would end the session.
		checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkLease)
		defer cancel()
		err := s.check(checkCtx, session)
		if err != nil && !errors.Is(err, ErrUnavailable) {
			return nil, err
		}
		if err != nil {
			slog.Warn("could not check a session with Catalyst", "error", err)
		}
	}
	if time.Since(session.CheckedAt) > s.cfg.OfflineGrace {
		return nil, ErrUnavailable
	}
	if session.SiteRole = s.siteRole(session.GroupIDs, session.Recovered); session.SiteRole == "" {
		if refresh, err := s.sealer.open(session.RefreshToken, tokenName(session.ID, "refresh")); err == nil {
			s.revoke(ctx, refresh)
		}
		return nil, s.end(ctx, session, "no_group")
	}
	return session, nil
}

// siteRole is the person's role in Hadron, empty when they have none. The
// groups are known by id, so renaming one changes nothing.
func (s *Service) siteRole(groupIDs []string, recovered bool) models.SiteRole {
	switch {
	case recovered || slices.Contains(groupIDs, s.cfg.AdminGroup):
		return models.SiteAdmin
	case slices.Contains(groupIDs, s.cfg.UserGroup):
		return models.SiteUser
	}
	return ""
}

// revoke ends a sign-in in Catalyst. The person is out of Hadron whatever
// Catalyst answers.
func (s *Service) revoke(ctx context.Context, refreshToken string) {
	if err := s.provider.Revoke(ctx, refreshToken); err != nil {
		slog.Warn("could not revoke a sign-in in Catalyst", "error", err)
	}
}

// check asks Catalyst about the session's person and brings the session up to
// date, or ends it.
func (s *Service) check(ctx context.Context, session *models.Session) error {
	access, err := s.sealer.open(session.AccessToken, tokenName(session.ID, "access"))
	if err != nil {
		return s.end(ctx, session, "unreadable")
	}
	fresh := false
	if time.Until(session.AccessExpiresAt) < refreshBefore {
		if access, err = s.refresh(ctx, session); err != nil {
			return s.endIfInactive(ctx, session, err)
		}
		fresh = true
	}
	person, err := s.provider.Person(ctx, access)
	if errors.Is(err, ErrInactive) && !fresh {
		// Catalyst says this of an ended sign-in and also when it has trouble
		// of its own. Its token endpoint tells the two apart.
		if access, err = s.refresh(ctx, session); err != nil {
			return s.endIfInactive(ctx, session, err)
		}
		person, err = s.provider.Person(ctx, access)
	}
	if err != nil {
		return s.endIfInactive(ctx, session, err)
	}
	if person.ID != session.User.ID {
		return s.end(ctx, session, "inactive")
	}
	session.User.Email, session.User.DisplayName, session.GroupIDs = person.Email, person.Name, person.GroupIDs
	if err := s.repo.SaveUser(ctx, &session.User); err != nil {
		return err
	}
	session.CheckedAt = time.Now()
	return s.repo.EndCheck(ctx, session.ID, person.GroupIDs)
}

// refresh replaces the session's tokens and returns the new access token.
func (s *Service) refresh(ctx context.Context, session *models.Session) (string, error) {
	refresh, err := s.sealer.open(session.RefreshToken, tokenName(session.ID, "refresh"))
	if err != nil {
		return "", ErrInactive
	}
	tokens, err := s.provider.Refresh(ctx, refresh)
	if err != nil {
		return "", err
	}
	access, sealed := s.sealTokens(session.ID, tokens)
	session.RefreshToken = sealed
	return tokens.Access, s.repo.SaveTokens(ctx, session.ID, access, sealed, tokens.ExpiresAt)
}

func (s *Service) endIfInactive(ctx context.Context, session *models.Session, err error) error {
	if errors.Is(err, ErrInactive) {
		return s.end(ctx, session, "inactive")
	}
	return err
}

// end deletes a session that Catalyst no longer stands behind.
func (s *Service) end(ctx context.Context, session *models.Session, reason string) error {
	there, err := s.repo.DeleteSession(ctx, session.ID)
	if err != nil {
		return err
	}
	if there {
		if err := s.record(ctx, models.AuditSessionEnded, &session.User, map[string]any{"reason": reason}); err != nil {
			return err
		}
	}
	return ErrNoSession
}

// SignOut ends the session of a cookie, here and in Catalyst. A cookie with no
// session is signed out already.
func (s *Service) SignOut(ctx context.Context, cookie string) error {
	session, err := s.repo.Session(ctx, hashSecret(cookie), s.cfg.SessionIdle, s.cfg.SessionMax)
	if err != nil || session == nil {
		return err
	}
	if _, err := s.repo.DeleteSession(ctx, session.ID); err != nil {
		return err
	}
	if refresh, err := s.sealer.open(session.RefreshToken, tokenName(session.ID, "refresh")); err == nil {
		s.revoke(ctx, refresh)
	}
	return s.record(ctx, models.AuditSignOut, &session.User, nil)
}

func (s *Service) sealTokens(id uuid.UUID, t Tokens) (access, refresh []byte) {
	return s.sealer.seal(t.Access, tokenName(id, "access")), s.sealer.seal(t.Refresh, tokenName(id, "refresh"))
}

func tokenName(session uuid.UUID, which string) string { return session.String() + " " + which }

func (s *Service) providerProblem(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, ErrInactive):
		return s.refuse(ctx, ProblemExpired, "code")
	case errors.Is(err, ErrUnavailable):
		slog.Error("a sign-in could not be finished", "error", err)
		return s.refuse(ctx, ProblemUnavailable, "catalyst_unavailable")
	}
	return err
}

// refuse records a sign-in that failed and returns why.
func (s *Service) refuse(ctx context.Context, p Problem, reason string) error {
	if err := s.record(ctx, models.AuditSignInRefused, nil, map[string]any{"reason": reason}); err != nil {
		return err
	}
	return p
}

func (s *Service) record(ctx context.Context, action models.AuditAction, who *models.User, detail map[string]any) error {
	e := &models.AuditEntry{Action: action, Detail: detail}
	if who != nil {
		e.UserID, e.Actor = &who.ID, who.Name()
	}
	return s.audit.Add(ctx, e)
}

func clip(s string) string {
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// SafeReturn is the page to go to after signing in: a path of Hadron's own, or
// the start page in place of anything else.
func SafeReturn(to string) string {
	const start = "/"
	if len(to) > 2000 || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.ContainsFunc(to, func(r rune) bool { return r < ' ' || r == 0x7f || r == '\\' }) {
		return start
	}
	u, err := url.Parse(to)
	if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(u.Path, "//") {
		return start
	}
	for _, own := range []string{"/auth", "/api", "/sign-in"} {
		if u.Path == own || strings.HasPrefix(u.Path, own+"/") {
			return start
		}
	}
	return to
}
