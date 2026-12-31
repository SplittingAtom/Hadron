package signin

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func settings(changes map[string]string) func(string) string {
	all := map[string]string{
		EnvMode:        "optional",
		EnvPublicURL:   "https://hadron.example.com",
		EnvCatalystURL: "https://catalyst-api.example.com/",
		EnvClientID:    "client-1",
		EnvAdminGroup:  "11111111-1111-4111-8111-111111111111",
		EnvUserGroup:   "22222222-2222-4222-8222-222222222222",
		EnvSessionKey:  base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	for name, value := range changes {
		all[name] = value
	}
	return func(name string) string { return all[name] }
}

func TestSignInIsOffUnlessAskedFor(t *testing.T) {
	for _, mode := range []string{"", "off", " OFF "} {
		// Off reads nothing else, so a broken setting beside it does not matter.
		c, err := ConfigFromEnv(settings(map[string]string{EnvMode: mode, EnvSessionKey: "short"}))
		if err != nil || c.On() || c.Mode != ModeOff {
			t.Errorf("mode %q: %+v, %v; want off", mode, c, err)
		}
	}
}

func TestConfigFromEnv(t *testing.T) {
	c, err := ConfigFromEnv(settings(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !c.On() || c.CatalystURL != "https://catalyst-api.example.com" || c.CallbackURL() != "https://hadron.example.com/auth/callback" {
		t.Errorf("config = %+v", c)
	}
	if c.SessionIdle != 8*time.Hour || c.SessionMax != 12*time.Hour || c.OfflineGrace != time.Hour {
		t.Errorf("default durations = %v, %v, %v", c.SessionIdle, c.SessionMax, c.OfflineGrace)
	}
	c, err = ConfigFromEnv(settings(map[string]string{EnvPublicURL: "http://localhost:18882", EnvSessionIdle: "30m"}))
	if err != nil || c.PublicURL != "http://localhost:18882" || c.SessionIdle != 30*time.Minute {
		t.Errorf("local config = %+v, %v", c, err)
	}
}

// The modes with sign-in take the same settings, so changing between them is
// changing one.
func TestConfigReadsEveryMode(t *testing.T) {
	for value, want := range map[string]Mode{"off": ModeOff, "": ModeOff, "optional": ModeOptional, " Required ": ModeRequired} {
		c, err := ConfigFromEnv(settings(map[string]string{EnvMode: value}))
		if err != nil || c.Mode != want || c.On() != (want != ModeOff) {
			t.Errorf("%q: %+v, %v", value, c.Mode, err)
		}
	}
}

// A setting that is missing or wrong stops the server, and the message names
// the setting and does not repeat what was in it.
func TestConfigRefusesWhatItCannotUse(t *testing.T) {
	const secretish = "do-not-print-me"
	cases := map[string][]string{
		EnvMode:         {"on", "require", secretish},
		EnvPublicURL:    {"", "hadron.example.com", "http://hadron.example.com", "https://hadron.example.com/app", "https://a@b.example.com", "https://h.example.com#x", "https://h.example.com?x=1"},
		EnvCatalystURL:  {"", "http://catalyst.example.com", "://"},
		EnvClientID:     {"", "  "},
		EnvAdminGroup:   {"", "Hadron Administrators", "22222222-2222-4222-8222-222222222222"},
		EnvUserGroup:    {"", secretish},
		EnvSessionKey:   {"", secretish, base64.StdEncoding.EncodeToString(make([]byte, 16))},
		EnvSessionIdle:  {"8", "0s", "-1h"},
		EnvSessionMax:   {"soon"},
		EnvOfflineGrace: {"0"},
	}
	for name, values := range cases {
		for _, value := range values {
			_, err := ConfigFromEnv(settings(map[string]string{name: value}))
			if err == nil {
				t.Errorf("%s=%q was accepted", name, value)
				continue
			}
			if !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), secretish) {
				t.Errorf("%s=%q: error %q must name the setting and not its value", name, value, err)
			}
		}
	}
}
