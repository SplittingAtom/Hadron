package models

import (
	"strings"
	"testing"
)

func TestClientNameTellsNoSecretsAndNoAddresses(t *testing.T) {
	for sent, want := range map[string]string{
		"":                            "unnamed",
		"  ":                          "unnamed",
		"curl/8.5.0":                  "curl",
		"python-requests/2.32.3":      "python-requests",
		"Go-http-client/1.1":          "Go-http-client",
		"board_sync.sh":               "board_sync.sh",
		"nightly report":              "nightly",
		"Mozilla/5.0 (X11; Linux) ok": "browser",
		// What must not be in the report.
		"ada@example.com":                     "other",
		"mailto:ada@example.com":              "other",
		"192.0.2.17":                          "other",
		"[2001:db8::1]":                       "other",
		"hdn_proj_abcdefgh":                   "other",
		"x-HDN_prov_abc":                      "other",
		"tool/1 (ada@example.com; 192.0.2.1)": "tool",
		"a1b2c3d4e5f6":                        "other",
		strings.Repeat("a", 33):               "other",
		"/1.0":                                "other",
		"<script>alert(1)</script>":           "other",
		"na\x00me":                            "other",
		"Zoë":                                 "other",
	} {
		if got := ClientName(sent); got != want {
			t.Errorf("ClientName(%q) = %q, want %q", sent, got, want)
		}
	}
}
