// Package signin is how people sign in to Hadron's web UI: its settings, and
// from them the flow with Catalyst, which holds the users.
//
// Sign-in is a setting. With it off, which is the default, nothing here runs
// and the server works on its API keys alone. The requirement is
// Specs/Hadron-sign-in.md.
package signin

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Mode says whether people sign in, and whether they have to.
type Mode string

const (
	// ModeOff is Hadron without users.
	ModeOff Mode = "off"
	// ModeOptional lets people sign in and holds those who do to their role.
	// A request with neither a session nor a key is treated as with ModeOff.
	ModeOptional Mode = "optional"
	// ModeRequired refuses a request with neither a session nor a key.
	ModeRequired Mode = "required"
)

// The settings. Every one but EnvMode is read only when sign-in is on.
const (
	EnvMode         = "HADRON_AUTH_MODE"
	EnvPublicURL    = "HADRON_PUBLIC_URL"
	EnvCatalystURL  = "HADRON_CATALYST_URL"
	EnvClientID     = "HADRON_CATALYST_CLIENT_ID"
	EnvAdminGroup   = "HADRON_ADMIN_GROUP_ID"
	EnvUserGroup    = "HADRON_USER_GROUP_ID"
	EnvSessionKey   = "HADRON_SESSION_KEY"
	EnvSessionIdle  = "HADRON_SESSION_IDLE"
	EnvSessionMax   = "HADRON_SESSION_MAX"
	EnvOfflineGrace = "HADRON_CATALYST_GRACE"
	EnvDirectoryKey = "HADRON_CATALYST_DIRECTORY_KEY"
)

// Defaults of the durations.
const (
	DefaultSessionIdle  = 8 * time.Hour
	DefaultSessionMax   = 12 * time.Hour
	DefaultOfflineGrace = time.Hour
)

// sessionKeyBytes is the length of the key Catalyst's tokens are encrypted
// with: AES-256.
const sessionKeyBytes = 32

// CallbackPath is where Catalyst sends a person back to.
const CallbackPath = "/auth/callback"

// Config is the sign-in settings of a server. With ModeOff only Mode is set.
type Config struct {
	Mode Mode
	// PublicURL is Hadron's address as a browser sees it, with no path and no
	// slash at its end. It is also the resource Catalyst's tokens are for.
	PublicURL string
	// CatalystURL is the issuer: the address of Catalyst's API.
	CatalystURL string
	// ClientID is the client Hadron is registered as in Catalyst.
	ClientID string
	// AdminGroup and UserGroup are the ids of the Catalyst groups whose
	// members are Hadron Admins and Hadron Users.
	AdminGroup, UserGroup string
	// SessionKey encrypts Catalyst's tokens in the database.
	SessionKey []byte
	// SessionIdle and SessionMax end a session after that long without use,
	// and after that long in any case.
	SessionIdle, SessionMax time.Duration
	// OfflineGrace is how long the last good answer about a person counts
	// while Catalyst cannot be reached.
	OfflineGrace time.Duration
	// DirectoryKey is the key of the service account that may read Catalyst's
	// directory. Without it nobody can be looked up, and so nobody added to a
	// project.
	DirectoryKey string
}

// On reports whether people can sign in.
func (c Config) On() bool { return c.Mode == ModeOptional || c.Mode == ModeRequired }

// CallbackURL is the return address registered in Catalyst.
func (c Config) CallbackURL() string { return c.PublicURL + CallbackPath }

// ConfigFromEnv reads the settings; getenv is os.Getenv. A setting that is
// missing or malformed is an error that names it and never its value, and the
// server does not start: falling back to open access would undo the setting.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	get := func(name string) string { return strings.TrimSpace(getenv(name)) }

	mode := Mode(strings.ToLower(get(EnvMode)))
	switch mode {
	case "", ModeOff:
		return Config{Mode: ModeOff}, nil
	case ModeOptional:
	case ModeRequired:
		return Config{}, fmt.Errorf("%s: required is not available yet; use optional", EnvMode)
	default:
		return Config{}, fmt.Errorf("%s must be off, optional or required", EnvMode)
	}

	c := Config{Mode: mode, ClientID: get(EnvClientID), DirectoryKey: get(EnvDirectoryKey)}
	if c.ClientID == "" {
		return Config{}, missing(EnvClientID)
	}
	var err error
	if c.PublicURL, err = origin(EnvPublicURL, get(EnvPublicURL)); err != nil {
		return Config{}, err
	}
	if c.CatalystURL, err = origin(EnvCatalystURL, get(EnvCatalystURL)); err != nil {
		return Config{}, err
	}
	if c.AdminGroup, err = groupID(EnvAdminGroup, get(EnvAdminGroup)); err != nil {
		return Config{}, err
	}
	if c.UserGroup, err = groupID(EnvUserGroup, get(EnvUserGroup)); err != nil {
		return Config{}, err
	}
	if c.AdminGroup == c.UserGroup {
		return Config{}, fmt.Errorf("%s and %s name the same group, which would make every user an admin", EnvAdminGroup, EnvUserGroup)
	}
	if c.SessionKey, err = sessionKey(get(EnvSessionKey)); err != nil {
		return Config{}, err
	}
	if c.SessionIdle, err = duration(EnvSessionIdle, get(EnvSessionIdle), DefaultSessionIdle); err != nil {
		return Config{}, err
	}
	if c.SessionMax, err = duration(EnvSessionMax, get(EnvSessionMax), DefaultSessionMax); err != nil {
		return Config{}, err
	}
	if c.OfflineGrace, err = duration(EnvOfflineGrace, get(EnvOfflineGrace), DefaultOfflineGrace); err != nil {
		return Config{}, err
	}
	return c, nil
}

func missing(name string) error {
	return fmt.Errorf("%s is required when %s is not off", name, EnvMode)
}

// origin reads an address with a scheme and a host and nothing after them. It
// must be https; http is for a developer's own machine.
func origin(name, value string) (string, error) {
	if value == "" {
		return "", missing(name)
	}
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || strings.Contains(value, "#") {
		return "", fmt.Errorf("%s must be an address such as https://hadron.example.com, with no path", name)
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname())) {
		return "", fmt.Errorf("%s must use https (http is accepted for localhost only)", name)
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

func loopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func groupID(name, value string) (string, error) {
	if value == "" {
		return "", missing(name)
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return "", fmt.Errorf("%s must be the id of a Catalyst group, a UUID", name)
	}
	return id.String(), nil
}

func sessionKey(value string) ([]byte, error) {
	if value == "" {
		return nil, missing(EnvSessionKey)
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != sessionKeyBytes {
		return nil, fmt.Errorf("%s must be %d random bytes in base64, as `openssl rand -base64 %d` prints", EnvSessionKey, sessionKeyBytes, sessionKeyBytes)
	}
	return key, nil
}

func duration(name, value string, fallback time.Duration) (time.Duration, error) {
	if value == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a duration above zero, such as 30m or 8h", name)
	}
	return d, nil
}

// EnumValues lists the modes for the OpenAPI document.
func (Mode) EnumValues() []string {
	return []string{string(ModeOff), string(ModeOptional), string(ModeRequired)}
}
