package models

import (
	"strings"
	"time"
)

// UnsignedCall is a kind of request that came with neither a session nor a
// key: a route, as the router spells it, and what sort of client asked.
type UnsignedCall struct {
	Method string `json:"method"`
	Route  string `json:"route" doc:"The route's pattern, such as /api/v1/projects/{slug}/tickets. It does not say which project."`
	Client string `json:"client" doc:"The name of the program, from its User-Agent header without version or details: curl, for one. browser is any web browser, the web UI with nobody signed in included; unnamed sent no name; other is one whose name is not shown, or one too many."`
}

// UnsignedCaller is how often a kind of unsigned request was served.
type UnsignedCaller struct {
	UnsignedCall
	Requests  int64     `json:"requests"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// The clients that are not called by a name they sent.
const (
	ClientBrowser = "browser"
	ClientUnnamed = "unnamed"
	ClientOther   = "other"
)

const (
	maxClientName   = 32
	maxClientDigits = 4
)

// ClientName is what a caller is called in the report of unsigned callers. The
// header is the caller's to write, so of it only the name of the program is
// used, and only when it looks like one: not an email address, an IP address, a
// key or another long secret.
func ClientName(userAgent string) string {
	userAgent = strings.TrimSpace(userAgent)
	if userAgent == "" {
		return ClientUnnamed
	}
	name := userAgent
	if end := strings.IndexAny(name, "/ (;,\t"); end >= 0 {
		name = name[:end]
	}
	if name == "Mozilla" {
		return ClientBrowser
	}
	if name == "" || len(name) > maxClientName || strings.Contains(strings.ToLower(name), "hdn_") {
		return ClientOther
	}
	digits := 0
	for i, c := range []byte(name) {
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		switch {
		case letter:
		case i == 0:
			return ClientOther
		case c >= '0' && c <= '9':
			if digits++; digits > maxClientDigits {
				return ClientOther
			}
		case c != '-' && c != '_' && c != '.':
			return ClientOther
		}
	}
	return name
}
