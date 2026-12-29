package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/signin"
)

// submittedGate returns a gate of a new lane that waits to be decided.
func (ts *testServer) submittedGate(p testProject) (lane, gate string) {
	ts.t.Helper()
	base := "/api/v1/projects/" + p.Slug
	var made struct {
		DisplayID string `json:"display_id"`
	}
	ts.do(http.MethodPost, base+"/lanes", p.APIKey, map[string]any{"name": "Gated"}).expectStatus(ts.t, http.StatusCreated).decodeData(ts.t, &made)
	lane = made.DisplayID
	ts.do(http.MethodPost, base+"/lanes/"+lane+"/transition", p.APIKey, map[string]any{"status": "active"}).expectStatus(ts.t, http.StatusOK)
	ts.do(http.MethodPost, base+"/lanes/"+lane+"/gates", p.APIKey, map[string]any{"title": "Ready?"}).expectStatus(ts.t, http.StatusCreated).decodeData(ts.t, &made)
	gate = made.DisplayID
	ts.do(http.MethodPost, base+"/gates/"+gate+"/submit", p.APIKey, map[string]any{"evidence": "see the tests"}).expectStatus(ts.t, http.StatusOK)
	return lane, gate
}

func (ts *testServer) cancelledTicket(p testProject) string {
	ts.t.Helper()
	id := ts.newTicket(p, "Closed too early")
	ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/tickets/"+id+"/transition", p.APIKey, map[string]any{"status": "cancelled", "reason": "r"}).expectStatus(ts.t, http.StatusOK)
	return id
}

type ownerAct struct {
	method, path string
	body         map[string]any
}

// ownerActs are the owner's actions, each on something of its own.
func (ts *testServer) ownerActs(p testProject) []ownerAct {
	base := "/api/v1/projects/" + p.Slug
	lane, gate := ts.submittedGate(p)
	return []ownerAct{
		{http.MethodPost, base + "/gates/" + gate + "/decide", map[string]any{"decision": "reject", "notes": "not yet"}},
		{http.MethodPost, base + "/tickets/" + ts.cancelledTicket(p) + "/reopen", map[string]any{"reason": "still wanted", "agent_id": "somebody-else"}},
		{http.MethodPatch, base + "/lanes/" + lane, map[string]any{"agent_cap": 7}},
		{http.MethodPost, base + "/lanes", map[string]any{"name": "Wide", "agent_cap": 8}},
		{http.MethodPatch, base, map[string]any{"settings": map[string]any{"default_agent_cap": 9}}},
	}
}

func TestASignedInProjectAdminDoesWhatIsTheOwners(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			s := newSignInServerIn(t, mode)
			project := s.newProject()
			acts := s.ownerActs(project)
			contributor, _ := s.member(project, "contributor")
			admin, ada := s.member(project, "admin")
			for _, a := range acts {
				if got := contributor.send(a.method, a.path, a.body, nil).expectStatus(t, http.StatusForbidden); codeAndMessage(got) != "ROLE_REQUIRED: this takes the role Project Admin" {
					t.Errorf("%s %s as a contributor: %s", a.method, a.path, codeAndMessage(got))
				}
			}
			for i, a := range acts {
				got := admin.send(a.method, a.path, a.body, nil)
				if got.Status > 299 {
					t.Fatalf("%s %s: %d %s", a.method, a.path, got.Status, got.Body)
				}
				if i == 0 {
					var gate struct {
						DecidedBy string `json:"decided_by"`
					}
					got.decodeData(t, &gate)
					if gate.DecidedBy != ada.Name {
						t.Errorf("decided by %q", gate.DecidedBy)
					}
				}
			}
			// Named by who is signed in, not by what the request says.
			log := admin.send(http.MethodGet, strings.TrimSuffix(acts[1].path, "/reopen")+"/log", nil, nil).expectStatus(t, http.StatusOK)
			if !strings.Contains(string(log.Body), ada.Name) || strings.Contains(string(log.Body), "somebody-else") {
				t.Errorf("the ticket's log: %s", log.Body)
			}
			var audited []string
			for _, line := range s.audit(project) {
				audited = append(audited, strings.Fields(line)[0])
			}
			if got := strings.Join(audited, " "); got != "gate_decided ticket_reopened settings_changed" {
				t.Errorf("audit: %s", got)
			}
			if got := s.audit(project)[2]; !strings.HasSuffix(got, `{"fields": ["settings.default_agent_cap"]}`) {
				t.Errorf("audit: %s", got)
			}
		})
	}
}

// A decision that was refused is not in the audit log, and one that cannot be
// put there does not count.
func TestADecisionAndItsAuditEntryAreOne(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	decide := s.ownerActs(project)[0]
	admin, _ := s.member(project, "admin")
	admin.send(decide.method, decide.path, map[string]any{"decision": "reject"}, nil).expectStatus(t, http.StatusBadRequest)
	mend := breakTable(t, "audit_log", "INSERT")
	if got := admin.send(decide.method, decide.path, decide.body, nil); got.Status < 400 {
		t.Errorf("decided without a record: %d", got.Status)
	}
	mend()
	if got := s.audit(project); len(got) != 0 {
		t.Errorf("audit: %q", got)
	}
	admin.send(decide.method, decide.path, decide.body, nil).expectStatus(t, http.StatusOK)
}

func TestWhereSignInIsRequiredNoKeyDoesWhatIsTheOwners(t *testing.T) {
	s := newSignInServerIn(t, signin.ModeRequired)
	project := s.newProject()
	owner := s.newOwnerKey(project, "owner")
	for _, a := range s.ownerActs(project) {
		for _, key := range []string{owner, project.APIKey} {
			if code := s.do(a.method, a.path, key, a.body).expectStatus(t, http.StatusForbidden).errorCode(t); code != "SIGN_IN_REQUIRED" {
				t.Errorf("%s %s: %s", a.method, a.path, code)
			}
		}
	}
	// It is an agent key now, and works as one.
	s.do(http.MethodPost, "/api/v1/projects/"+project.Slug+"/tickets", owner, map[string]any{"title": "t", "description": "d"}).expectStatus(t, http.StatusCreated)
}

// While sign-in is optional an owner key works as it did.
func TestWhereSignInIsOptionalAnOwnerKeyWorks(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	owner := s.newOwnerKey(project, "owner")
	for _, a := range s.ownerActs(project) {
		expectOwnerKeyRequired(t, s.do(a.method, a.path, project.APIKey, a.body))
		if got := s.do(a.method, a.path, owner, a.body); got.Status > 299 {
			t.Errorf("%s %s: %d %s", a.method, a.path, got.Status, got.Body)
		}
	}
}

// A signed-in Project Admin takes an owner key away, and never gets one: a key
// is held by agents, and none of theirs may decide.
func TestAProjectAdminRevokesAnOwnerKeyAndCannotGetOne(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	s.newOwnerKey(project, "owner")
	admin, _ := s.member(project, "admin")
	keys := "/api/v1/projects/" + project.Slug + "/keys"
	var list []struct{ ID, Role string }
	admin.send(http.MethodGet, keys, nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &list)
	id := ""
	for _, k := range list {
		if k.Role == "owner" {
			id = k.ID
		}
	}
	admin.send(http.MethodPost, keys, map[string]any{"name": "mine", "role": "owner"}, nil).expectStatus(t, http.StatusForbidden)
	admin.send(http.MethodPost, keys+"/"+id+"/rotate", nil, nil).expectStatus(t, http.StatusForbidden)
	admin.send(http.MethodDelete, keys+"/"+id, nil, nil).expectStatus(t, http.StatusNoContent)
}

func TestAnApprovalNamesWhoIsSignedIn(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	admin, ada := s.member(project, "admin")
	base := "/api/v1/projects/" + project.Slug + "/specs"
	var spec struct {
		ID         string
		ApprovedBy string `json:"approved_by"`
	}
	admin.send(http.MethodPost, base, map[string]any{"title": "t", "description": "d", "author": "a"}, nil).expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	admin.send(http.MethodPost, base+"/"+spec.ID+"/transition", map[string]any{"status": "review"}, nil).expectStatus(t, http.StatusOK)
	admin.send(http.MethodPost, base+"/"+spec.ID+"/transition", map[string]any{"status": "approved", "approved_by": "Somebody Else"}, nil).
		expectStatus(t, http.StatusOK).decodeData(t, &spec)
	if spec.ApprovedBy != ada.Name {
		t.Errorf("approved by %q", spec.ApprovedBy)
	}
}
