package githubsync

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

func TestMentions(t *testing.T) {
	type mentions = []Mention
	full := func(keys ...string) mentions {
		var out mentions
		for _, key := range keys {
			out = append(out, Mention{Key: key})
		}
		return out
	}
	part := func(keys ...string) mentions {
		var out mentions
		for _, key := range keys {
			out = append(out, Mention{Key: key, Partial: true})
		}
		return out
	}
	cases := []struct {
		name                string
		title, body, branch string
		want                mentions
	}{
		{"the key in the title", "HDN-12: fix the login", "", "fix-login", full("HDN-12")},
		{"in brackets, in lower case", "fix the login (hdn-12)", "", "", full("HDN-12")},
		{"in the branch", "Fix the login", "", "hdn-12-fix-login", full("HDN-12")},
		{"in a branch with a folder", "Fix", "", "feat/HDN-12_login", full("HDN-12")},
		{"in the body", "Fix", "Some words.\n\nCloses HDN-12.", "patch-1", full("HDN-12")},
		{"named three times is one mention", "HDN-12 fix", "For HDN-12", "hdn-12", full("HDN-12")},
		{"leading zeros", "HDN-012 fix", "", "", full("HDN-12")},
		{"several tickets, in order of appearance", "HDN-3 and HDN-1", "Fixes HDN-2", "hdn-7-x", full("HDN-3", "HDN-1", "HDN-7", "HDN-2")},
		{"the body only mentions another ticket", "HDN-12: fix the login", "HDN-98 made the session UTC, so (HDN-7) is safe.", "hdn-12-login", mentions{{Key: "HDN-12"}, {Key: "HDN-98", Partial: true}, {Key: "HDN-7", Partial: true}}},
		{"the body mentions the pull request's own ticket", "Fix the login (HDN-12)", "HDN-12 asked for this.", "", full("HDN-12")},
		{"only the body, no closing word", "Fix", "This is HDN-12.", "patch-1", part("HDN-12")},
		{"closing words", "x", "close HDN-1, closed HDN-2\nfix: HDN-3\nFixed HDN-4. Resolves #HDN-5, resolved HDN-6; resolve HDN-7", "", full("HDN-1", "HDN-2", "HDN-3", "HDN-4", "HDN-5", "HDN-6", "HDN-7")},
		{"a closing word covers a list", "x", "Closes HDN-1, HDN-2 and HDN-3; mentions HDN-4", "", mentions{{Key: "HDN-1"}, {Key: "HDN-2"}, {Key: "HDN-3"}, {Key: "HDN-4", Partial: true}}},
		{"code in the body is not read", "HDN-12: bulk close", "- `hadron close HDN-1 HDN-2 --pr 12` closes several.\n```\nfixes HDN-3\n```\nCloses HDN-4.", "", full("HDN-12", "HDN-4")},
		{"a word that ends like a closing word", "x", "prefix HDN-1, enclosed HDN-2", "", part("HDN-1", "HDN-2")},
		{"no key", "Fix the login", "nothing here", "main", nil},
		{"another project's key", "CAT-12: fix", "KOBE-7", "ws-3", nil},
		{"a longer code that ends with ours", "XHDN-12 fix", "", "", nil},
		{"a key that runs on", "HDN-12a and HDN-12_3", "", "", full("HDN-12")},
		{"zero is no ticket", "HDN-0 HDN-000", "", "", nil},
		{"the code without a number", "HDN- fix, HDN fix", "", "hdn", nil},

		{"part of", "Add the table (part of HDN-12)", "", "", part("HDN-12")},
		{"refs with a colon", "Add the table", "Refs: HDN-12", "", part("HDN-12")},
		{"ref and references", "x", "ref HDN-1\nReferences HDN-2", "", part("HDN-1", "HDN-2")},
		{"related to, relates to", "x", "Related to HDN-1. Relates to HDN-2.", "", part("HDN-1", "HDN-2")},
		{"see and see also", "x", "See HDN-1; see also HDN-2", "", part("HDN-1", "HDN-2")},
		{"towards", "Towards HDN-5: the schema", "toward HDN-6", "", part("HDN-5", "HDN-6")},
		{"follow-up", "x", "Follow-up to HDN-1, followup for HDN-2, follow up on HDN-3", "", part("HDN-1", "HDN-2", "HDN-3")},
		{"prepares", "x", "Prepares HDN-1. Prepares for HDN-2. Preparation for HDN-3.", "", part("HDN-1", "HDN-2", "HDN-3")},
		{"partially with words between", "Partially fixes HDN-12", "partial work for HDN-13\npartly HDN-14", "", part("HDN-12", "HDN-13", "HDN-14")},
		{"too many words after partial", "A partial rewrite of the whole thing for HDN-12", "", "", full("HDN-12")},
		{"a list after the word", "x", "Refs HDN-1, HDN-2 and HDN-3", "", part("HDN-1", "HDN-2", "HDN-3")},
		{"a list with & and /", "x", "Part of HDN-1 & HDN-2/HDN-3, and HDN-4", "", part("HDN-1", "HDN-2", "HDN-3", "HDN-4")},
		{"the list ends at other words", "x", "Part of HDN-1 and closes HDN-2", "", mentions{{Key: "HDN-1", Partial: true}, {Key: "HDN-2"}}},
		{"whole and partial in one sentence", "x", "Closes HDN-1, part of HDN-2", "", mentions{{Key: "HDN-1"}, {Key: "HDN-2", Partial: true}}},
		{"the word must come directly before", "This is part of the work. HDN-12 is done.", "", "", full("HDN-12")},
		{"the word on the line above does not count", "x", "Part of\ncloses HDN-12", "", full("HDN-12")},
		{"a word that only ends like one", "Oversee HDN-1, prefs HDN-2", "", "", full("HDN-1", "HDN-2")},
		{"partial in the body wins over the branch", "Step one", "Part of HDN-12", "hdn-12-step-one", part("HDN-12")},
		{"partial in the body wins over the title", "HDN-12: step one", "This is part of HDN-12.", "", part("HDN-12")},
		{"a branch has no partial words", "x", "", "refs-hdn-12", full("HDN-12")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Mentions("HDN", c.title, c.body, c.branch)
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Errorf("Mentions(%q, %q, %q) = %v, want %v", c.title, c.body, c.branch, got, c.want)
			}
		})
	}

	// Ten tickets named in full are ten; eleven are a list, and none is
	// named in full.
	var keys []string
	for i := 1; i <= MaxTicketsPerPullRequest; i++ {
		keys = append(keys, fmt.Sprintf("HDN-%d", i))
	}
	if got := Mentions("HDN", "Release", "Closes: "+strings.Join(keys, ", "), ""); fmt.Sprint(got) != fmt.Sprint(full(keys...)) {
		t.Errorf("ten tickets: %v", got)
	}
	keys = append(keys, "HDN-11")
	if got := Mentions("HDN", "Release", "Closes: "+strings.Join(keys, ", "), ""); fmt.Sprint(got) != fmt.Sprint(part(keys...)) {
		t.Errorf("eleven tickets: %v", got)
	}
	if got := Mentions("", "HDN-1", "", ""); got != nil {
		t.Errorf("a project without a code: %v", got)
	}
}

func TestCIOutcome(t *testing.T) {
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	run := func(workflow int64, number int, status, conclusion string, startMin, endMin int) workflowRun {
		return workflowRun{WorkflowID: workflow, RunNumber: number, Status: status, Conclusion: conclusion,
			RunStartedAt: at.Add(time.Duration(startMin) * time.Minute), UpdatedAt: at.Add(time.Duration(endMin) * time.Minute)}
	}
	status := func(state string, count int) *combinedStatus {
		s := &combinedStatus{State: state, TotalCount: count}
		for range count {
			s.Statuses = append(s.Statuses, struct {
				CreatedAt time.Time `json:"created_at"`
				UpdatedAt time.Time `json:"updated_at"`
			}{at.Add(-2 * time.Minute), at.Add(20 * time.Minute)})
		}
		return s
	}
	cases := []struct {
		name    string
		runs    []workflowRun
		status  *combinedStatus
		result  models.CIResult
		pending bool
		minutes float64
	}{
		{"nothing ran", nil, status("pending", 0), "", false, 0},
		{"no status at all", nil, nil, "", false, 0},
		{"one success", []workflowRun{run(1, 1, "completed", "success", 0, 7)}, nil, "pass", false, 7},
		{"one failure", []workflowRun{run(1, 1, "completed", "failure", 0, 3)}, nil, "fail", false, 3},
		{"timed out", []workflowRun{run(1, 1, "completed", "timed_out", 0, 60)}, nil, "fail", false, 60},
		{"could not start", []workflowRun{run(1, 1, "completed", "startup_failure", 0, 1)}, nil, "fail", false, 1},
		{"two workflows, the span of both", []workflowRun{run(1, 1, "completed", "success", 0, 4), run(2, 1, "completed", "success", 1, 12)}, nil, "pass", false, 12},
		{"one of two failed", []workflowRun{run(1, 1, "completed", "success", 0, 4), run(2, 1, "completed", "failure", 0, 6)}, nil, "fail", false, 6},
		{"still running", []workflowRun{run(1, 1, "in_progress", "", 0, 1)}, nil, "", true, 0},
		{"queued", []workflowRun{run(1, 1, "queued", "", 0, 0)}, nil, "", true, 0},
		{"failed while another runs: not yet", []workflowRun{run(1, 1, "completed", "failure", 0, 2), run(2, 1, "in_progress", "", 0, 2)}, nil, "", true, 0},
		{"waiting for approval", []workflowRun{run(1, 1, "completed", "action_required", 0, 0)}, nil, "", true, 0},
		{"a re-run replaces the run", []workflowRun{run(1, 1, "completed", "failure", 0, 5), run(1, 2, "completed", "success", 10, 16)}, nil, "pass", false, 6},
		{"a re-run still going", []workflowRun{run(1, 2, "in_progress", "", 10, 11), run(1, 1, "completed", "failure", 0, 5)}, nil, "", true, 0},
		{"cancelled says nothing", []workflowRun{run(1, 1, "completed", "cancelled", 0, 1)}, nil, "", false, 0},
		{"skipped and neutral say nothing", []workflowRun{run(1, 1, "completed", "skipped", 0, 0), run(2, 1, "completed", "neutral", 0, 0)}, nil, "", false, 0},
		{"cancelled beside a success", []workflowRun{run(1, 1, "completed", "cancelled", 0, 1), run(2, 1, "completed", "success", 0, 5)}, nil, "pass", false, 5},
		{"a status of success", nil, status("success", 2), "pass", false, 22},
		{"a status of failure", nil, status("failure", 1), "fail", false, 22},
		{"a status pending", nil, status("pending", 1), "", true, 0},
		{"runs passed, a status failed", []workflowRun{run(1, 1, "completed", "success", 0, 7)}, status("failure", 1), "fail", false, 22},
		{"runs passed, a status pending", []workflowRun{run(1, 1, "completed", "success", 0, 7)}, status("pending", 1), "", true, 0},
		{"runs failed, a status passed", []workflowRun{run(1, 1, "completed", "failure", 0, 7)}, status("success", 1), "fail", false, 22},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := outcome(c.runs, c.status)
			if got.Result != c.result || got.Pending != c.pending {
				t.Errorf("result %q pending %v, want %q %v", got.Result, got.Pending, c.result, c.pending)
			}
			if c.result != "" && got.minutes() != c.minutes {
				t.Errorf("minutes = %v, want %v", got.minutes(), c.minutes)
			}
		})
	}
	// A run with no start time counts from when it was created.
	noStart := workflowRun{WorkflowID: 1, RunNumber: 1, Status: "completed", Conclusion: "success", CreatedAt: at, UpdatedAt: at.Add(90 * time.Second)}
	if got := outcome([]workflowRun{noStart}, nil).minutes(); got != 1.5 {
		t.Errorf("minutes from created_at = %v, want 1.5", got)
	}
}

func TestParseRepository(t *testing.T) {
	for _, repository := range []string{
		"acme/widgets", " acme/widgets ", "acme/widgets.git", "https://github.com/acme/widgets", "https://github.com/acme/widgets/",
		"https://github.com/acme/widgets.git", "http://github.example.com/acme/widgets", "git@github.com:acme/widgets.git",
		"ssh://git@github.example.com/acme/widgets.git",
	} {
		owner, repo, err := ParseRepository(repository)
		if err != nil || owner != "acme" || repo != "widgets" {
			t.Errorf("ParseRepository(%q) = %q, %q, %v", repository, owner, repo, err)
		}
	}
	for _, repository := range []string{
		"", "widgets", "acme/", "/widgets", "acme/widgets/extra", "https://github.com/acme", "https://github.com",
		"https://github.com/acme/widgets/pull/4", "the widgets repo", "acme/widgets?tab=readme", "user@host",
	} {
		if _, _, err := ParseRepository(repository); err == nil {
			t.Errorf("ParseRepository(%q) was accepted", repository)
		}
	}
}

func TestClientSendsTheTokenOnlyToTheNamedHost(t *testing.T) {
	for _, apiURL := range []string{"http://github.example.com", "ftp://github.example.com", "github.example.com", "https://", "https://u:p@github.example.com"} {
		if _, err := NewClient(apiURL, "t", time.Second); err == nil {
			t.Errorf("NewClient(%q) was accepted", apiURL)
		}
	}
	if _, err := NewClient("", " ", time.Second); err == nil {
		t.Error("a blank token was accepted")
	}
	client, err := NewClient("", "t", time.Second)
	if err != nil || client.base.String() != DefaultAPIURL {
		t.Errorf("the default API URL: %v, %v", client, err)
	}
	for _, apiURL := range []string{"https://github.example.com/api/v3/", "http://localhost:8080", "http://127.0.0.1:9", "http://[::1]:9"} {
		if _, err := NewClient(apiURL, "t", time.Second); err != nil {
			t.Errorf("NewClient(%q): %v", apiURL, err)
		}
	}

	// A redirect is not followed, so the token does not travel to wherever
	// it points.
	elsewhere := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	defer other.Close()
	var headers http.Header
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers = r.Header
		http.Redirect(w, r, other.URL+"/elsewhere", http.StatusFound)
	}))
	defer api.Close()
	client, _ = NewClient(api.URL+"/api/v3", "sekret-token", time.Second)
	var out []pullRequest
	err = client.get(context.Background(), repoPath("acme", "widgets", "pulls"), nil, &out)
	if err == nil || !strings.Contains(err.Error(), "GitHub answered 302") || elsewhere != 0 {
		t.Errorf("a redirect: err %v, %d requests elsewhere", err, elsewhere)
	}
	if headers.Get("Authorization") != "Bearer sekret-token" || headers.Get("X-GitHub-Api-Version") != apiVersion ||
		headers.Get("Accept") != "application/vnd.github+json" || headers.Get("User-Agent") == "" {
		t.Errorf("request headers = %v", headers)
	}
	if client.Requests() != 1 {
		t.Errorf("Requests() = %d", client.Requests())
	}
	if _, known := client.Remaining(); known {
		t.Error("Remaining() is known though no answer said")
	}
	// Once stopped, the client asks nothing more.
	client.MaxRequests = 1
	first := client.get(context.Background(), "x", nil, &out)
	second := client.get(context.Background(), "x", nil, &out)
	if first != second || client.Requests() != 1 {
		t.Errorf("after the limit: %v then %v, %d requests", first, second, client.Requests())
	}
	if (&StopError{Reason: "stopped"}).Error() != "stopped" {
		t.Error("a stop with no reset time")
	}
	if got := githubMessage([]byte(strings.Repeat("x", 300))); len(got) != 203 {
		t.Errorf("a long body is cut to %d characters", len(got))
	}
	if got := githubMessage(nil); got != "no message" {
		t.Errorf("an empty body: %q", got)
	}
	if Redact("a b", "") != "a b" {
		t.Error("an empty secret redacts nothing")
	}
}

// Lists are read a page at a time, stop at the first pull request older than
// the look-back, and are bounded.
func TestListsArePagedAndBounded(t *testing.T) {
	now := time.Now().UTC()
	pages := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		page := r.URL.Query().Get("page")
		var b strings.Builder
		b.WriteString("[")
		for i := range perPage {
			if i > 0 {
				b.WriteString(",")
			}
			age := time.Duration(i) * time.Minute
			if page == "2" {
				age += 100 * time.Minute
			}
			if strings.Contains(r.URL.Path, "/events") {
				fmt.Fprintf(&b, `{"event":"labeled","created_at":%q}`, now.Format(time.RFC3339))
			} else {
				fmt.Fprintf(&b, `{"number":%d,"state":"closed","updated_at":%q}`, i+1, now.Add(-age).Format(time.RFC3339))
			}
		}
		b.WriteString("]")
		_, _ = w.Write([]byte(b.String()))
	}))
	defer api.Close()
	client, _ := NewClient(api.URL, "t", 5*time.Second)

	// Page two holds pull requests 100 to 199 minutes old: the look-back of
	// 150 minutes ends inside it.
	got, err := client.listPulls(context.Background(), "acme", "widgets", "closed", now.Add(-150*time.Minute-30*time.Second), 10)
	if err != nil || len(got) != 151 || pages != 2 {
		t.Errorf("%d pull requests in %d pages, err %v; want 151 in 2", len(got), pages, err)
	}
	pages = 0
	if got, _ = client.listPulls(context.Background(), "acme", "widgets", "open", time.Time{}, 3); len(got) != 300 || pages != 3 {
		t.Errorf("unbounded by time: %d pull requests in %d pages, want 300 in 3", len(got), pages)
	}
	pages = 0
	if history, _ := client.issueEvents(context.Background(), "acme", "widgets", 7); len(history) != maxEventPages*perPage || pages != maxEventPages {
		t.Errorf("history: %d entries in %d pages", len(history), pages)
	}
}
