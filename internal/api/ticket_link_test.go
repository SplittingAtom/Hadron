package api_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"
)

// linkLog returns the log lines of a ticket that record a link.
func (l *lifecycle) linkLog(t *testing.T, id string) []string {
	t.Helper()
	var lines []string
	for _, msg := range l.logMessages(t, id) {
		if strings.HasPrefix(msg, "Linked as ") || strings.HasPrefix(msg, "Marked as ") {
			lines = append(lines, msg)
		}
	}
	return lines
}

// Repeating a link succeeds and changes nothing, so it writes nothing in the
// ticket's log, whichever way the link is sent.
func TestRepeatedLinkIsLoggedOnce(t *testing.T) {
	l := newLifecycle(t)
	mcp := l.ts.mcp(l.ts.createKey(t, l.project, map[string]any{"name": unique("plan"), "agent_id": "plan-1", "tool_set": "planner"}))

	ways := map[string]func(t *testing.T, id, target, linkType string){
		"single": func(t *testing.T, id, target, linkType string) {
			l.post(t, id, "links", map[string]any{"ticket_id": target, "link_type": linkType}).expectStatus(t, http.StatusOK)
		},
		"bulk": func(t *testing.T, id, target, linkType string) {
			out := l.bulk(t, "link", map[string]any{"tickets": []string{id}, "ticket_id": target, "link_type": linkType})
			if out.Succeeded != 1 {
				t.Errorf("bulk link: %+v", out)
			}
		},
		"MCP": func(t *testing.T, id, target, linkType string) {
			mcp.call(t, "hadron_update", map[string]any{"tasks": []string{id}, "links": map[string]any{linkType: []string{target}}})
		},
	}
	for name, link := range ways {
		t.Run(name, func(t *testing.T) {
			id, target := l.get(t, l.ts.newTicket(l.project, "Source")).DisplayID, l.get(t, l.ts.newTicket(l.project, "Target")).DisplayID
			link(t, id, target, "related")
			for _, repeat := range ways {
				repeat(t, id, target, "related")
			}
			if got := l.linkLog(t, id); len(got) != 1 || got[0] != "Linked as related to "+target+": Target" {
				t.Errorf("link log after repeats = %q, want one line", got)
			}

			// Another type is another link, with its own line.
			link(t, id, target, "duplicates")
			if got := l.linkLog(t, id); len(got) != 2 {
				t.Errorf("link log after a second type = %q, want two lines", got)
			}
			if links := l.links(t, id).Links; len(links) != 2 {
				t.Errorf("links = %+v, want two", links)
			}
		})
	}

	t.Run("a link removed and added again is logged again", func(t *testing.T) {
		id, target := l.ts.newTicket(l.project, "Source"), l.ts.newTicket(l.project, "Target")
		ways["single"](t, id, target, "related")
		l.ts.do(http.MethodDelete, l.base+"/"+id+"/links/related/"+target, l.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
		ways["single"](t, id, target, "related")
		if got := l.linkLog(t, id); len(got) != 2 {
			t.Errorf("link log = %q, want two lines", got)
		}
	})

	t.Run("requests at the same moment", func(t *testing.T) {
		id, target := l.ts.newTicket(l.project, "Source"), l.ts.newTicket(l.project, "Target")
		const requests = 8
		responses := make([]*apiResponse, requests)
		var wg sync.WaitGroup
		for i := range requests {
			wg.Go(func() {
				responses[i] = l.post(t, id, "links", map[string]any{"ticket_id": target, "link_type": "related"})
			})
		}
		wg.Wait()
		for _, resp := range responses {
			resp.expectStatus(t, http.StatusOK)
		}
		if got := l.linkLog(t, id); len(got) != 1 {
			t.Errorf("link log = %q, want one line", got)
		}
	})
}
