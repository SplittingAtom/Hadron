package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
)

const runUsage = `usage: hadron run <command>
  start [<ticket>] [--lane=<lane>] [--wave=<wave>] [--role=implementer|reviewer|chore|other] [--model=M]
        [--label="..."] [--branch=B] [--worktree=PATH] [--resumed-from=<run>] [--parent=<run>] [--measured]
  end <run> <succeeded|failed|abandoned> [--outcome="..."] [--tokens-in=N] [--tokens-out=N] [--dollars=N]
        [--model=M] [--measured|--estimated]
  update <run> [--tokens-in=N] [--tokens-out=N] [--dollars=N] [--model=M] [--label="..."] [--branch=B]
        [--worktree=PATH] [--measured|--estimated]
  ls [--status=running|succeeded|failed|abandoned] [--lane=<lane>] [--wave=<wave>] [--ticket=<ticket>] [--page=N]
A run is named by its UUID, which "run start" prints.`

// runView is the part of an agent run the CLI prints.
type runView struct {
	ID              string  `json:"id"`
	LaneID          string  `json:"lane_id"`
	LaneDisplayID   string  `json:"lane_display_id"`
	WaveDisplayID   string  `json:"wave_display_id"`
	TicketID        string  `json:"ticket_id"`
	TicketDisplayID string  `json:"ticket_display_id"`
	Role            string  `json:"role"`
	Model           string  `json:"model"`
	Label           string  `json:"label"`
	Status          string  `json:"status"`
	TokensIn        int64   `json:"tokens_in"`
	TokensOut       int64   `json:"tokens_out"`
	Dollars         float64 `json:"dollars"`
	Estimated       bool    `json:"estimated"`
	DurationSeconds int64   `json:"duration_seconds"`
	Warning         string  `json:"warning"`
}

// ticket is the run's ticket by display id, or by UUID when it has none.
func (r *runView) ticket() string {
	if r.TicketDisplayID != "" {
		return r.TicketDisplayID
	}
	return r.TicketID
}

// what says what a run is, as the ticket's own example does:
// (HDN-12, implementer, fable). A part the run does not have is left out.
func (r *runView) what() string {
	var parts []string
	for _, part := range []string{r.ticket(), r.Role, r.Model} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

// figures are a run's usage on one line.
func (r *runView) figures() string {
	kind := "measured"
	if r.Estimated {
		kind = "estimated"
	}
	return fmt.Sprintf("%d tokens in, %d out, $%.2f %s", r.TokensIn, r.TokensOut, r.Dollars, kind)
}

func cmdRun(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(runUsage)
	}
	rest := args[1:]
	switch args[0] {
	case "start":
		return runStart(c, base, rest, out)
	case "end":
		return runEnd(c, base, rest, out)
	case "update":
		return runUpdate(c, base, rest, out)
	case "ls":
		return runList(c, base, rest, out)
	default:
		return fmt.Errorf("unknown run command: %s\n%s", args[0], runUsage)
	}
}

// setEstimated reads --measured and --estimated into a body. With neither
// the server decides: a new run's figures count as an estimate.
func setEstimated(a *cmdArgs, body map[string]any) error {
	measured, estimated := a.bools["measured"], a.bools["estimated"]
	if measured && estimated {
		return errors.New("--measured and --estimated together: say one")
	}
	if measured || estimated {
		body["estimated"] = estimated
	}
	return nil
}

// setUsage reads the usage flags into a body.
func setUsage(a *cmdArgs, body map[string]any) error {
	if err := a.setInt(body, "tokens-in", "tokens_in"); err != nil {
		return err
	}
	if err := a.setInt(body, "tokens-out", "tokens_out"); err != nil {
		return err
	}
	if err := a.setFloat(body, "dollars", "dollars"); err != nil {
		return err
	}
	return setEstimated(a, body)
}

// runStartBody builds the body of POST /runs from the arguments of
// `run start`. The ticket is the positional argument or --ticket.
func runStartBody(args []string) (map[string]any, error) {
	a, err := parseArgs(args,
		[]string{"ticket", "lane", "wave", "role", "model", "label", "branch", "worktree", "resumed-from", "parent"},
		[]string{"measured", "estimated"})
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	_, flagged := a.value("ticket")
	switch {
	case len(a.pos) > 1, len(a.pos) == 1 && flagged:
		return nil, errors.New("a run is on one ticket\n" + runUsage)
	case len(a.pos) == 1:
		body["ticket"] = a.pos[0]
	}
	for flag, field := range map[string]string{
		"ticket": "ticket", "lane": "lane", "wave": "wave", "role": "role", "model": "model", "label": "label",
		"branch": "branch", "worktree": "worktree", "resumed-from": "resumed_from", "parent": "parent_run_id",
	} {
		a.setString(body, flag, field)
	}
	if err := setEstimated(a, body); err != nil {
		return nil, err
	}
	return body, nil
}

func runStart(c *Client, base string, args []string, out io.Writer) error {
	body, err := runStartBody(args)
	if err != nil {
		return err
	}
	data, err := c.Post(base+"/runs", body)
	if err != nil {
		return err
	}
	run, err := decodeAs[runView](data, "the run")
	if err != nil {
		return err
	}
	// The warning of a run started over its lane's agent cap is on the same
	// line: a caller that reads one line still sees it.
	warning := ""
	if run.Warning != "" {
		warning = "; warning: " + run.Warning
	}
	fmt.Fprintf(out, "run %s started %s%s%s\n", run.ID, run.what(), laneLoad(c, base, run), warning)
	return nil
}

// laneLoad says how many agents the run's lane now has running against its
// cap: ": lane HDN-L3 3/3 agents". It takes two reads; the run is started
// whatever they answer, so when one fails the count is left out.
func laneLoad(c *Client, base string, run *runView) string {
	if run.LaneID == "" {
		return ""
	}
	laneData, err := c.Get(base + "/lanes/" + seg(run.LaneID))
	if err != nil {
		return ""
	}
	lane, err := decodeAs[laneView](laneData, "the lane")
	if err != nil {
		return ""
	}
	runsData, err := c.Get(base + "/runs?status=running&per_page=1&lane=" + seg(run.LaneID))
	if err != nil {
		return ""
	}
	running, err := decodeAs[page[runView]](runsData, "the runs")
	if err != nil {
		return ""
	}
	// The noun follows the cap: "1/1 agent", "2/3 agents".
	agents := "agents"
	if lane.AgentCap == 1 {
		agents = "agent"
	}
	return fmt.Sprintf(": lane %s %d/%d %s", lane.DisplayID, running.Pagination.Total, lane.AgentCap, agents)
}

func runEnd(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"status", "outcome", "tokens-in", "tokens-out", "dollars", "model"},
		[]string{"measured", "estimated"})
	if err != nil {
		return err
	}
	body := map[string]any{}
	a.setString(body, "status", "status")
	switch {
	case len(a.pos) == 2 && body["status"] == nil:
		body["status"] = a.pos[1]
	case len(a.pos) == 1 && body["status"] != nil:
	default:
		return errors.New("usage: hadron run end <run> <succeeded|failed|abandoned> [--outcome=\"...\"] [--tokens-in=N] [--tokens-out=N] [--dollars=N] [--model=M] [--measured|--estimated]")
	}
	a.setString(body, "outcome", "outcome")
	a.setString(body, "model", "model")
	if err := setUsage(a, body); err != nil {
		return err
	}
	data, err := c.Post(base+"/runs/"+seg(a.pos[0])+"/end", body)
	if err != nil {
		return err
	}
	run, err := decodeAs[runView](data, "the run")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "run %s %s %s after %s: %s\n", run.ID, run.Status, run.what(), duration(run.DurationSeconds), run.figures())
	return nil
}

func runUpdate(c *Client, base string, args []string, out io.Writer) error {
	const usage = "usage: hadron run update <run> [--tokens-in=N] [--tokens-out=N] [--dollars=N] [--model=M] [--label=\"...\"] [--branch=B] [--worktree=PATH] [--measured|--estimated]"
	a, err := parseArgs(args, []string{"tokens-in", "tokens-out", "dollars", "model", "label", "branch", "worktree"},
		[]string{"measured", "estimated"})
	if err != nil {
		return err
	}
	if len(a.pos) != 1 {
		return errors.New(usage)
	}
	body := map[string]any{}
	for _, name := range []string{"model", "label", "branch", "worktree"} {
		a.setString(body, name, name)
	}
	if err := setUsage(a, body); err != nil {
		return err
	}
	if len(body) == 0 {
		return errors.New("nothing to change; " + usage)
	}
	data, err := c.Patch(base+"/runs/"+seg(a.pos[0]), body)
	if err != nil {
		return err
	}
	run, err := decodeAs[runView](data, "the run")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "run %s updated %s, %s: %s\n", run.ID, run.what(), run.Status, run.figures())
	return nil
}

func runList(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"status", "lane", "wave", "ticket", "page"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) > 0 {
		return errors.New("usage: hadron run ls [--status=S] [--lane=<lane>] [--wave=<wave>] [--ticket=<ticket>] [--page=N]")
	}
	data, err := c.Get(base + "/runs" + a.query("status", "status", "lane", "lane", "wave", "wave", "ticket", "ticket", "page", "page"))
	if err != nil {
		return err
	}
	runs, err := decodeAs[page[runView]](data, "the runs")
	if err != nil {
		return err
	}
	if len(runs.Items) == 0 {
		fmt.Fprintln(out, "No runs.")
		return nil
	}
	for i := range runs.Items {
		fmt.Fprintln(out, runLine(&runs.Items[i]))
	}
	runs.more(out)
	return nil
}

// runLine is a run on one line of `run ls`: id, status, role, model, ticket,
// where it runs (the wave, or the lane when it has no wave), how long, cost
// and label. A run has no display id, so the id is the UUID that `run end`
// takes.
func runLine(r *runView) string {
	where := r.WaveDisplayID
	if where == "" {
		where = r.LaneDisplayID
	}
	line := fmt.Sprintf("%s  %-9s %-11s %-10s %-9s %-11s %6s  $%.2f",
		r.ID, r.Status, r.Role, orDash(r.Model), orDash(r.ticket()), orDash(where), duration(r.DurationSeconds), r.Dollars)
	if r.Label != "" {
		line += "  " + oneLine(r.Label)
	}
	return line
}
