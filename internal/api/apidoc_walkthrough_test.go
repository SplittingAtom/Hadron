package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/openapi"
)

// The tests in this file run the examples of the agent API reference instead
// of reading them. The other reference tests compare names: a path, a field,
// a query parameter. They pass for an example that sends the right fields in
// the wrong order of calls, or reads a field the answer does not have. These
// send what the reference shows to the real router and read what comes back.

// shellCommand is one curl example: what it sends, the variable its output is
// kept in, the jq filter its output is piped through, and the result the
// reference shows beside it in a trailing comment.
type shellCommand struct {
	text, method, url, body string
	assign, jq, shows       string
}

// commandStart is the first line of an example: "curl ..." or "RUN=$(curl ...".
var commandStart = regexp.MustCompile(`^(?:([A-Z][A-Z0-9_]*)=\$\()?curl `)

// bashBlocks returns the contents of the fenced bash blocks of a text.
func bashBlocks(text string) []string {
	var blocks []string
	for {
		_, rest, found := strings.Cut(text, "```bash\n")
		if !found {
			return blocks
		}
		block, after, closed := strings.Cut(rest, "```")
		if !closed {
			return blocks
		}
		blocks = append(blocks, block)
		text = after
	}
}

// shellCommands returns the curl commands of a bash block, in order. A
// command runs from its first line to the next blank line, comment line or
// command.
func shellCommands(block string) []string {
	var commands []string
	open := false
	for _, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case commandStart.MatchString(trimmed):
			commands = append(commands, trimmed)
			open = true
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			open = false
		case open:
			commands[len(commands)-1] += "\n" + trimmed
		}
	}
	return commands
}

// parseCommand reads a curl command the way a shell would, as far as the
// reference's examples go: single quotes are literal, double quotes expand
// $NAME from vars, a backslash at the end of a line continues it, and the
// command ends at an unquoted pipe, closing parenthesis or comment.
func parseCommand(t *testing.T, text string, vars map[string]string) shellCommand {
	t.Helper()
	cmd := shellCommand{text: text, method: http.MethodGet}
	if m := commandStart.FindStringSubmatch(text); m != nil {
		cmd.assign = m[1]
	}
	rest := text[strings.Index(text, "curl ")+len("curl "):]

	expand := func(s string) string {
		return regexp.MustCompile(`\$([A-Z][A-Z0-9_]*)`).ReplaceAllStringFunc(s, func(name string) string {
			value, ok := vars[name[1:]]
			if !ok {
				t.Fatalf("the example uses %s before anything sets it:\n%s", name, text)
			}
			return value
		})
	}

	var words []string
	var word strings.Builder
	inWord := false
	flush := func() {
		if inWord {
			words = append(words, word.String())
			word.Reset()
			inWord = false
		}
	}
	i := 0
scan:
	for i < len(rest) {
		c := rest[i]
		switch {
		case c == '\'':
			end := strings.IndexByte(rest[i+1:], '\'')
			if end < 0 {
				t.Fatalf("unclosed single quote in:\n%s", text)
			}
			word.WriteString(rest[i+1 : i+1+end])
			inWord = true
			i += end + 2
		case c == '"':
			end := strings.IndexByte(rest[i+1:], '"')
			if end < 0 {
				t.Fatalf("unclosed double quote in:\n%s", text)
			}
			word.WriteString(expand(rest[i+1 : i+1+end]))
			inWord = true
			i += end + 2
		case c == '\\' && i+1 < len(rest) && rest[i+1] == '\n':
			flush()
			i += 2
		case c == ' ' || c == '\n' || c == '\t':
			flush()
			i++
		case c == '|' || c == ')' || (c == '#' && !inWord):
			break scan
		default:
			word.WriteByte(c)
			inWord = true
			i++
		}
	}
	flush()
	tail := rest[i:]

	for n := 0; n < len(words); n++ {
		switch w := words[n]; {
		case w == "-X" && n+1 < len(words):
			n++
			cmd.method = words[n]
		case w == "-d" && n+1 < len(words):
			n++
			cmd.body = words[n]
		case w == "-H" && n+1 < len(words):
			n++
		case strings.HasPrefix(w, "/api/v1"):
			cmd.url = w
		}
	}
	if cmd.url == "" {
		t.Fatalf("no URL found in:\n%s", text)
	}

	// " | jq -r .data.stage    # in_review"
	if m := regexp.MustCompile(`^\|\s*jq\s+(?:-r\s+)?(?:'([^']*)'|(\S+))`).FindStringSubmatch(tail); m != nil {
		cmd.jq = m[1] + m[2]
		cmd.jq = strings.TrimSuffix(cmd.jq, ")")
	}
	if m := regexp.MustCompile(`#\s*(\S.*)$`).FindStringSubmatch(tail); m != nil && !strings.Contains(m[1], "\n") {
		cmd.shows = strings.TrimSpace(m[1])
	}
	return cmd
}

// TestParseCommandReadsAnExample holds the small shell reader above to the
// forms the reference uses.
func TestParseCommandReadsAnExample(t *testing.T) {
	vars := map[string]string{"BASE": "/api/v1/projects/p", "AUTH": "X-API-Key: k", "RUN": "r-1"}
	cmd := parseCommand(t, `RUN2=$(curl -s -X POST -H "$AUTH" -H "Content-Type: application/json" \
"$BASE/runs/$RUN/end" -d '{"a": "it is #1 | (one)",
"run_id": "'"$RUN"'"}' | jq -r .data.id)`, vars)
	want := shellCommand{
		method: "POST", url: "/api/v1/projects/p/runs/r-1/end",
		body:   "{\"a\": \"it is #1 | (one)\",\n\"run_id\": \"r-1\"}",
		assign: "RUN2", jq: ".data.id",
	}
	cmd.text = ""
	if cmd != want {
		t.Errorf("parsed %+v, want %+v", cmd, want)
	}

	cmd = parseCommand(t, `curl -s -H "$AUTH" "$BASE/tickets/CAT-7" | jq -r .data.stage    # in_review`, vars)
	if cmd.method != "GET" || cmd.url != "/api/v1/projects/p/tickets/CAT-7" || cmd.jq != ".data.stage" || cmd.shows != "in_review" || cmd.body != "" {
		t.Errorf("parsed %+v", cmd)
	}
}

// send issues a parsed command and returns the answer's data.
func (ts *testServer) send(p testProject, cmd shellCommand) (int, map[string]any) {
	ts.t.Helper()
	var body any
	if cmd.body != "" {
		if !json.Valid([]byte(cmd.body)) {
			ts.t.Fatalf("the body of this example is not JSON:\n%s", cmd.text)
		}
		body = json.RawMessage(cmd.body)
	}
	resp := ts.do(cmd.method, cmd.url, p.APIKey, body)
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(resp.Body, &envelope)
	if resp.Status < 200 || resp.Status > 299 {
		ts.t.Fatalf("the server refused an example of the reference with %d: %s\n%s", resp.Status, resp.Body, cmd.text)
	}
	return resp.Status, envelope.Data
}

// TestAgentAPILaneWalkthroughRuns sends every call of "Coordinating a lane",
// in the order the reference gives them, to a project that has the tickets
// the walkthrough names. Each is accepted, each result the reference shows in
// a comment is the one the server gives, the agent-cap warning it quotes is
// the server's, and at the end the lane, its waves, the ticket and its cost
// are where the text says they are. The walkthrough also has to use every
// write of lanes, waves, runs, events and decisions, so that it stays the
// place to learn the order of calls.
func TestAgentAPILaneWalkthroughRuns(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	base := "/api/v1/projects/" + p.Slug

	var project struct {
		Code string `json:"code"`
	}
	ts.do(http.MethodGet, base, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &project)
	// The walkthrough's owner set the project's default agent cap to 2, so
	// the lane its coordinator creates is capped at 2.
	ts.do(http.MethodPatch, base, ts.newOwnerKey(p, "owner"), map[string]any{
		"settings": map[string]any{"default_agent_cap": 2},
	}).expectStatus(t, http.StatusOK)
	// The walkthrough's tickets are CAT-7, CAT-8 and CAT-9.
	titles := map[int]string{7: "Rate-limit the login endpoint", 8: "Rate-limit the password reset", 9: "Expire idle sessions"}
	for i := 1; i <= 9; i++ {
		title := titles[i]
		if title == "" {
			title = fmt.Sprintf("Earlier ticket %d", i)
		}
		ts.do(http.MethodPost, base+"/tickets", p.APIKey, map[string]any{
			"title": title, "description": "A ticket of the lane walkthrough", "status": "ready",
		}).expectStatus(t, http.StatusCreated)
	}
	// The reference writes the project's code as CAT.
	here := func(s string) string { return strings.ReplaceAll(s, "CAT-", project.Code+"-") }
	// The reference writes the project's code as CAT and its slug as catalyst.
	asWritten := func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, project.Code+"-", "CAT-"), "/projects/"+p.Slug+"/", "/projects/catalyst/")
	}

	reference := agentAPIReference(t)
	_, section, found := strings.Cut(reference, "\n## Coordinating a lane\n")
	section, _, ended := strings.Cut(section, "\n## Endpoint reference\n")
	if !found || !ended {
		t.Fatal(`the reference has no "Coordinating a lane" section`)
	}
	// Resuming reads; the walkthrough proper ends before it.
	walkthrough, resuming, split := strings.Cut(section, "\n### Resuming in a fresh session\n")
	if !split {
		t.Fatal(`"Coordinating a lane" has no "Resuming in a fresh session"`)
	}

	doc := apiDocument()
	vars := map[string]string{"BASE": base, "AUTH": "X-API-Key: " + p.APIKey}
	used := map[string]bool{}
	warnings := 0
	run := func(text string) {
		for _, block := range bashBlocks(text) {
			for _, command := range shellCommands(block) {
				cmd := parseCommand(t, here(command), vars)
				path, _, _ := strings.Cut(cmd.url, "?")
				template, op := doc.Find(cmd.method, path)
				if op == nil {
					t.Fatalf("no operation for:\n%s", command)
				}
				// As the reference writes it: no project prefix, every parameter {id}.
				template = pathParam.ReplaceAllString(strings.TrimPrefix(template, "/api/v1/projects/{slug}"), "{id}")
				used[cmd.method+" "+template] = true

				_, data := ts.send(p, cmd)
				if warning, _ := data["warning"].(string); warning != "" {
					warnings++
					if !strings.Contains(section, asWritten(warning)) {
						t.Errorf("the server warned %q and the reference does not show that warning:\n%s", asWritten(warning), command)
					}
				}
				field, direct := strings.CutPrefix(cmd.jq, ".data.")
				direct = direct && regexp.MustCompile(`^[a-z_]+$`).MatchString(field)
				if cmd.assign != "" {
					value, _ := data[field].(string)
					if !direct || value == "" {
						t.Fatalf("%s is set from %q, which the answer does not have:\n%s", cmd.assign, cmd.jq, command)
					}
					vars[cmd.assign] = value
				}
				if cmd.shows != "" {
					if !direct {
						t.Fatalf("the example shows a result (%s) and no jq field to read it from:\n%s", cmd.shows, command)
					}
					if got := fmt.Sprint(data[field]); got != cmd.shows {
						t.Errorf("the reference shows %s = %s and the server answers %s:\n%s", cmd.jq, cmd.shows, got, command)
					}
				}
			}
		}
	}
	// Steps 1 to 6, then the briefing a fresh session would get at that
	// point, which the reference shows under "Resuming", then the rest.
	before, after, split := strings.Cut(walkthrough, "\n### 7. ")
	if !split {
		t.Fatal("the walkthrough has no step 7")
	}
	run(before)
	_, shown, fenced := strings.Cut(resuming, "```\n## Lanes")
	shown, _, closed := strings.Cut(shown, "```")
	if !fenced || !closed {
		t.Fatal(`"Resuming in a fresh session" does not show the Lanes section of the briefing`)
	}
	var briefing struct {
		Content string `json:"content"`
	}
	ts.do(http.MethodGet, base+"/ignite?agent=coord-1", p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &briefing)
	_, lanes, found := strings.Cut(briefing.Content, "## Lanes")
	lanes, _, _ = strings.Cut(lanes, "\n## ")
	// Minutes pass in the reference's example and not in the test.
	minutes := regexp.MustCompile(`\d+ min`)
	// A run's id is its own in every run of the walkthrough.
	plain := func(s string) string {
		return strings.TrimSpace(runID.ReplaceAllString(minutes.ReplaceAllString(s, "N min"), "run ID"))
	}
	if got := plain(asWritten(lanes)); !found || got != plain(shown) {
		t.Errorf("after step 6 the briefing's Lanes section is:\n%s\nand the reference shows:\n%s", got, plain(shown))
	}
	run(after)

	if warnings != 1 {
		t.Errorf("%d runs of the walkthrough came back with a warning, want the one that goes over the agent cap", warnings)
	}
	for _, operation := range []string{
		"POST /lanes", "POST /lanes/{id}/waves", "PUT /waves/{id}/tickets",
		"POST /lanes/{id}/transition", "POST /waves/{id}/transition",
		"POST /runs", "PATCH /runs/{id}", "POST /runs/{id}/end",
		"POST /tickets/{id}/events", "GET /tickets/{id}",
		"POST /waves/{id}/deploys", "POST /deploys/{id}/finish",
		"POST /lanes/{id}/next", "POST /lanes/{id}/heartbeat", "POST /lanes/{id}/log",
		"POST /decisions", "POST /decisions/{id}/answer",
		"GET /lanes/{id}", "GET /lanes/{id}/log", "GET /runs",
	} {
		if !used[operation] {
			t.Errorf("the walkthrough never calls %s", operation)
		}
	}

	// Where the walkthrough leaves things.
	var lane laneView
	ts.do(http.MethodGet, base+"/lanes/"+here("CAT-L1"), p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &lane)
	if lane.Status != "closed" || len(lane.Waves) != 2 || lane.Waves[0].Status != "closed" || lane.Waves[1].Status != "cancelled" {
		t.Errorf("the lane ends as %s with waves %+v, want closed with a closed and a cancelled wave", lane.Status, lane.Waves)
	}
	if lane.Waves[0].order() != here("CAT-7,CAT-8") || lane.Next == "" {
		t.Errorf("wave 1 holds %s and next is %q", lane.Waves[0].order(), lane.Next)
	}
	var ticket struct {
		Status string `json:"status"`
		Stage  string `json:"stage"`
		Cost   struct {
			Dollars float64 `json:"dollars"`
			Runs    struct {
				Count int `json:"count"`
			} `json:"runs"`
		} `json:"cost"`
	}
	ts.do(http.MethodGet, base+"/tickets/"+here("CAT-7"), p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &ticket)
	if ticket.Status != "done" || ticket.Stage != "deployed" {
		t.Errorf("CAT-7 ends %s at stage %q, want done and deployed", ticket.Status, ticket.Stage)
	}
	// The implementer's 1.42 and the reviewer's 0.35, from the two ended runs.
	if ticket.Cost.Runs.Count != 2 || ticket.Cost.Dollars < 1.769 || ticket.Cost.Dollars > 1.771 {
		t.Errorf("CAT-7 cost = %+v, want two runs and 1.77 dollars", ticket.Cost)
	}
	var running struct {
		Items []json.RawMessage `json:"items"`
	}
	ts.do(http.MethodGet, base+"/runs?status=running&lane="+here("CAT-L1"), p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &running)
	if len(running.Items) != 0 {
		t.Errorf("the walkthrough leaves %d runs running in the lane", len(running.Items))
	}

	// The reads a fresh session makes are all served.
	run(resuming)
	if !used["GET /ignite"] || !used["GET /lanes"] || !used["GET /decisions"] {
		t.Errorf("resuming does not read ignite, the lanes and the open decisions: %v", used)
	}
}

var (
	jqDataField = regexp.MustCompile(`\.data\.([a-z_]+)(\[\])?`)
	jqDataPick  = regexp.MustCompile(`\.data \| \{([a-z_, ]+)\}`)
)

// TestAgentAPIExamplesReadFieldsTheAnswersHave: where a curl example of the
// reference pipes the answer through jq, the fields the filter reads from
// data are fields of that operation's response in the OpenAPI document, and
// one it iterates over is a list. An example that reads data.items from an
// endpoint that answers data.results prints nothing and reports no error,
// which is how the search example was wrong.
func TestAgentAPIExamplesReadFieldsTheAnswersHave(t *testing.T) {
	doc := apiDocument()
	reference := agentAPIReference(t)
	vars := map[string]string{
		"BASE": "/api/v1/projects/p", "HADRON_API_URL": "", "AUTH": "k",
		"RUN": "r", "RUN2": "r", "REVIEW": "r", "DEPLOY": "d",
		"ITEM": "i", "ITEM2": "i", "OWNER_AUTH": "o",
	}
	checked := 0
	for _, block := range bashBlocks(reference) {
		for _, command := range shellCommands(block) {
			_, pipe, piped := strings.Cut(command, "| jq")
			if !piped {
				continue
			}
			cmd := parseCommand(t, command, vars)
			path, _, _ := strings.Cut(cmd.url, "?")
			_, op := doc.Find(cmd.method, path)
			if op == nil {
				continue // reported by TestAgentAPIReferenceMatchesTheDocument
			}
			data := responseData(t, doc, op)
			if data == nil {
				t.Errorf("no response schema with data for:\n%s", command)
				continue
			}
			for _, m := range jqDataField.FindAllStringSubmatch(pipe, -1) {
				checked++
				property, ok := data.Properties[m[1]]
				if !ok {
					t.Errorf("the example reads data.%s, which the answer does not have (it has %s):\n%s", m[1], propertyNames(data), command)
					continue
				}
				if resolved, _ := doc.Resolve(property); m[2] != "" && (resolved == nil || resolved.Type != "array") {
					t.Errorf("the example iterates over data.%s, which is not a list:\n%s", m[1], command)
				}
			}
			for _, m := range jqDataPick.FindAllStringSubmatch(pipe, -1) {
				for _, name := range strings.Split(m[1], ",") {
					checked++
					if _, ok := data.Properties[strings.TrimSpace(name)]; !ok {
						t.Errorf("the example reads data.%s, which the answer does not have:\n%s", strings.TrimSpace(name), command)
					}
				}
			}
		}
	}
	if checked < 20 {
		t.Errorf("checked %d fields; the examples were not read as expected", checked)
	}
}

// TestAgentAPISearchExampleFindsTheTicket runs the reference's search example
// against the server: the list its jq filter reads holds the ticket, with the
// fields the filter prints.
func TestAgentAPISearchExampleFindsTheTicket(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	base := "/api/v1/projects/" + p.Slug
	ts.do(http.MethodPost, base+"/tickets", p.APIKey, map[string]any{
		"title": "Fix login redirect loop", "description": "The login page redirects to itself",
	}).expectStatus(t, http.StatusCreated)

	var example string
	for _, block := range bashBlocks(agentAPIReference(t)) {
		for _, command := range shellCommands(block) {
			if strings.Contains(command, "/tickets/search") {
				example = command
			}
		}
	}
	if example == "" {
		t.Fatal("the reference has no search example")
	}
	cmd := parseCommand(t, example, map[string]string{"BASE": base, "AUTH": "k"})
	_, data := ts.send(p, cmd)

	// jq '.data.results[] | {display_id, title, status, score}'
	m := regexp.MustCompile(`^\.data\.([a-z_]+)\[\] \| \{([a-z_, ]+)\}$`).FindStringSubmatch(cmd.jq)
	if m == nil {
		t.Fatalf("the search example's jq filter is %q, want .data.<list>[] | {fields}", cmd.jq)
	}
	list, _ := data[m[1]].([]any)
	if len(list) == 0 {
		t.Fatalf("data.%s holds nothing for %s; the answer has %v", m[1], cmd.url, keysOf(data))
	}
	first, _ := list[0].(map[string]any)
	for _, name := range strings.Split(m[2], ",") {
		if _, ok := first[strings.TrimSpace(name)]; !ok {
			t.Errorf("a search result has no %s: %v", strings.TrimSpace(name), keysOf(first))
		}
	}
	if first["title"] != "Fix login redirect loop" {
		t.Errorf("the first result is %v", first["title"])
	}
}

func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// responseData returns the schema of data in an operation's JSON success
// response, resolved, or nil when it has none.
func responseData(t *testing.T, doc *openapi.Document, op *openapi.OperationObject) *openapi.Schema {
	t.Helper()
	for _, status := range []string{"200", "201"} {
		response := op.Responses[status]
		if response == nil || response.Content["application/json"] == nil {
			continue
		}
		envelope, ok := doc.Resolve(response.Content["application/json"].Schema)
		if !ok || envelope.Properties["data"] == nil {
			continue
		}
		if data, ok := doc.Resolve(envelope.Properties["data"]); ok {
			return data
		}
	}
	return nil
}

func propertyNames(s *openapi.Schema) string {
	names := make([]string, 0, len(s.Properties))
	for name := range s.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}
