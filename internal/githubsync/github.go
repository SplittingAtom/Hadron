package githubsync

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// pullRequest is the part of a pull request the sync reads, from
// GET /repos/{owner}/{repo}/pulls.
type pullRequest struct {
	Number         int        `json:"number"`
	State          string     `json:"state"` // open or closed
	Title          string     `json:"title"`
	Body           string     `json:"body"`
	HTMLURL        string     `json:"html_url"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	MergedAt       *time.Time `json:"merged_at"`
	MergeCommitSHA string     `json:"merge_commit_sha"`
	Head           struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
}

func (p *pullRequest) merged() bool { return p.MergedAt != nil }
func (p *pullRequest) open() bool   { return p.State == "open" }

// workflowRun is one GitHub Actions run, from
// GET /repos/{owner}/{repo}/actions/runs?head_sha=.
type workflowRun struct {
	WorkflowID   int64     `json:"workflow_id"`
	RunNumber    int       `json:"run_number"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	HeadSHA      string    `json:"head_sha"`
	RunStartedAt time.Time `json:"run_started_at"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// combinedStatus is the commit statuses of a commit taken together, from
// GET /repos/{owner}/{repo}/commits/{ref}/status.
type combinedStatus struct {
	State      string `json:"state"` // success, failure or pending
	TotalCount int    `json:"total_count"`
	Statuses   []struct {
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
	} `json:"statuses"`
}

// issueEvent is one entry of a pull request's history, from
// GET /repos/{owner}/{repo}/issues/{number}/events.
type issueEvent struct {
	Event     string    `json:"event"`
	CreatedAt time.Time `json:"created_at"`
}

// perPage is the page size asked for, the largest GitHub gives.
const perPage = 100

// repoPath is the path of a repository's resource.
func repoPath(owner, repo string, rest ...string) string {
	return strings.Join(append([]string{"repos", url.PathEscape(owner), url.PathEscape(repo)}, rest...), "/")
}

// listPulls reads the pull requests in one state, most recently updated
// first, and stops at the first one not updated since `since` (zero: none is
// too old) or after maxPages pages.
func (c *Client) listPulls(ctx context.Context, owner, repo, state string, since time.Time, maxPages int) ([]pullRequest, error) {
	var all []pullRequest
	for page := 1; page <= maxPages; page++ {
		var batch []pullRequest
		err := c.get(ctx, repoPath(owner, repo, "pulls"), url.Values{
			"state": {state}, "sort": {"updated"}, "direction": {"desc"},
			"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)},
		}, &batch)
		if err != nil {
			return all, err
		}
		for _, pr := range batch {
			if !since.IsZero() && pr.UpdatedAt.Before(since) {
				return all, nil
			}
			all = append(all, pr)
		}
		if len(batch) < perPage {
			break
		}
	}
	return all, nil
}

// workflowRuns reads the GitHub Actions runs on a commit: one page, which is
// a hundred runs.
func (c *Client) workflowRuns(ctx context.Context, owner, repo, sha string) ([]workflowRun, error) {
	var page struct {
		Runs []workflowRun `json:"workflow_runs"`
	}
	err := c.get(ctx, repoPath(owner, repo, "actions", "runs"), url.Values{
		"head_sha": {sha}, "per_page": {strconv.Itoa(perPage)},
	}, &page)
	return page.Runs, err
}

// commitStatus reads the combined commit status of a commit.
func (c *Client) commitStatus(ctx context.Context, owner, repo, sha string) (*combinedStatus, error) {
	status := &combinedStatus{}
	err := c.get(ctx, repoPath(owner, repo, "commits", url.PathEscape(sha), "status"), url.Values{
		"per_page": {strconv.Itoa(perPage)},
	}, status)
	return status, err
}

// maxEventPages bounds how much of a pull request's history is read: 300
// entries.
const maxEventPages = 3

// issueEvents reads a pull request's history, oldest first.
func (c *Client) issueEvents(ctx context.Context, owner, repo string, number int) ([]issueEvent, error) {
	var all []issueEvent
	for page := 1; page <= maxEventPages; page++ {
		var batch []issueEvent
		err := c.get(ctx, repoPath(owner, repo, "issues", strconv.Itoa(number), "events"), url.Values{
			"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)},
		}, &batch)
		if err != nil {
			return all, err
		}
		all = append(all, batch...)
		if len(batch) < perPage {
			break
		}
	}
	return all, nil
}

// ParseRepository reads a project's repository into the owner and name the
// API asks for. It takes "acme/widgets", "https://github.com/acme/widgets",
// the same with ".git" or a trailing slash, and "git@github.com:acme/widgets.git".
// The host is not read: the API named by the deployment is the one asked.
func ParseRepository(repository string) (owner, repo string, err error) {
	text := strings.TrimSpace(repository)
	bad := fmt.Errorf("repository %q is not a GitHub repository such as acme/widgets or https://github.com/acme/widgets", repository)
	if i := strings.Index(text, "://"); i >= 0 {
		text = text[i+3:]
		slash := strings.Index(text, "/")
		if slash < 0 {
			return "", "", bad
		}
		text = text[slash+1:]
	} else if at := strings.Index(text, "@"); at >= 0 {
		colon := strings.Index(text, ":")
		if colon < at {
			return "", "", bad
		}
		text = text[colon+1:]
	}
	text = strings.TrimSuffix(strings.Trim(text, "/"), ".git")
	parts := strings.Split(text, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(text, " ?#") {
		return "", "", bad
	}
	return parts[0], parts[1], nil
}
