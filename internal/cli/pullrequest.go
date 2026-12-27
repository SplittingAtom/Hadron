package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// pullRequest is what `hadron close` needs to know about a pull request.
type pullRequest struct {
	Number      int
	State       string // OPEN, CLOSED or MERGED
	URL         string
	Title       string
	Branch      string
	MergeCommit string
	MergedAt    string
}

// prReader reads one pull request. ref is a number, a URL or a branch name.
type prReader interface {
	ReadPullRequest(ref string) (*pullRequest, error)
}

// ghReader reads pull requests with the GitHub CLI, which already holds the
// user's GitHub login. A number or a branch is looked up in the repository of
// the working directory, so `hadron close` is run from a checkout of the
// project's repository; a URL works from anywhere.
type ghReader struct{}

func (ghReader) ReadPullRequest(ref string) (*pullRequest, error) {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return nil, errors.New("hadron close reads the pull request with the GitHub CLI, and gh is not on PATH: install it (https://cli.github.com) and run `gh auth login`")
	}

	cmd := exec.Command(gh, "pr", "view", ref, "--json", "number,state,url,title,headRefName,mergeCommit,mergedAt")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		reason := firstLine(stderr.String())
		if reason == "" {
			reason = err.Error()
		}
		return nil, fmt.Errorf("gh pr view %s: %s", ref, reason)
	}

	var view struct {
		Number      int    `json:"number"`
		State       string `json:"state"`
		URL         string `json:"url"`
		Title       string `json:"title"`
		HeadRefName string `json:"headRefName"`
		MergedAt    string `json:"mergedAt"`
		MergeCommit *struct {
			OID string `json:"oid"`
		} `json:"mergeCommit"`
	}
	if err := json.Unmarshal(out, &view); err != nil {
		return nil, fmt.Errorf("gh pr view %s: unreadable output: %v", ref, err)
	}

	pr := &pullRequest{
		Number:   view.Number,
		State:    view.State,
		URL:      view.URL,
		Title:    view.Title,
		Branch:   view.HeadRefName,
		MergedAt: view.MergedAt,
	}
	if view.MergeCommit != nil {
		pr.MergeCommit = view.MergeCommit.OID
	}
	return pr, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}
