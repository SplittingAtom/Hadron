package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

func TestKeysListAndSet(t *testing.T) {
	in := newInstance(t)
	contains(t, in.ok(cmdKeys, "ls"), "default  agent, core tools\n")
	want(t, in.ok(cmdKeys, "set", "default", "--tools=coordinator"), "key default has the coordinator tools\n")
	contains(t, in.ok(cmdKeys, "ls"), "default  agent, coordinator tools\n")
	contains(t, in.refused(cmdKeys, "set", "default", "--tools=everything"), "valid values are reader, core, planner, coordinator")
	contains(t, in.refused(cmdKeys, "set", "nobody", "--tools=core"), `no key "nobody"`)
	contains(t, in.refused(cmdKeys, "set", "default"), "usage: hadron keys")
	if err := cmdKeys(nil, "/p", nil, nil); err == nil || !strings.Contains(err.Error(), "usage: hadron keys") {
		t.Errorf("no arguments: %v", err)
	}
}

func TestKeyNotes(t *testing.T) {
	now := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	past, future, agent := now.AddDate(0, 0, -1), now.AddDate(0, 0, 1), "builder"
	for want, k := range map[string]models.APIKey{
		"":                     {},
		", agent builder":      {AgentID: &agent},
		", expired 2030-01-01": {ExpiresAt: &past},
		", expires 2030-01-03": {ExpiresAt: &future},
	} {
		if got := keyNotes(&k, now); got != want {
			t.Errorf("notes %q, want %q", got, want)
		}
	}
}
