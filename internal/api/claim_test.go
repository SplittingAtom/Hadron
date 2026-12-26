package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// readyTicket creates a ticket and moves it to ready, the state agents claim from.
func (ts *testServer) readyTicket(p testProject, title string) string {
	ts.t.Helper()
	id := ts.newTicket(p, title)
	ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/tickets/"+id+"/transition", p.APIKey,
		map[string]any{"status": "ready"}).expectStatus(ts.t, http.StatusOK)
	return id
}

func (r *apiResponse) errorMessage(t *testing.T) string {
	t.Helper()
	var envelope struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	r.decodeJSON(t, &envelope)
	return envelope.Error.Message
}

// TestClaimIsAtomic fires simultaneous claims at one ticket. Exactly one may
// win; every other caller gets 409 naming the agent that holds the ticket.
func TestClaimIsAtomic(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug + "/tickets/"

	// Several rounds, because a single round can pass by luck of scheduling.
	for round := 0; round < 5; round++ {
		id := ts.readyTicket(project, fmt.Sprintf("Contended ticket %d", round))

		const agents = 8
		responses := make([]*apiResponse, agents)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := 0; i < agents; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				responses[i] = ts.do(http.MethodPost, base+id+"/claim", project.APIKey, map[string]any{
					"agent_id":       fmt.Sprintf("agent-%d", i),
					"agent_provider": "test",
				})
			}(i)
		}
		close(start)
		wg.Wait()

		winner := ""
		for i, resp := range responses {
			switch resp.Status {
			case http.StatusOK:
				if winner != "" {
					t.Fatalf("round %d: more than one claim succeeded", round)
				}
				winner = fmt.Sprintf("agent-%d", i)
			case http.StatusConflict:
			default:
				t.Fatalf("round %d: status = %d, want 200 or 409; body: %s", round, resp.Status, resp.Body)
			}
		}
		if winner == "" {
			t.Fatalf("round %d: no claim succeeded", round)
		}

		for _, resp := range responses {
			if resp.Status != http.StatusConflict {
				continue
			}
			if code := resp.errorCode(t); code != "CONFLICT" {
				t.Errorf("round %d: error code = %q, want CONFLICT", round, code)
			}
			// The message ends "claimed by <agent> (current status: ...)".
			if msg := resp.errorMessage(t); !strings.Contains(msg, "claimed by "+winner+" ") {
				t.Errorf("round %d: 409 message %q does not name the holder %q", round, msg, winner)
			}
		}

		var ticket struct {
			Status     string `json:"status"`
			AssignedTo string `json:"assigned_to"`
			Attempts   int    `json:"attempts"`
		}
		ts.do(http.MethodGet, base+id, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &ticket)
		if ticket.Status != "in_progress" || ticket.AssignedTo != winner || ticket.Attempts != 1 {
			t.Errorf("round %d: ticket = %+v, want in_progress held by %s after 1 attempt", round, ticket, winner)
		}
	}
}

// TestClaimRefusals covers the claims that are refused without a race.
func TestClaimRefusals(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug + "/tickets/"
	claim := func(id, agent string) *apiResponse {
		return ts.do(http.MethodPost, base+id+"/claim", project.APIKey,
			map[string]any{"agent_id": agent, "agent_provider": "test"})
	}

	t.Run("a held ticket answers 409 naming the holder", func(t *testing.T) {
		id := ts.readyTicket(project, "Held ticket")
		claim(id, "first-agent").expectStatus(t, http.StatusOK)

		resp := claim(id, "second-agent").expectStatus(t, http.StatusConflict)
		if msg := resp.errorMessage(t); !strings.Contains(msg, "first-agent") {
			t.Errorf("409 message %q does not name the holder", msg)
		}
	})

	t.Run("a ticket held by an unnamed agent still answers 409", func(t *testing.T) {
		id := ts.readyTicket(project, "Anonymously held ticket")
		claim(id, "").expectStatus(t, http.StatusOK)
		claim(id, "second-agent").expectStatus(t, http.StatusConflict)
	})

	t.Run("a backlog ticket answers 400, not 409", func(t *testing.T) {
		id := ts.newTicket(project, "Backlog ticket")
		claim(id, "any-agent").expectStatus(t, http.StatusBadRequest)
	})
}
