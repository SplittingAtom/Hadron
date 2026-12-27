package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The agent cap is the owner's (HDN-24, owner decision of 2026-12-27): a lane
// gets the project's default_agent_cap, and only an owner key chooses another
// cap, changes a lane's cap or changes the default. Each rule is asked by an
// agent key, an owner key and the web UI, which sends no key.

type capFixture struct {
	ts      *testServer
	project testProject
	base    string
	owner   string
}

func newCapFixture(t *testing.T) *capFixture {
	ts := newTestServer(t)
	p := ts.newProject()
	return &capFixture{ts: ts, project: p, base: "/api/v1/projects/" + p.Slug, owner: ts.newOwnerKey(p, "the-owner")}
}

// capCaller is one way of asking: with a key, or as the web UI does.
type capCaller struct {
	name string
	do   func(method, path string, body any) *apiResponse
}

func (f *capFixture) agent() capCaller {
	return capCaller{"an agent key", func(method, path string, body any) *apiResponse {
		return f.ts.do(method, f.base+path, f.project.APIKey, body)
	}}
}

func (f *capFixture) ownerKey() capCaller {
	return capCaller{"an owner key", func(method, path string, body any) *apiResponse {
		return f.ts.do(method, f.base+path, f.owner, body)
	}}
}

func (f *capFixture) browser() capCaller {
	return capCaller{"the web UI", func(method, path string, body any) *apiResponse {
		return f.ts.doWithHeaders(method, f.base+path, "", body, f.ts.browserHeaders())
	}}
}

type capLane struct {
	ID        string `json:"id"`
	DisplayID string `json:"display_id"`
	Name      string `json:"name"`
	Goal      string `json:"goal"`
	AgentCap  int    `json:"agent_cap"`
}

func (f *capFixture) lane(t *testing.T, id string) capLane {
	t.Helper()
	var lane capLane
	f.agent().do(http.MethodGet, "/lanes/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &lane)
	return lane
}

func (f *capFixture) lanes(t *testing.T) int {
	t.Helper()
	var lanes []capLane
	return f.agent().do(http.MethodGet, "/lanes", nil).expectStatus(t, http.StatusOK).decodeItems(t, &lanes)
}

func created(t *testing.T, resp *apiResponse) capLane {
	t.Helper()
	var lane capLane
	resp.expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	return lane
}

// ownerOnly checks a refusal: 403 OWNER_KEY_REQUIRED with a message that
// holds every one of the given texts.
func ownerOnly(t *testing.T, who string, resp *apiResponse, texts ...string) {
	t.Helper()
	expectOwnerKeyRequired(t, resp)
	message := resp.errorMessage(t)
	for _, text := range texts {
		if !strings.Contains(message, text) {
			t.Errorf("%s: refusal %q does not say %q", who, message, text)
		}
	}
}

func (f *capFixture) setDefault(t *testing.T, n int) {
	t.Helper()
	f.ownerKey().do(http.MethodPatch, "", map[string]any{"settings": map[string]any{"default_agent_cap": n}}).expectStatus(t, http.StatusOK)
}

func TestLaneCreateTakesTheDefaultAgentCap(t *testing.T) {
	f := newCapFixture(t)
	notOwners := []capCaller{f.agent(), f.browser()}

	// Everyone gets the default, 3 in a project whose owner set none.
	for _, c := range []capCaller{f.agent(), f.browser(), f.ownerKey()} {
		if lane := created(t, c.do(http.MethodPost, "/lanes", map[string]any{"name": "By default"})); lane.AgentCap != 3 {
			t.Errorf("%s: agent_cap = %d, want the default 3", c.name, lane.AgentCap)
		}
	}

	// Only an owner key chooses another cap. A refusal creates nothing, and
	// says what the default is and that the owner sets caps.
	before := f.lanes(t)
	for _, c := range notOwners {
		for _, n := range []int{1, 2, 5} {
			ownerOnly(t, c.name, c.do(http.MethodPost, "/lanes", map[string]any{"name": "Chosen", "agent_cap": n}),
				"agent_cap: ", "the owner sets agent caps", "default_agent_cap, which is 3")
		}
	}
	if after := f.lanes(t); after != before {
		t.Errorf("refused requests created %d lanes", after-before)
	}
	if lane := created(t, f.ownerKey().do(http.MethodPost, "/lanes", map[string]any{"name": "Chosen", "agent_cap": 5})); lane.AgentCap != 5 {
		t.Errorf("an owner key: agent_cap = %d, want 5", lane.AgentCap)
	}

	// Naming the default changes nothing, so a client that sends it is not
	// refused.
	for _, c := range notOwners {
		if lane := created(t, c.do(http.MethodPost, "/lanes", map[string]any{"name": "Named", "agent_cap": 3})); lane.AgentCap != 3 {
			t.Errorf("%s: agent_cap = %d, want 3", c.name, lane.AgentCap)
		}
	}

	// A cap that is no cap is 400 for everyone, the owner included.
	for _, c := range []capCaller{f.agent(), f.browser(), f.ownerKey()} {
		for _, n := range []int{0, -1, 101} {
			resp := c.do(http.MethodPost, "/lanes", map[string]any{"name": "Bad", "agent_cap": n}).expectStatus(t, http.StatusBadRequest)
			if message := resp.errorMessage(t); !strings.Contains(message, "agent_cap: expected a whole number of agents from 1 to 100") {
				t.Errorf("%s, cap %d: message = %q", c.name, n, message)
			}
		}
	}

	// Another project's owner key is no owner here.
	other := f.ts.newProject()
	otherOwner := f.ts.newOwnerKey(other, "owner")
	if resp := f.ts.do(http.MethodPost, f.base+"/lanes", otherOwner, map[string]any{"name": "Theirs", "agent_cap": 5}); resp.Status != http.StatusForbidden {
		t.Errorf("another project's owner key: status %d, want 403", resp.Status)
	}
}

// Changing default_agent_cap changes the lanes created afterwards, and no
// lane that exists.
func TestDefaultAgentCapAppliesToNewLanes(t *testing.T) {
	f := newCapFixture(t)
	earlier := created(t, f.agent().do(http.MethodPost, "/lanes", map[string]any{"name": "Earlier"}))

	f.setDefault(t, 4)
	for _, c := range []capCaller{f.agent(), f.browser(), f.ownerKey()} {
		if lane := created(t, c.do(http.MethodPost, "/lanes", map[string]any{"name": "Later"})); lane.AgentCap != 4 {
			t.Errorf("%s: agent_cap = %d, want the project's default 4", c.name, lane.AgentCap)
		}
	}
	if got := f.lane(t, earlier.ID); got.AgentCap != 3 {
		t.Errorf("the earlier lane's cap = %d, want it kept at 3", got.AgentCap)
	}
	// What an agent may name follows the default.
	created(t, f.agent().do(http.MethodPost, "/lanes", map[string]any{"name": "Named", "agent_cap": 4}))
	ownerOnly(t, "an agent key", f.agent().do(http.MethodPost, "/lanes", map[string]any{"name": "Old default", "agent_cap": 3}),
		"default_agent_cap, which is 4")
}

type capLogEntry struct {
	Kind     string         `json:"kind"`
	Message  string         `json:"message"`
	Metadata map[string]any `json:"metadata"`
}

func (f *capFixture) planChanges(t *testing.T, lane string) []capLogEntry {
	t.Helper()
	var entries []capLogEntry
	f.agent().do(http.MethodGet, "/lanes/"+lane+"/log?kind=plan_change", nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	return entries
}

func TestLaneAgentCapChangeTakesAnOwnerKey(t *testing.T) {
	f := newCapFixture(t)
	lane := created(t, f.agent().do(http.MethodPost, "/lanes", map[string]any{"name": "Capped", "goal": "Stay within the cap"}))
	path := "/lanes/" + lane.DisplayID

	// An agent key and the web UI are refused, and nothing in the request
	// is stored, the fields anyone may change included.
	for _, c := range []capCaller{f.agent(), f.browser()} {
		ownerOnly(t, c.name, c.do(http.MethodPatch, path, map[string]any{"agent_cap": 5}),
			"agent_cap: ", "the owner sets agent caps", lane.DisplayID, "from 3 to 5")
		ownerOnly(t, c.name, c.do(http.MethodPatch, path, map[string]any{"agent_cap": 1, "name": "Renamed with a cap"}))
	}
	if got := f.lane(t, lane.ID); got.AgentCap != 3 || got.Name != "Capped" {
		t.Errorf("a refused request changed the lane: %+v", got)
	}

	// The other fields take any key, with or without the cap the lane
	// already has.
	for i, c := range []capCaller{f.agent(), f.browser()} {
		name := []string{"Renamed by an agent", "Renamed in the browser"}[i]
		var got capLane
		c.do(http.MethodPatch, path, map[string]any{"name": name, "goal": "A new goal"}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.Name != name || got.Goal != "A new goal" || got.AgentCap != 3 {
			t.Errorf("%s: lane = %+v", c.name, got)
		}
		c.do(http.MethodPatch, path, map[string]any{"name": name + " again", "agent_cap": 3}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.Name != name+" again" || got.AgentCap != 3 {
			t.Errorf("%s, sending the unchanged cap: lane = %+v", c.name, got)
		}
	}
	if entries := f.planChanges(t, lane.ID); len(entries) != 0 {
		t.Errorf("the lane log has cap entries before any cap change: %+v", entries)
	}

	// An owner key changes it, and the change is in the lane log with the
	// old cap, the new one and who changed it.
	var got capLane
	f.ownerKey().do(http.MethodPatch, path, map[string]any{"agent_cap": 5, "goal": "More agents"}).expectStatus(t, http.StatusOK).decodeData(t, &got)
	if got.AgentCap != 5 || got.Goal != "More agents" {
		t.Errorf("an owner key: lane = %+v", got)
	}
	entries := f.planChanges(t, lane.ID)
	if len(entries) != 1 {
		t.Fatalf("plan_change entries = %+v, want the one cap change", entries)
	}
	entry := entries[0]
	if entry.Message != "Agent cap of lane "+lane.DisplayID+" changed from 3 to 5" {
		t.Errorf("message = %q", entry.Message)
	}
	if entry.Metadata["event"] != "agent_cap_changed" || entry.Metadata["from"] != float64(3) || entry.Metadata["to"] != float64(5) || entry.Metadata["actor"] != "the-owner" {
		t.Errorf("metadata = %v, want the event, from 3, to 5 and the owner key as actor", entry.Metadata)
	}

	// The cap the lane has is not a change, for the owner either.
	f.ownerKey().do(http.MethodPatch, path, map[string]any{"agent_cap": 5}).expectStatus(t, http.StatusOK)
	if entries := f.planChanges(t, lane.ID); len(entries) != 1 {
		t.Errorf("an unchanged cap was logged: %+v", entries)
	}
	// An agent may now send 5, and no longer 3.
	f.agent().do(http.MethodPatch, path, map[string]any{"agent_cap": 5}).expectStatus(t, http.StatusOK)
	ownerOnly(t, "an agent key", f.agent().do(http.MethodPatch, path, map[string]any{"agent_cap": 3}), "from 5 to 3")

	for _, n := range []int{0, -2, 101} {
		resp := f.ownerKey().do(http.MethodPatch, path, map[string]any{"agent_cap": n}).expectStatus(t, http.StatusBadRequest)
		if message := resp.errorMessage(t); !strings.Contains(message, "agent_cap: expected a whole number of agents from 1 to 100") {
			t.Errorf("cap %d: message = %q", n, message)
		}
	}
	if got := f.lane(t, lane.ID); got.AgentCap != 5 {
		t.Errorf("agent_cap = %d after the refusals, want 5", got.AgentCap)
	}
}

// default_agent_cap is read by anyone, with its default, and changed by an
// owner key only. A client that sends back the value it read is not refused.
func TestDefaultAgentCapIsReadByAnyoneAndSetByTheOwner(t *testing.T) {
	f := newCapFixture(t)
	read := func(t *testing.T, c capCaller) int {
		t.Helper()
		var project struct {
			Settings struct {
				DefaultAgentCap *int `json:"default_agent_cap"`
				LaneStale       int  `json:"lane_stale_minutes"`
			} `json:"settings"`
		}
		c.do(http.MethodGet, "", nil).expectStatus(t, http.StatusOK).decodeData(t, &project)
		if project.Settings.DefaultAgentCap == nil {
			t.Fatalf("%s: the project does not show default_agent_cap", c.name)
		}
		return *project.Settings.DefaultAgentCap
	}
	stored := func(t *testing.T) map[string]any {
		t.Helper()
		var raw []byte
		if err := testPool.QueryRow(t.Context(), `SELECT COALESCE(settings, '{}'::jsonb) FROM projects WHERE id = $1`, f.project.ID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	keyless := capCaller{"a keyless read", func(method, path string, body any) *apiResponse {
		return f.ts.do(method, f.base+path, "", body)
	}}
	for _, c := range []capCaller{f.agent(), f.browser(), f.ownerKey(), keyless} {
		if got := read(t, c); got != 3 {
			t.Errorf("%s: default_agent_cap = %d, want the default 3", c.name, got)
		}
	}

	settings := func(s map[string]any) map[string]any { return map[string]any{"settings": s} }
	for _, c := range []capCaller{f.agent(), f.browser()} {
		ownerOnly(t, c.name, c.do(http.MethodPatch, "", settings(map[string]any{"default_agent_cap": 4})),
			"settings.default_agent_cap: ", "hadron settings set default-agent-cap")
		// The value in effect is not a change. It is taken with the other
		// settings and not stored: the project still follows the default.
		c.do(http.MethodPatch, "", settings(map[string]any{"default_agent_cap": 3, "lane_stale_minutes": 20})).expectStatus(t, http.StatusOK)
	}
	if got := stored(t); got["default_agent_cap"] != nil || got["lane_stale_minutes"] != float64(20) {
		t.Errorf("stored settings = %v, want the threshold and no cap", got)
	}

	f.setDefault(t, 6)
	if got := read(t, f.agent()); got != 6 {
		t.Errorf("default_agent_cap = %d after the owner set 6", got)
	}
	f.agent().do(http.MethodPatch, "", settings(map[string]any{"default_agent_cap": 6})).expectStatus(t, http.StatusOK)
	ownerOnly(t, "an agent key", f.agent().do(http.MethodPatch, "", settings(map[string]any{"default_agent_cap": 3})))
	if got := read(t, f.browser()); got != 6 {
		t.Errorf("default_agent_cap = %d, want the owner's 6 kept", got)
	}
}

// A run started with its lane at the cap is started all the same: 201, the
// warning beside the run and in meta.warnings, and a cap_exceeded entry in
// the lane log. A run outside any lane has no cap.
func TestOverCapRunWarnsInMeta(t *testing.T) {
	f := newCapFixture(t)
	f.setDefault(t, 1)
	lane := created(t, f.agent().do(http.MethodPost, "/lanes", map[string]any{"name": "One at a time"}))

	type answer struct {
		Data struct {
			Status  string `json:"status"`
			Warning string `json:"warning"`
		} `json:"data"`
		Meta struct {
			Warnings []string `json:"warnings"`
		} `json:"meta"`
	}
	start := func(t *testing.T, body map[string]any) (answer, bool) {
		t.Helper()
		var a answer
		resp := f.agent().do(http.MethodPost, "/runs", body).expectStatus(t, http.StatusCreated)
		resp.decodeJSON(t, &a)
		return a, strings.Contains(string(resp.Body), `"warnings"`)
	}

	if first, has := start(t, map[string]any{"lane": lane.DisplayID}); first.Data.Warning != "" || has {
		t.Errorf("the first run of a lane capped at 1 was warned about: %+v", first)
	}
	for running := 2; running <= 3; running++ {
		want := "over agent cap " + string(rune('0'+running)) + "/1 in lane " + lane.DisplayID
		over, _ := start(t, map[string]any{"lane": lane.DisplayID})
		if over.Data.Status != "running" || over.Data.Warning != want {
			t.Errorf("run %d: status %q, warning %q, want %q", running, over.Data.Status, over.Data.Warning, want)
		}
		if len(over.Meta.Warnings) != 1 || over.Meta.Warnings[0] != want {
			t.Errorf("run %d: meta.warnings = %v, want [%q]", running, over.Meta.Warnings, want)
		}
	}
	var entries []capLogEntry
	f.agent().do(http.MethodGet, "/lanes/"+lane.ID+"/log?kind=cap_exceeded", nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	if len(entries) != 2 {
		t.Fatalf("cap_exceeded entries = %+v, want one for each run over the cap", entries)
	}
	// Newest first.
	if !strings.Contains(entries[0].Message, "over agent cap 3/1") || entries[0].Metadata["agent_cap"] != float64(1) || entries[0].Metadata["running"] != float64(3) {
		t.Errorf("entry = %+v", entries[0])
	}

	// Runs outside a lane have no cap: any number start unwarned.
	for i := 0; i < 4; i++ {
		if free, has := start(t, map[string]any{"label": "no lane"}); free.Data.Warning != "" || has {
			t.Errorf("a run outside any lane was warned about: %+v", free)
		}
	}
}
