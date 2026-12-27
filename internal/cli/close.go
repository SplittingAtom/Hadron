package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const closeUsage = "usage: hadron close <ticket-id>... [--pr <number|url>]"

// closeTicket is the part of a ticket that `hadron close` reads.
type closeTicket struct {
	ID             string `json:"id"`
	DisplayID      string `json:"display_id"`
	Status         string `json:"status"`
	Branch         string `json:"branch"`
	PullRequestURL string `json:"pull_request_url"`
	CommitSHA      string `json:"commit_sha"`
	ClosedBy       string `json:"closed_by"`
}

// alreadyDone is the line for a ticket that was done before `hadron close`
// reached it: in a project with merged_means_done on, the merged event
// closes the ticket first. The command wanted the ticket done and it is, so
// this is a success and nothing is written.
func alreadyDone(name string, t closeTicket) string {
	line := name + " already done"
	if t.ClosedBy != "" {
		line += ", closed by " + t.ClosedBy
	}
	if t.CommitSHA != "" {
		line += " (" + shortSHA(t.CommitSHA) + ")"
	}
	return line + ": nothing to do"
}

// cmdClose closes one or more tickets, each from its merged pull request.
//
// With several tickets each is closed on its own, under every check a single
// close makes: with --pr, the one pull request must name each ticket it
// closes. A ticket that is refused does not stop the others; it is reported,
// and the command fails once all have been tried.
func cmdClose(c *Client, base string, args []string, prs prReader, out io.Writer) error {
	tickets, prRef, err := parseCloseArgs(args)
	if err != nil {
		return err
	}
	if len(tickets) == 1 {
		return closeOne(c, base, tickets[0], prRef, prs, out)
	}

	failed := 0
	for _, ticket := range tickets {
		if err := closeOne(c, base, ticket, prRef, prs, out); err != nil {
			failed++
			fmt.Fprintf(out, "%s not closed: %v\n", ticket, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d tickets were not closed", failed, len(tickets))
	}
	return nil
}

// closeOne closes a ticket from its merged pull request: it completes the
// ticket with the merge commit and the pull request URL as evidence, moves it
// to done and logs the close.
//
// Everything that can refuse is checked before the first write, so a pull
// request that is not merged, or a ticket that cannot be closed, changes
// nothing. The writes that follow are separate API calls. If one fails after
// an earlier one succeeded the ticket is left in review, and running the
// command again finishes the close.
func closeOne(c *Client, base, ticketRef, prRef string, prs prReader, out io.Writer) error {
	data, err := c.Get(base + "/tickets/" + ticketRef)
	if err != nil {
		return err
	}
	var t closeTicket
	if err := json.Unmarshal(data, &t); err != nil {
		return fmt.Errorf("read ticket %s: %w", ticketRef, err)
	}
	name := t.DisplayID
	if name == "" {
		name = ticketRef
	}

	switch t.Status {
	case "in_progress", "in_review":
	case "done":
		fmt.Fprintln(out, alreadyDone(name, t))
		return nil
	default:
		return fmt.Errorf("%s is %s: only a ticket that is in progress or in review can be closed", name, t.Status)
	}

	// Without --pr, the pull request is the one recorded on the ticket when it
	// was completed, or else the one opened from the ticket's branch.
	if prRef == "" {
		prRef = t.PullRequestURL
	}
	if prRef == "" {
		prRef = t.Branch
	}
	if prRef == "" {
		return fmt.Errorf("%s has no pull request or branch recorded: pass --pr <number>", name)
	}

	pr, err := prs.ReadPullRequest(prRef)
	if err != nil {
		return err
	}
	if t.DisplayID == "" {
		return fmt.Errorf("%s has no display id to look for in the pull request, so hadron close cannot tell that pull request #%d is its own: it was not changed", name, pr.Number)
	}
	if !namesTicket(pr.Title, t.DisplayID) && !namesTicket(pr.Branch, t.DisplayID) {
		return fmt.Errorf("pull request #%d does not name %s in its title or branch (%q, %s): %s was not changed", pr.Number, name, pr.Title, pr.Branch, name)
	}
	if pr.State != "MERGED" {
		return fmt.Errorf("pull request #%d is %s, not merged: %s was not changed", pr.Number, strings.ToLower(pr.State), name)
	}
	if pr.MergeCommit == "" || pr.URL == "" {
		return fmt.Errorf("pull request #%d is merged but gh gave no merge commit or URL: %s was not changed", pr.Number, name)
	}

	// A ticket in progress is completed by this call. One already in review
	// was completed earlier, usually when the pull request was opened, and the
	// same call replaces its evidence with the merged pull request's.
	ticketPath := base + "/tickets/" + ticketRef
	_, err = c.Post(ticketPath+"/complete", map[string]string{
		"summary":      fmt.Sprintf("Merged in pull request #%d: %s", pr.Number, pr.Title),
		"branch":       pr.Branch,
		"pr_url":       pr.URL,
		"commit_sha":   pr.MergeCommit,
		"verification": fmt.Sprintf("Pull request #%d is merged (read with gh pr view).", pr.Number),
	})
	if err != nil {
		if closedMeanwhile(c, ticketPath, name, out) {
			return nil
		}
		return err
	}
	if _, err := c.Post(ticketPath+"/transition", map[string]string{"status": "done"}); err != nil {
		if closedMeanwhile(c, ticketPath, name, out) {
			return nil
		}
		return err
	}
	_, err = c.Post(ticketPath+"/log", map[string]any{
		"event_type": "completed",
		"message":    fmt.Sprintf("Closed by hadron close: pull request #%d merged as %s (%s)", pr.Number, pr.MergeCommit, pr.URL),
		"metadata": map[string]string{
			"pr_number":  fmt.Sprint(pr.Number),
			"pr_url":     pr.URL,
			"commit_sha": pr.MergeCommit,
			"merged_at":  pr.MergedAt,
		},
	})
	if err != nil {
		return fmt.Errorf("%s is done, but the close was not logged: %w", name, err)
	}

	fmt.Fprintf(out, "%s done (PR #%d, %s)\n", name, pr.Number, shortSHA(pr.MergeCommit))
	return nil
}

// closedMeanwhile is asked when a write of the close was refused. A merged
// event may have closed the ticket between the command's first read and that
// write, in a project with merged_means_done on. That is the outcome asked
// for, not a failure: it prints the already-done line and reports true.
func closedMeanwhile(c *Client, ticketPath, name string, out io.Writer) bool {
	var now closeTicket
	data, err := c.Get(ticketPath)
	if err != nil || json.Unmarshal(data, &now) != nil || now.Status != "done" {
		return false
	}
	fmt.Fprintln(out, alreadyDone(name, now))
	return true
}

// parseCloseArgs reads `<ticket>... [--pr <n>]`. The flag is accepted as
// `--pr <n>` and `--pr=<n>`, before, between or after the tickets. A ticket
// named twice is closed once.
func parseCloseArgs(args []string) (tickets []string, pr string, err error) {
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--pr":
			i++
			if i >= len(args) || args[i] == "" {
				return nil, "", errors.New(closeUsage)
			}
			pr = args[i]
		case strings.HasPrefix(arg, "--pr="):
			pr = strings.TrimPrefix(arg, "--pr=")
			if pr == "" {
				return nil, "", errors.New(closeUsage)
			}
		case strings.HasPrefix(arg, "-"):
			return nil, "", fmt.Errorf("unknown flag %s; %s", arg, closeUsage)
		case arg == "":
			return nil, "", errors.New(closeUsage)
		case !seen[strings.ToUpper(arg)]:
			seen[strings.ToUpper(arg)] = true
			tickets = append(tickets, arg)
		}
	}
	if len(tickets) == 0 {
		return nil, "", errors.New(closeUsage)
	}
	return tickets, pr, nil
}

// namesTicket reports whether text holds the ticket's display id as a whole
// token, in any case: "hdn-72-close" and "feat: close (HDN-72)" name HDN-72,
// and neither names HDN-7.
func namesTicket(text, displayID string) bool {
	re, err := regexp.Compile(`(?i)(^|[^a-z0-9])` + regexp.QuoteMeta(displayID) + `($|[^a-z0-9])`)
	return err == nil && re.MatchString(text)
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
