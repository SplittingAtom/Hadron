package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// In progress has the agent's own tickets first, those it works on for a
// person too, and then the newest of the others, five in all.
func TestBriefingHasOwnWorkFirst(t *testing.T) {
	f := newLaneFixture(t)
	hold := func(title, agent, personID string) {
		if _, err := testPool.Exec(context.Background(),
			`UPDATE tickets SET status = 'in_progress', assigned_to = $2, assigned_to_id = NULLIF($3, '')::uuid WHERE id = $1`,
			f.ticket(t, title, nil).ID, agent, personID); err != nil {
			t.Fatal(err)
		}
	}
	hold("Mine", "me-1", "")
	hold("Mine for Ada", "me-1 for Ada", "00000000-0000-4000-8000-000000000001")
	hold("Of a namesake", "me-1 for show", "")
	for i := range 6 {
		hold(fmt.Sprintf("Theirs %d", i), "them-1", "")
	}
	titles := func(agent string) string {
		var out []string
		for _, line := range strings.Split(section(f.briefingFor(t, agent), "In progress"), "\n") {
			if _, rest, ok := strings.Cut(line, "[in_progress] "); ok {
				title, who, _ := strings.Cut(rest, " — ")
				if strings.Contains(who, "(you)") {
					title += "*"
				}
				out = append(out, title)
			}
		}
		return strings.Join(out, ", ")
	}
	for agent, want := range map[string]string{
		"me-1":   "Mine for Ada*, Mine*, Theirs 5, Theirs 4, Theirs 3",
		"them-1": "Theirs 5*, Theirs 4*, Theirs 3*, Theirs 2*, Theirs 1*",
		"":       "Theirs 5, Theirs 4, Theirs 3, Theirs 2, Theirs 1",
	} {
		if got := titles(agent); got != want {
			t.Errorf("for %q: %s, want %s", agent, got, want)
		}
	}
}

// A search longer than the limit is cut between characters.
func TestSearchCutsBetweenCharacters(t *testing.T) {
	f := newLaneFixture(t)
	f.do(http.MethodGet, "/tickets/search?q="+url.QueryEscape("x"+strings.Repeat("é", 300)), nil).expectStatus(t, http.StatusOK)
}
