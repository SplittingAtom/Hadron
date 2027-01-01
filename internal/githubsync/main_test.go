package githubsync

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/keys"
)

// testPool backs the integration tests of this package. It stays nil when
// HADRON_TEST_DATABASE_URL is unset, and those tests then skip.
var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	dsn := os.Getenv("HADRON_TEST_DATABASE_URL")
	if dsn == "" {
		os.Exit(m.Run())
	}
	// database.Migrate finds the migrations from the repository's root.
	if err := os.Chdir("../.."); err != nil {
		fmt.Fprintf(os.Stderr, "chdir to repo root: %v\n", err)
		os.Exit(1)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	os.Setenv("DATABASE_URL", dsn)
	ctx := context.Background()
	pool, err := database.Connect(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect to test database: %v\n", err)
		os.Exit(1)
	}
	if err := database.Migrate(ctx, pool, "up"); err != nil {
		fmt.Fprintf(os.Stderr, "migrate test database: %v\n", err)
		os.Exit(1)
	}
	testPool = pool
	code := m.Run()
	pool.Close()
	os.Exit(code)
}

// testToken is the GitHub token of the tests. It is unlike any other text a
// run prints, so that finding it in the output means the token leaked.
const testToken = "github_pat_T0KEN5ecretValue_never_print_me_0123456789"

// --- The stand-in for GitHub ---------------------------------------------------------------

// fakeGitHub answers the four reads the sync makes, for one repository,
// acme/widgets, from what a test put in it.
type fakeGitHub struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	pulls    []*pullRequest
	runs     map[string][]workflowRun   // by head commit
	statuses map[string]*combinedStatus // by head commit
	history  map[int][]issueEvent       // by pull request
	requests []string

	// remaining is what X-RateLimit-Remaining says; each request takes one.
	remaining int
	// limitAfter, when positive, makes every request after that many
	// answer as rate limited, in the manner of limitStyle.
	limitAfter int
	limitStyle string // "primary" (403, remaining 0) or "secondary" (429, Retry-After)
	// fail, when set, answers every request with this status and a body
	// that echoes the token, as a careless server might.
	fail int
	// failRuns answers 500 for the workflow runs of these commits.
	failRuns map[string]bool
	// garbage answers 200 with a body that is not JSON.
	garbage bool
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	gh := &fakeGitHub{t: t, runs: map[string][]workflowRun{}, statuses: map[string]*combinedStatus{},
		history: map[int][]issueEvent{}, remaining: 5000, limitStyle: "primary"}
	gh.srv = httptest.NewServer(http.HandlerFunc(gh.serve))
	t.Cleanup(gh.srv.Close)
	return gh
}

var (
	pullsPath   = regexp.MustCompile(`^/repos/acme/widgets/pulls$`)
	runsPath    = regexp.MustCompile(`^/repos/acme/widgets/actions/runs$`)
	statusPath  = regexp.MustCompile(`^/repos/acme/widgets/commits/([0-9a-f]+)/status$`)
	historyPath = regexp.MustCompile(`^/repos/acme/widgets/issues/([0-9]+)/events$`)
)

func (gh *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	gh.requests = append(gh.requests, r.Method+" "+r.URL.Path)
	answer := func(status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	if r.Method != http.MethodGet {
		gh.t.Errorf("the sync sent %s %s: it only reads", r.Method, r.URL.Path)
	}
	if strings.Contains(r.URL.String(), testToken) {
		gh.t.Errorf("the token is in a URL: %s", r.URL)
	}
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		answer(http.StatusUnauthorized, map[string]string{"message": "Bad credentials"})
		return
	}
	if gh.fail != 0 {
		answer(gh.fail, map[string]string{"message": "it broke while handling Bearer " + testToken})
		return
	}
	if gh.limitAfter > 0 && len(gh.requests) > gh.limitAfter {
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(20*time.Minute).Unix(), 10))
		if gh.limitStyle == "secondary" {
			w.Header().Set("Retry-After", "60")
			answer(http.StatusTooManyRequests, map[string]string{"message": "You have exceeded a secondary rate limit."})
			return
		}
		w.Header().Set("X-RateLimit-Remaining", "0")
		answer(http.StatusForbidden, map[string]string{"message": "API rate limit exceeded for user."})
		return
	}
	gh.remaining--
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(gh.remaining))
	w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(20*time.Minute).Unix(), 10))
	if gh.garbage {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "<html>not json "+testToken+"</html>")
		return
	}

	q := r.URL.Query()
	switch {
	case pullsPath.MatchString(r.URL.Path):
		var list []*pullRequest
		for _, pr := range gh.pulls {
			if pr.State == q.Get("state") {
				list = append(list, pr)
			}
		}
		if q.Get("sort") != "updated" || q.Get("direction") != "desc" {
			gh.t.Errorf("pull requests asked for without sort=updated&direction=desc: %s", r.URL.RawQuery)
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].UpdatedAt.After(list[j].UpdatedAt) })
		size, _ := strconv.Atoi(q.Get("per_page"))
		page, _ := strconv.Atoi(q.Get("page"))
		from := (page - 1) * size
		if from > len(list) {
			from = len(list)
		}
		to := from + size
		if to > len(list) {
			to = len(list)
		}
		if list = list[from:to]; list == nil {
			list = []*pullRequest{}
		}
		answer(http.StatusOK, list)
	case runsPath.MatchString(r.URL.Path):
		if gh.failRuns[q.Get("head_sha")] {
			answer(http.StatusInternalServerError, map[string]string{"message": "no runs for " + q.Get("head_sha")})
			return
		}
		runs := gh.runs[q.Get("head_sha")]
		answer(http.StatusOK, map[string]any{"total_count": len(runs), "workflow_runs": append([]workflowRun{}, runs...)})
	case statusPath.MatchString(r.URL.Path):
		status := gh.statuses[statusPath.FindStringSubmatch(r.URL.Path)[1]]
		if status == nil {
			status = &combinedStatus{State: "pending"}
		}
		answer(http.StatusOK, status)
	case historyPath.MatchString(r.URL.Path):
		number, _ := strconv.Atoi(historyPath.FindStringSubmatch(r.URL.Path)[1])
		answer(http.StatusOK, append([]issueEvent{}, gh.history[number]...))
	default:
		answer(http.StatusNotFound, map[string]string{"message": "Not Found"})
	}
}

// requestCount is how many requests GitHub has had; reset starts the count
// again.
func (gh *fakeGitHub) requestCount() int {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	return len(gh.requests)
}

func (gh *fakeGitHub) reset() {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	gh.requests = nil
}

// sha is a forty-character commit id that starts with the given text.
func sha(start string) string {
	return start + strings.Repeat("0", 40-len(start))
}

var prNumbers atomic.Int64

// open adds an open pull request created age ago and returns it; the test
// changes it in place under the returned pointer (through update).
func (gh *fakeGitHub) open(title, branch, body string, age time.Duration) *pullRequest {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	number := int(prNumbers.Add(1)) + 40
	pr := &pullRequest{Number: number, State: "open", Title: title, Body: body,
		HTMLURL:   fmt.Sprintf("https://github.example.com/acme/widgets/pull/%d", number),
		CreatedAt: time.Now().Add(-age).UTC().Truncate(time.Second), UpdatedAt: time.Now().Add(-age).UTC().Truncate(time.Second)}
	pr.Head.Ref = branch
	pr.Head.SHA = sha(fmt.Sprintf("a%07d", number))
	gh.pulls = append(gh.pulls, pr)
	return pr
}

// update changes GitHub's state under its lock.
func (gh *fakeGitHub) update(change func()) {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	change()
}

// ci sets the one workflow run on a commit: its status and conclusion, begun
// started ago and lasting took.
func (gh *fakeGitHub) ci(commit, status, conclusion string, started, took time.Duration) {
	gh.update(func() {
		begin := time.Now().Add(-started).UTC().Truncate(time.Second)
		gh.runs[commit] = []workflowRun{{WorkflowID: 1, RunNumber: len(gh.runs[commit]) + 1, Status: status, Conclusion: conclusion,
			HeadSHA: commit, RunStartedAt: begin, CreatedAt: begin, UpdatedAt: begin.Add(took)}}
	})
}

// merge marks a pull request merged, ago, as the given commit.
func (gh *fakeGitHub) merge(pr *pullRequest, commit string, ago time.Duration) {
	gh.update(func() {
		at := time.Now().Add(-ago).UTC().Truncate(time.Second)
		pr.State, pr.MergedAt, pr.MergeCommitSHA, pr.UpdatedAt = "closed", &at, commit, at
	})
}

// queueEvent adds an entry to a pull request's history.
func (gh *fakeGitHub) queueEvent(pr *pullRequest, event string, ago time.Duration) {
	gh.update(func() {
		at := time.Now().Add(-ago).UTC().Truncate(time.Second)
		gh.history[pr.Number] = append(gh.history[pr.Number], issueEvent{Event: event, CreatedAt: at})
		if at.After(pr.UpdatedAt) {
			pr.UpdatedAt = at
		}
	})
}

// --- Hadron: the real router and the real database -------------------------------------------

// fixture is one project with github_sync on, whose repository is the
// stand-in's acme/widgets, and the API a coordinator posts to.
type fixture struct {
	t      *testing.T
	gh     *fakeGitHub
	api    *httptest.Server
	slug   string
	code   string
	key    string // the project's agent key: the coordinator's
	owner  string
	tokens map[string]string
}

var fixtureSeq atomic.Int64

func uniqueCode() string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	raw := make([]byte, 7)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	code := []byte("G")
	for _, b := range raw {
		code = append(code, alphabet[int(b)%len(alphabet)])
	}
	return string(code)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping integration test")
	}
	f := &fixture{t: t, gh: newFakeGitHub(t), code: uniqueCode()}
	f.api = httptest.NewServer(api.BuildRouter(testPool, nil))
	t.Cleanup(f.api.Close)
	f.slug = fmt.Sprintf("ghsync-%d-%d", os.Getpid(), fixtureSeq.Add(1))

	var created struct {
		APIKey string `json:"api_key"`
	}
	f.call(http.MethodPost, "/api/v1/projects", "", map[string]any{
		"name": "Sync " + f.slug, "slug": f.slug, "code": f.code, "repository": "https://github.example.com/acme/widgets.git",
	}, http.StatusCreated, &created)
	f.key = created.APIKey

	var out, errOut bytes.Buffer
	if err := keys.Run(context.Background(), []string{"create", "--project", f.slug, "--name", "owner", "--role", "owner"}, &out, &errOut, database.Connect); err != nil {
		t.Fatalf("hadron keys create: %v", err)
	}
	f.owner = strings.TrimSpace(out.String())
	f.setting("github_sync", true)
	// A project left syncing would be read by every later run of the
	// command that names no project.
	t.Cleanup(func() { f.setting("github_sync", false) })
	return f
}

// call sends one request to the API and decodes the data of its answer. With
// no key it goes as the web UI does.
func (f *fixture) call(method, path, key string, body any, want int, into any) {
	f.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, _ := json.Marshal(body)
		reader = bytes.NewReader(encoded)
	}
	req, _ := http.NewRequest(method, f.api.URL+path, reader)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("X-API-Key", key)
	} else {
		req.Header.Set("Origin", f.api.URL)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if want != 0 && resp.StatusCode != want {
		f.t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, want, raw)
	}
	if into != nil {
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			f.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
		if err := json.Unmarshal(envelope.Data, into); err != nil {
			f.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
	}
}

func (f *fixture) base() string { return "/api/v1/projects/" + f.slug }

// setting sets one of the project's settings with the owner key.
func (f *fixture) setting(name string, value any) {
	f.t.Helper()
	f.call(http.MethodPatch, f.base(), f.owner, map[string]any{"settings": map[string]any{name: value}}, http.StatusOK, nil)
}

// ticket creates a ticket and returns its display id.
func (f *fixture) ticket(title string) string {
	f.t.Helper()
	var out struct {
		DisplayID string `json:"display_id"`
	}
	f.call(http.MethodPost, f.base()+"/tickets", f.key, map[string]any{"title": title, "description": "for the GitHub sync"}, http.StatusCreated, &out)
	return out.DisplayID
}

type storedEvent struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Source string         `json:"source"`
	Data   map[string]any `json:"data"`
	At     time.Time      `json:"occurred_at"`
}

// events returns a ticket's events of one type, oldest first; of every type
// when the type is empty.
func (f *fixture) events(ticket, eventType string) []storedEvent {
	f.t.Helper()
	var page struct {
		Items []storedEvent `json:"items"`
	}
	path := f.base() + "/tickets/" + ticket + "/events?per_page=100"
	if eventType != "" {
		path += "&type=" + eventType
	}
	f.call(http.MethodGet, path, f.key, nil, http.StatusOK, &page)
	return page.Items
}

// counts is how many events of each type a ticket has, as "ci=1 merged=1".
func (f *fixture) counts(ticket string) string {
	f.t.Helper()
	n := map[string]int{}
	for _, e := range f.events(ticket, "") {
		n[e.Type]++
	}
	var parts []string
	for _, eventType := range []string{"pr_opened", "ci", "merge_queued", "merge_dropped", "merged"} {
		if n[eventType] > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", eventType, n[eventType]))
		}
	}
	return strings.Join(parts, " ")
}

// post reports an event as a coordinator does, with the project's agent key,
// and returns the HTTP status: 201 for a new event, 200 for one the ticket
// already had.
func (f *fixture) post(ticket, eventType string, data map[string]any) int {
	f.t.Helper()
	encoded, _ := json.Marshal(map[string]any{"type": eventType, "data": data})
	req, _ := http.NewRequest(http.MethodPost, f.api.URL+f.base()+"/tickets/"+ticket+"/events", bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", f.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatalf("post %s: %v", eventType, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(resp.Body)
		f.t.Fatalf("post %s on %s = %d: %s", eventType, ticket, resp.StatusCode, raw)
	}
	return resp.StatusCode
}

type ticketView struct {
	Status            string `json:"status"`
	ClosedBy          string `json:"closed_by"`
	CommitSHA         string `json:"commit_sha"`
	Branch            string `json:"branch"`
	PullRequestURL    string `json:"pull_request_url"`
	CompletionSummary string `json:"completion_summary"`
}

func (f *fixture) read(ticket string) ticketView {
	f.t.Helper()
	var out ticketView
	f.call(http.MethodGet, f.base()+"/tickets/"+ticket, f.key, nil, http.StatusOK, &out)
	return out
}

type logLine struct {
	EventType string         `json:"event_type"`
	Message   string         `json:"message"`
	Metadata  map[string]any `json:"metadata"`
}

// notes returns the log entries the sync wrote on a ticket.
func (f *fixture) notes(ticket string) []logLine {
	f.t.Helper()
	var page struct {
		Items []logLine `json:"items"`
	}
	f.call(http.MethodGet, f.base()+"/tickets/"+ticket+"/log?per_page=100", f.key, nil, http.StatusOK, &page)
	var notes []logLine
	for _, line := range page.Items {
		if line.EventType == NoteEventType {
			notes = append(notes, line)
		}
	}
	return notes
}

// sync runs the command as the CronJob does, for this fixture's project, and
// returns its exit code and everything it printed. env overrides the
// environment; args are added to the command line.
func (f *fixture) sync(env map[string]string, args ...string) (code int, output string) {
	f.t.Helper()
	getenv := func(name string) string {
		if value, set := env[name]; set {
			return value
		}
		switch name {
		case TokenEnv:
			return testToken
		case APIURLEnv:
			return f.gh.srv.URL
		}
		return ""
	}
	var out bytes.Buffer
	code = Main(context.Background(), append([]string{"--project", f.slug}, args...), &out, &out, getenv, database.Connect)
	return code, out.String()
}

// mustSync is sync for a run that must succeed.
func (f *fixture) mustSync() string {
	f.t.Helper()
	code, output := f.sync(nil)
	if code != 0 {
		f.t.Fatalf("github-sync exited %d:\n%s", code, output)
	}
	return output
}

// databaseConnect opens the test database, as the command does.
var databaseConnect = database.Connect
