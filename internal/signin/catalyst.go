package signin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Catalyst is the Provider of the sign-in: Hadron is a public client of its
// authorization server (authorization code with PKCE), and asks its
// introspection who a token is for.
type Catalyst struct {
	cfg    Config
	client *http.Client
}

const (
	catalystTimeout = 5 * time.Second
	// contractVersion is the version of the introspection contract this
	// client knows. Its rule is to refuse any other.
	contractVersion = "1"
	maxAnswerBytes  = 1 << 20
)

// NewCatalyst returns the client for the Catalyst in cfg.
func NewCatalyst(cfg Config) *Catalyst {
	return &Catalyst{cfg: cfg, client: &http.Client{
		Timeout: catalystTimeout,
		// A token must not follow a redirect to somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Catalyst) Issuer() string { return c.cfg.CatalystURL }

func (c *Catalyst) SignInURL(state, challenge string) string {
	return c.cfg.CatalystURL + "/oauth/authorize?" + url.Values{
		"response_type":         {"code"},
		"client_id":             {c.cfg.ClientID},
		"redirect_uri":          {c.cfg.CallbackURL()},
		"resource":              {c.cfg.PublicURL},
		"scope":                 {"read"},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}.Encode()
}

func (c *Catalyst) Exchange(ctx context.Context, code, verifier string) (Tokens, error) {
	return c.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {c.cfg.CallbackURL()}})
}

func (c *Catalyst) Refresh(ctx context.Context, refreshToken string) (Tokens, error) {
	return c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
}

func (c *Catalyst) token(ctx context.Context, form url.Values) (Tokens, error) {
	form.Set("client_id", c.cfg.ClientID)
	form.Set("resource", c.cfg.PublicURL)
	status, body, err := c.post(ctx, "/oauth/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		return Tokens{}, err
	}
	var answer struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return Tokens{}, fmt.Errorf("%w: its token endpoint answered %d without JSON", ErrUnavailable, status)
	}
	switch {
	case answer.Error == "invalid_grant":
		return Tokens{}, ErrInactive
	case status != http.StatusOK:
		// The error is a code from a closed list, and says what to set right.
		return Tokens{}, fmt.Errorf("%w: its token endpoint answered %d %q", ErrUnavailable, status, answer.Error)
	case answer.AccessToken == "" || answer.RefreshToken == "" || !strings.EqualFold(answer.TokenType, "Bearer") || answer.ExpiresIn <= 0:
		return Tokens{}, fmt.Errorf("%w: its token endpoint answered without usable tokens", ErrUnavailable)
	}
	return Tokens{Access: answer.AccessToken, Refresh: answer.RefreshToken,
		ExpiresAt: time.Now().Add(time.Duration(answer.ExpiresIn) * time.Second)}, nil
}

func (c *Catalyst) Person(ctx context.Context, accessToken string) (Person, error) {
	ask, err := json.Marshal(map[string]string{"token": accessToken, "resource": c.cfg.PublicURL})
	if err != nil {
		return Person{}, err
	}
	status, body, err := c.post(ctx, "/auth/introspect", "application/json", bytes.NewReader(ask))
	if err != nil {
		return Person{}, err
	}
	var answer struct {
		Active        *bool  `json:"active"`
		Version       string `json:"ver"`
		Subject       string `json:"sub"`
		PrincipalType string `json:"principal_type"`
		Email         string `json:"email"`
		DisplayName   string `json:"display_name"`
		Audience      string `json:"aud"`
		ClientID      string `json:"client_id"`
		Groups        []struct {
			ID string `json:"id"`
		} `json:"groups"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &answer) != nil || answer.Active == nil {
		return Person{}, fmt.Errorf("%w: its introspection answered %d", ErrUnavailable, status)
	}
	if !*answer.Active {
		return Person{}, ErrInactive
	}
	if answer.Version != contractVersion {
		return Person{}, fmt.Errorf("%w: its introspection speaks version %q and Hadron version %s", ErrUnavailable, answer.Version, contractVersion)
	}
	// The token must be one that was issued to Hadron, for Hadron, for a person.
	id, err := uuid.Parse(answer.Subject)
	if err != nil || answer.PrincipalType != "user" || answer.Audience != c.cfg.PublicURL || answer.ClientID != c.cfg.ClientID {
		return Person{}, ErrInactive
	}
	p := Person{ID: id, Email: answer.Email, Name: answer.DisplayName, GroupIDs: []string{}}
	for _, g := range answer.Groups {
		p.GroupIDs = append(p.GroupIDs, strings.ToLower(g.ID))
	}
	return p, nil
}

func (c *Catalyst) Revoke(ctx context.Context, refreshToken string) error {
	form := url.Values{"token": {refreshToken}, "client_id": {c.cfg.ClientID}}
	status, _, err := c.post(ctx, "/oauth/revoke", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err == nil && status != http.StatusOK {
		return fmt.Errorf("%w: its revocation endpoint answered %d", ErrUnavailable, status)
	}
	return err
}

// post sends one request. Its error never holds what was sent.
func (c *Catalyst) post(ctx context.Context, path, contentType string, body io.Reader) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.CatalystURL+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %s: %v", ErrUnavailable, path, err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %s: %v", ErrUnavailable, path, err)
	}
	return resp.StatusCode, answer, nil
}
