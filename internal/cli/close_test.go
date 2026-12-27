package cli

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/splittingatom/hadron/internal/api"
)

const (
	mergeSHA = "0123456789abcdef0123456789abcdef01234567"
	prURL    = "https://github.com/example/repo/pull/7"
)

// mergedPR is a merged pull request that names the ticket in its title.
func mergedPR(displayID string) *pullRequest {
	return &pullRequest{
		Number: 7, State: "MERGED", URL: prURL, Title: "feat: add the thing (" + displayID + ")",
		Branch: "some-branch", MergeCommit: mergeSHA, MergedAt: "2026-12-26T10:00:00Z",
	}
}

// fakePRs stands in for gh. It records the references it was asked for.
type fakePRs struct {
	pr   *pullRequest
	err  error
	refs []string
	// onRead runs when the pull request is read: what happens elsewhere
	// while the command is at work.
	onRead func()
}

func (f *fakePRs) ReadPullRequest(ref string) (*pullRequest, error) {
	f.refs = append(f.refs, ref)
	if f.onRead != nil {
		f.onRead()
	}
	return f.pr, f.err
}

// instance is the real router on the test database, with one project and a
// client holding its key.
type instance struct {
	t      *testing.T
	url    string
	client *Client
	slug   string
	apiKey string
	base   string
}

var seq atomic.Int64

func newInstance(t *testing.T) *instance {
	t.Helper()
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping CLI integration test")
	}
	srv := httptest.NewServer(api.BuildRouter(testPool, nil))
	t.Cleanup(srv.Close)

	// The first key comes from creating a project the way the web UI does: a
	// same-origin browser request.
	slug := fmt.Sprintf("cli-%d-%d", os.Getpid(), seq.Add(1))
	body, _ := json.Marshal(map[string]string{"name": "Test " + slug, "slug": slug, "code": uniqueCode()})
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/projects", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", srv.URL)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var created struct {
		Data struct {
			APIKey string `json:"api_key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.Data.APIKey == "" {
		t.Fatalf("create project: status %d, body %s", resp.StatusCode, raw)
	}

	return &instance{
		t: t, url: srv.URL, slug: slug, apiKey: created.Data.APIKey,
		client: NewClientWithConfig(srv.URL, created.Data.APIKey),
		base:   "/api/v1/projects/" + slug,
	}
}

func uniqueCode() string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	raw := make([]byte, 9)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	code := []byte("C")
	for _, b := range raw {
		code = append(code, alphabet[int(b)%len(alphabet)])
	}
	return string(code)
}

func (in *instance) post(path string, body any) json.RawMessage {
	in.t.Helper()
	data, err := in.client.Post(in.base+path, body)
	if err != nil {
		in.t.Fatalf("POST %s: %v", path, err)
	}
	return data
}

type ticketState struct {
	ID                string `json:"id"`
	DisplayID         string `json:"display_id"`
	Status            string `json:"status"`
	Branch            string `json:"branch"`
	PullRequestURL    string `json:"pull_request_url"`
	CommitSHA         string `json:"commit_sha"`
	CompletionSummary string `json:"completion_summary"`
	Verification      string `json:"verification"`
	UpdatedAt         string `json:"updated_at"`
	CompletedAt       string `json:"completed_at"`
	ClosedAt          string `json:"closed_at"`
	ClosedBy          string `json:"closed_by"`
}

func (in *instance) ticket(id string) ticketState {
	in.t.Helper()
	data, err := in.client.Get(in.base + "/tickets/" + id)
	if err != nil {
		in.t.Fatalf("read ticket: %v", err)
	}
	var s ticketState
	if err := json.Unmarshal(data, &s); err != nil {
		in.t.Fatalf("decode ticket: %v", err)
	}
	return s
}

// newTicket creates a ticket and takes it to the wanted status.
func (in *instance) newTicket(status string) ticketState {
	in.t.Helper()
	var created ticketState
	if err := json.Unmarshal(in.post("/tickets", map[string]string{
		"title": "Close me", "description": "created by the CLI tests",
	}), &created); err != nil {
		in.t.Fatalf("decode created ticket: %v", err)
	}
	id := created.ID
	if created.Status == "backlog" && status != "backlog" {
		in.post("/tickets/"+id+"/transition", map[string]string{"status": "ready"})
	}
	if status == "in_progress" || status == "in_review" || status == "done" {
		in.post("/tickets/"+id+"/claim", map[string]string{"agent_id": "tester", "agent_provider": "test"})
	}
	if status == "in_review" || status == "done" {
		in.post("/tickets/"+id+"/complete", map[string]string{
			"summary": "built on the branch", "branch": "hdn-1-thing",
			"pr_url": prURL, "commit_sha": "feedbeef",
		})
	}
	if status == "done" {
		in.post("/tickets/"+id+"/transition", map[string]string{"status": "done"})
	}
	got := in.ticket(id)
	if got.Status != status {
		in.t.Fatalf("ticket is %s, want %s", got.Status, status)
	}
	return got
}

type logEntry struct {
	EventType string `json:"event_type"`
	Message   string `json:"message"`
	// A milestone entry's metadata holds the event, an object.
	Metadata map[string]any `json:"metadata"`
}

func (in *instance) log(id string) []logEntry {
	in.t.Helper()
	data, err := in.client.Get(in.base + "/tickets/" + id + "/log")
	if err != nil {
		in.t.Fatalf("read log: %v", err)
	}
	var page struct {
		Items []logEntry `json:"items"`
	}
	if err := json.Unmarshal(data, &page); err != nil || page.Items == nil {
		var bare []logEntry
		if err := json.Unmarshal(data, &bare); err != nil {
			in.t.Fatalf("decode log: %v; %s", err, data)
		}
		return bare
	}
	return page.Items
}

func (in *instance) closeLogged(id string) *logEntry {
	for _, e := range in.log(id) {
		if strings.HasPrefix(e.Message, "Closed by hadron close") {
			return &e
		}
	}
	return nil
}

func TestCloseInProgressTicket(t *testing.T) {
	in := newInstance(t)
	tk := in.newTicket("in_progress")
	prs := &fakePRs{pr: mergedPR(tk.DisplayID)}
	var out bytes.Buffer

	if err := cmdClose(in.client, in.base, []string{tk.DisplayID, "--pr", "7"}, prs, &out); err != nil {
		t.Fatalf("close: %v", err)
	}

	want := tk.DisplayID + " done (PR #7, 0123456789ab)\n"
	if out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
	if len(prs.refs) != 1 || prs.refs[0] != "7" {
		t.Errorf("pull request read as %v, want [7]", prs.refs)
	}

	got := in.ticket(tk.ID)
	if got.Status != "done" {
		t.Errorf("status = %s, want done", got.Status)
	}
	if got.ClosedAt == "" || got.ClosedBy == "" {
		t.Errorf("closed_at = %q, closed_by = %q; want both set by the move to done", got.ClosedAt, got.ClosedBy)
	}
	if got.CommitSHA != mergeSHA || got.PullRequestURL != prURL {
		t.Errorf("evidence = commit %q, url %q; want the merge commit and the pull request URL", got.CommitSHA, got.PullRequestURL)
	}
	if got.Branch != "some-branch" || !strings.Contains(got.CompletionSummary, "#7: feat: add the thing") || got.Verification == "" {
		t.Errorf("completion = branch %q, summary %q, verification %q", got.Branch, got.CompletionSummary, got.Verification)
	}

	entry := in.closeLogged(tk.ID)
	if entry == nil {
		t.Fatal("the close was not logged")
	}
	if entry.EventType != "completed" || entry.Metadata["commit_sha"] != mergeSHA || entry.Metadata["pr_url"] != prURL || entry.Metadata["pr_number"] != "7" {
		t.Errorf("log entry = %+v", *entry)
	}
}

func TestCloseInReviewTicketFindsThePullRequestOnTheTicket(t *testing.T) {
	in := newInstance(t)
	tk := in.newTicket("in_review")
	// Named by the branch this time, in lower case, as branches are.
	pr := mergedPR("unrelated")
	pr.Branch = strings.ToLower(tk.DisplayID) + "-thing"
	prs := &fakePRs{pr: pr}
	var out bytes.Buffer

	// By UUID and without --pr: the URL recorded at completion is used.
	if err := cmdClose(in.client, in.base, []string{tk.ID}, prs, &out); err != nil {
		t.Fatalf("close: %v", err)
	}
	if len(prs.refs) != 1 || prs.refs[0] != prURL {
		t.Errorf("pull request read as %v, want the ticket's URL", prs.refs)
	}
	if strings.Count(out.String(), "\n") != 1 || !strings.HasPrefix(out.String(), tk.DisplayID+" done") {
		t.Errorf("output = %q, want one line naming the ticket", out.String())
	}

	got := in.ticket(tk.ID)
	if got.Status != "done" {
		t.Errorf("status = %s, want done", got.Status)
	}
	// The ticket was completed with the branch commit when the pull request
	// was opened; the close replaces that with the merge commit.
	if tk.CommitSHA != "feedbeef" || got.CommitSHA != mergeSHA || got.PullRequestURL != prURL || got.Branch != pr.Branch {
		t.Errorf("evidence = commit %q (was %q), url %q, branch %q; want the merged pull request's", got.CommitSHA, tk.CommitSHA, got.PullRequestURL, got.Branch)
	}
	if got.CompletedAt == "" || got.CompletedAt != tk.CompletedAt {
		t.Errorf("completed_at = %q, want it kept at %q", got.CompletedAt, tk.CompletedAt)
	}
	entry := in.closeLogged(tk.ID)
	if entry == nil || entry.Metadata["commit_sha"] != mergeSHA || !strings.Contains(entry.Message, mergeSHA) {
		t.Errorf("log entry = %+v, want one naming the merge commit", entry)
	}
}

func TestCloseFallsBackToTheTicketBranch(t *testing.T) {
	in := newInstance(t)
	tk := in.newTicket("in_progress")
	if _, err := testPool.Exec(t.Context(), `UPDATE tickets SET branch = 'hdn-9-branch' WHERE id = $1`, tk.ID); err != nil {
		t.Fatalf("set branch: %v", err)
	}
	prs := &fakePRs{pr: mergedPR(tk.DisplayID)}

	if err := cmdClose(in.client, in.base, []string{tk.ID}, prs, io.Discard); err != nil {
		t.Fatalf("close: %v", err)
	}
	if len(prs.refs) != 1 || prs.refs[0] != "hdn-9-branch" {
		t.Errorf("pull request read as %v, want the ticket's branch", prs.refs)
	}
}

func TestCloseRefusesAndChangesNothing(t *testing.T) {
	// Each case builds its pull request from the ticket's display id.
	with := func(change func(pr *pullRequest, id string)) func(string) *fakePRs {
		return func(id string) *fakePRs {
			pr := mergedPR(id)
			change(pr, id)
			return &fakePRs{pr: pr}
		}
	}
	open := with(func(pr *pullRequest, _ string) { pr.State, pr.MergeCommit = "OPEN", "" })
	merged := with(func(*pullRequest, string) {})

	cases := []struct {
		name    string
		status  string
		args    []string // after the ticket id
		prs     func(displayID string) *fakePRs
		wantErr string
		readsPR bool
	}{
		{"open pull request, ticket in progress", "in_progress", []string{"--pr=7"}, open, "pull request #7 is open, not merged", true},
		{"open pull request, ticket in review", "in_review", nil, open, "pull request #7 is open, not merged", true},
		{"closed pull request", "in_review", nil, with(func(pr *pullRequest, _ string) { pr.State, pr.MergeCommit = "CLOSED", "" }), "is closed, not merged", true},
		{"merged without a merge commit", "in_progress", []string{"--pr", "7"}, with(func(pr *pullRequest, _ string) { pr.MergeCommit = "" }), "no merge commit", true},
		{"pull request cannot be read", "in_progress", []string{"--pr", "7"}, func(string) *fakePRs {
			return &fakePRs{err: errors.New("gh pr view 7: no pull requests found")}
		}, "no pull requests found", true},
		{"pull request of another ticket", "in_review", []string{"--pr", "7"}, with(func(pr *pullRequest, _ string) {
			pr.Title, pr.Branch = "feat: something else (OTHER-5)", "other-5-something"
		}), "does not name", true},
		{"pull request of a ticket whose id starts the same", "in_progress", []string{"--pr", "7"}, with(func(pr *pullRequest, id string) {
			pr.Title, pr.Branch = "feat: longer number ("+id+"2)", strings.ToLower(id)+"2-slug"
		}), "does not name", true},
		{"no pull request known", "in_progress", nil, merged, "no pull request or branch recorded: pass --pr", false},
		{"ticket not started", "ready", []string{"--pr", "7"}, merged, "is ready: only a ticket that is in progress or in review", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := newInstance(t)
			before := in.newTicket(tc.status)
			logBefore := len(in.log(before.ID))
			prs := tc.prs(before.DisplayID)
			var out bytes.Buffer

			err := cmdClose(in.client, in.base, append([]string{before.DisplayID}, tc.args...), prs, &out)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want one containing %q", err, tc.wantErr)
			}
			if strings.Contains(err.Error(), "\n") {
				t.Errorf("error is more than one line: %q", err)
			}
			if out.Len() != 0 {
				t.Errorf("output = %q, want none", out.String())
			}
			if (len(prs.refs) > 0) != tc.readsPR {
				t.Errorf("pull request read %v, want read = %v", prs.refs, tc.readsPR)
			}
			if after := in.ticket(before.ID); after != before {
				t.Errorf("ticket changed:\n before %+v\n after  %+v", before, after)
			}
			if n := len(in.log(before.ID)); n != logBefore {
				t.Errorf("log grew from %d to %d entries", logBefore, n)
			}
		})
	}
}

// A ticket that is done already is what the command wanted: it says so in one
// line, succeeds, reads no pull request and writes nothing.
func TestCloseTicketAlreadyDone(t *testing.T) {
	in := newInstance(t)
	before := in.newTicket("done")
	logBefore := len(in.log(before.ID))
	prs := &fakePRs{pr: mergedPR(before.DisplayID)}
	var out bytes.Buffer

	if err := cmdClose(in.client, in.base, []string{before.DisplayID, "--pr", "7"}, prs, &out); err != nil {
		t.Fatalf("close: %v", err)
	}
	if want := before.DisplayID + " already done, closed by " + before.ClosedBy + " (feedbeef): nothing to do\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
	if len(prs.refs) != 0 {
		t.Errorf("pull request read %v, want none", prs.refs)
	}
	if after := in.ticket(before.ID); after != before {
		t.Errorf("ticket changed:\n before %+v\n after  %+v", before, after)
	}
	if n := len(in.log(before.ID)); n != logBefore {
		t.Errorf("log grew from %d to %d entries", logBefore, n)
	}
}

// With merged_means_done on, the merged event closes the ticket. hadron close
// run afterwards, or while the event arrives, reports the ticket as already
// done and leaves the close the event made as it is.
func TestCloseAfterMergedMeansDone(t *testing.T) {
	merge := func(in *instance, id string) {
		in.post("/tickets/"+id+"/events", map[string]any{
			"type": "merged", "data": map[string]any{"pr_number": 7, "commit_sha": mergeSHA},
		})
	}
	for _, status := range []string{"in_progress", "in_review"} {
		for _, when := range []string{"before the command", "while the command reads the pull request"} {
			t.Run(status+" merged "+when, func(t *testing.T) {
				in := newInstance(t)
				if _, err := in.client.Patch("/api/v1/projects/"+in.slug, map[string]any{
					"settings": map[string]any{"merged_means_done": true},
				}); err != nil {
					t.Fatalf("turn merged_means_done on: %v", err)
				}
				tk := in.newTicket(status)
				prs := &fakePRs{pr: mergedPR(tk.DisplayID)}
				if when == "before the command" {
					merge(in, tk.ID)
				} else {
					prs.onRead = func() { merge(in, tk.ID) }
				}
				closed := in.ticket(tk.ID)
				var out bytes.Buffer

				if err := cmdClose(in.client, in.base, []string{tk.DisplayID, "--pr", "7"}, prs, &out); err != nil {
					t.Fatalf("close: %v", err)
				}
				after := in.ticket(tk.ID)
				want := fmt.Sprintf("%s already done, closed by %s (%s): nothing to do\n", tk.DisplayID, after.ClosedBy, mergeSHA[:12])
				if out.String() != want {
					t.Errorf("output = %q, want %q", out.String(), want)
				}
				if after.Status != "done" || after.ClosedBy == "" || after.CommitSHA != mergeSHA {
					t.Errorf("ticket = %+v, want done by the event with the merge commit", after)
				}
				if when == "before the command" && after != closed {
					t.Errorf("the command changed a ticket the event had closed:\n before %+v\n after  %+v", closed, after)
				}
				if in.closeLogged(tk.ID) != nil {
					t.Error("hadron close logged a close it did not make")
				}
			})
		}
	}
}

func TestNamesTicket(t *testing.T) {
	cases := []struct {
		text, id string
		want     bool
	}{
		{"hdn-72-hadron-close", "HDN-72", true},
		{"feat(cli): hadron close (HDN-72)", "HDN-72", true},
		{"fix: two things (HDN-81, HDN-82)", "HDN-82", true},
		{"fix: two things (HDN-81, HDN-82)", "HDN-81", true},
		{"HDN-72", "HDN-72", true},
		{"kobe-123", "KOBE-123", true},
		{"hdn-72-hadron-close", "HDN-7", false},
		{"feat: close (HDN-72)", "HDN-7", false},
		{"xhdn-72-close", "HDN-72", false},
		{"feat: close", "HDN-72", false},
		{"", "HDN-72", false},
	}
	for _, tc := range cases {
		if got := namesTicket(tc.text, tc.id); got != tc.want {
			t.Errorf("namesTicket(%q, %q) = %v, want %v", tc.text, tc.id, got, tc.want)
		}
	}
}

func TestCloseUnknownTicket(t *testing.T) {
	in := newInstance(t)
	prs := &fakePRs{pr: mergedPR("NOPE-999")}
	err := cmdClose(in.client, in.base, []string{"NOPE-999", "--pr", "7"}, prs, io.Discard)
	if err == nil {
		t.Fatal("closing a ticket that does not exist succeeded")
	}
	if len(prs.refs) != 0 {
		t.Errorf("pull request read for a ticket that does not exist")
	}
}

func TestParseCloseArgs(t *testing.T) {
	good := []struct {
		args       []string
		ticket, pr string
	}{
		{[]string{"HDN-1"}, "HDN-1", ""},
		{[]string{"HDN-1", "--pr", "12"}, "HDN-1", "12"},
		{[]string{"--pr=12", "HDN-1"}, "HDN-1", "12"},
		{[]string{"HDN-1", "--pr", prURL}, "HDN-1", prURL},
		{[]string{"HDN-1", "HDN-2", "--pr", "12"}, "HDN-1 HDN-2", "12"},
		{[]string{"HDN-1", "--pr=12", "HDN-2", "hdn-1"}, "HDN-1 HDN-2", "12"},
	}
	for _, tc := range good {
		tickets, pr, err := parseCloseArgs(tc.args)
		if err != nil || strings.Join(tickets, " ") != tc.ticket || pr != tc.pr {
			t.Errorf("parseCloseArgs(%v) = %q, %q, %v", tc.args, tickets, pr, err)
		}
	}
	bad := [][]string{nil, {"--pr", "12"}, {"HDN-1", "--pr"}, {"HDN-1", "--pr="}, {"HDN-1", "--pr", ""}, {"HDN-1", ""}, {"HDN-1", "--force"}}
	for _, args := range bad {
		if _, _, err := parseCloseArgs(args); err == nil {
			t.Errorf("parseCloseArgs(%v) succeeded", args)
		}
	}
}

// fakeGH puts a `gh` script on PATH that prints stdout, or fails with stderr.
func fakeGH(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return dir
}

func TestGHReader(t *testing.T) {
	t.Run("merged", func(t *testing.T) {
		dir := fakeGH(t, `echo "$@" > "${0%/*}/args"
echo '{"number":7,"state":"MERGED","url":"`+prURL+`","title":"feat: add the thing (HDN-1)","headRefName":"some-branch","mergedAt":"2026-12-26T10:00:00Z","mergeCommit":{"oid":"`+mergeSHA+`"}}'`)
		pr, err := ghReader{}.ReadPullRequest("7")
		if err != nil {
			t.Fatal(err)
		}
		if *pr != *mergedPR("HDN-1") {
			t.Errorf("pull request = %+v", *pr)
		}
		args, _ := os.ReadFile(filepath.Join(dir, "args"))
		if !strings.HasPrefix(string(args), "pr view 7 --json ") {
			t.Errorf("gh called with %q", args)
		}
	})
	t.Run("open has no merge commit", func(t *testing.T) {
		fakeGH(t, `echo '{"number":7,"state":"OPEN","url":"`+prURL+`","mergeCommit":null}'`)
		pr, err := ghReader{}.ReadPullRequest("7")
		if err != nil || pr.State != "OPEN" || pr.MergeCommit != "" {
			t.Errorf("pull request = %+v, %v", pr, err)
		}
	})
	t.Run("gh fails", func(t *testing.T) {
		fakeGH(t, `echo 'no pull requests found for branch "x"' >&2
echo 'second line' >&2
exit 1`)
		_, err := ghReader{}.ReadPullRequest("x")
		if err == nil || err.Error() != `gh pr view x: no pull requests found for branch "x"` {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("gh fails silently", func(t *testing.T) {
		fakeGH(t, `exit 3`)
		_, err := ghReader{}.ReadPullRequest("7")
		if err == nil || !strings.Contains(err.Error(), "exit status 3") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("unreadable output", func(t *testing.T) {
		fakeGH(t, `echo 'not json'`)
		_, err := ghReader{}.ReadPullRequest("7")
		if err == nil || !strings.Contains(err.Error(), "unreadable output") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("gh missing", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := ghReader{}.ReadPullRequest("7")
		if err == nil || !strings.Contains(err.Error(), "gh is not on PATH") {
			t.Errorf("error = %v", err)
		}
	})
}

// The whole command as `hadron close` runs it: environment, dispatch and gh.
func TestRunClose(t *testing.T) {
	in := newInstance(t)
	tk := in.newTicket("in_progress")
	t.Setenv("HADRON_API_URL", in.url)
	t.Setenv("HADRON_API_KEY", in.apiKey)
	t.Setenv("HADRON_PROJECT", in.slug)

	branch := strings.ToLower(tk.DisplayID) + "-thing"
	fakeGH(t, `echo '{"number":7,"state":"OPEN","url":"`+prURL+`","headRefName":"`+branch+`","mergeCommit":null}'`)
	if err := Run([]string{"close", tk.DisplayID, "--pr", "7"}); err == nil || !strings.Contains(err.Error(), "not merged") {
		t.Fatalf("close on an open pull request: %v", err)
	}
	if got := in.ticket(tk.ID); got.Status != "in_progress" {
		t.Fatalf("status = %s after a refused close", got.Status)
	}

	fakeGH(t, `echo '{"number":7,"state":"MERGED","url":"`+prURL+`","title":"Add the thing","headRefName":"`+branch+`","mergeCommit":{"oid":"`+mergeSHA+`"}}'`)
	if err := Run([]string{"close", tk.DisplayID, "--pr", "7"}); err != nil {
		t.Fatalf("close: %v", err)
	}
	if got := in.ticket(tk.ID); got.Status != "done" || got.CommitSHA != mergeSHA {
		t.Errorf("ticket = %+v", got)
	}
}

// A write that fails part-way is reported, and names what was left undone.
func TestCloseReportsAFailedWrite(t *testing.T) {
	cases := []struct {
		failOn  string
		status  string
		wantErr string
		calls   []string
	}{
		{"/complete", "in_progress", "INTERNAL: boom", []string{"/complete"}},
		{"/transition", "in_progress", "INTERNAL: boom", []string{"/complete", "/transition"}},
		{"/log", "in_review", "HDN-1 is done, but the close was not logged", []string{"/complete", "/transition", "/log"}},
	}
	for _, tc := range cases {
		t.Run(tc.failOn, func(t *testing.T) {
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					fmt.Fprintf(w, `{"data":{"id":"x","display_id":"HDN-1","status":%q}}`, tc.status)
					return
				}
				step := r.URL.Path[strings.LastIndex(r.URL.Path, "/"):]
				calls = append(calls, step)
				if step == tc.failOn {
					w.WriteHeader(http.StatusInternalServerError)
					fmt.Fprint(w, `{"error":{"code":"INTERNAL","message":"boom"}}`)
					return
				}
				fmt.Fprint(w, `{"data":{}}`)
			}))
			defer srv.Close()

			var out bytes.Buffer
			err := cmdClose(NewClientWithConfig(srv.URL, "key"), "/api/v1/projects/p", []string{"HDN-1", "--pr", "7"}, &fakePRs{pr: mergedPR("HDN-1")}, &out)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want one containing %q", err, tc.wantErr)
			}
			if out.Len() != 0 {
				t.Errorf("output = %q, want none", out.String())
			}
			if strings.Join(calls, " ") != strings.Join(tc.calls, " ") {
				t.Errorf("writes = %v, want %v", calls, tc.calls)
			}
		})
	}
}

func TestShortSHA(t *testing.T) {
	if got := shortSHA("abc"); got != "abc" {
		t.Errorf("shortSHA(abc) = %q", got)
	}
}

// Without a display id there is nothing to look for in the pull request.
func TestCloseRefusesATicketWithoutADisplayID(t *testing.T) {
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes++
		}
		fmt.Fprint(w, `{"data":{"id":"7d0c7c5e-0000-4000-8000-000000000001","status":"in_review"}}`)
	}))
	defer srv.Close()

	err := cmdClose(NewClientWithConfig(srv.URL, "key"), "/api/v1/projects/p",
		[]string{"7d0c7c5e-0000-4000-8000-000000000001", "--pr", "7"}, &fakePRs{pr: mergedPR("HDN-1")}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "has no display id") {
		t.Errorf("error = %v", err)
	}
	if writes != 0 {
		t.Errorf("%d writes after a refusal", writes)
	}
}

// TestCloseSeveralTickets: one pull request closes the tickets it names, and
// a ticket it does not name, or that cannot be closed, is left alone without
// stopping the others.
func TestCloseSeveralTickets(t *testing.T) {
	in := newInstance(t)
	a, b := in.newTicket("in_progress"), in.newTicket("in_review")
	unnamed := in.newTicket("in_progress")
	backlog := in.newTicket("backlog")

	pr := mergedPR(a.DisplayID)
	pr.Title = fmt.Sprintf("feat: two things (%s, %s, %s)", a.DisplayID, b.DisplayID, backlog.DisplayID)
	prs := &fakePRs{pr: pr}

	var out bytes.Buffer
	err := cmdClose(in.client, in.base, []string{a.DisplayID, unnamed.DisplayID, backlog.DisplayID, b.DisplayID, "--pr", "7"}, prs, &out)
	if err == nil || err.Error() != "2 of 4 tickets were not closed" {
		t.Fatalf("err = %v, want 2 of 4 not closed; output: %s", err, out.String())
	}
	for _, tk := range []ticketState{a, b} {
		got := in.ticket(tk.ID)
		if got.Status != "done" || got.CommitSHA != mergeSHA || in.closeLogged(tk.ID) == nil {
			t.Errorf("%s = %+v, want done with the merge commit and a logged close", tk.DisplayID, got)
		}
		if !strings.Contains(out.String(), tk.DisplayID+" done (PR #7") {
			t.Errorf("output does not report %s closed: %s", tk.DisplayID, out.String())
		}
	}
	if got := in.ticket(unnamed.ID); got.Status != "in_progress" || got.CommitSHA != "" {
		t.Errorf("ticket the pull request does not name = %+v, want it untouched", got)
	}
	if got := in.ticket(backlog.ID); got.Status != "backlog" {
		t.Errorf("backlog ticket is %s, want it untouched", got.Status)
	}
	for _, want := range []string{
		unnamed.DisplayID + " not closed: pull request #7 does not name " + unnamed.DisplayID,
		backlog.DisplayID + " not closed: " + backlog.DisplayID + " is backlog",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output does not contain %q: %s", want, out.String())
		}
	}

	// All closed: no error.
	c, d := in.newTicket("in_progress"), in.newTicket("in_progress")
	pr.Title = fmt.Sprintf("fix: more (%s) (%s)", c.DisplayID, d.DisplayID)
	if err := cmdClose(in.client, in.base, []string{c.DisplayID, d.DisplayID, "--pr", "7"}, prs, io.Discard); err != nil {
		t.Fatalf("close two: %v", err)
	}
	if in.ticket(c.ID).Status != "done" || in.ticket(d.ID).Status != "done" {
		t.Error("the two tickets were not both closed")
	}
}
