package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

const gateUsage = `usage: hadron gate <command>
  new <lane> "title"
  show <gate>
  item add <gate> [--kind=check|decision|deploy_step] [--ticket=<ticket>] "text"
  item done <gate> <item>
  item waive <gate> <item> --note="why the gate may pass without it"
  item reopen <gate> <item>
  accept add <gate> --expect="what they should see" [--url=<address>] [--ticket=<ticket>] "what a person does"
  accept remove <gate> <item>
  submit <gate> (--evidence="markdown" | --evidence-file=<path>) [--version=<commit>]
  withdraw <gate> [--reason="..."]
"accept" is the user acceptance list: what a person tries before the gate is
approved. Only a person marks it, in the web UI.
A gate is CODE-Ln-Gm; an item is its number in 'gate show', or its UUID.
Deciding a submitted gate (approve or reject) needs an owner key and is done by
the owner, not by an agent: there is no command for it.`

// gateItemView is the part of a checklist item the CLI prints.
type gateItemView struct {
	ID                    string `json:"id"`
	Text                  string `json:"text"`
	Kind                  string `json:"kind"`
	State                 string `json:"state"`
	WaiveNote             string `json:"waive_note"`
	SourceTicketDisplayID string `json:"source_ticket_display_id"`
}

// gateView is the part of a gate the CLI prints.
type gateView struct {
	DisplayID      string                 `json:"display_id"`
	LaneDisplayID  string                 `json:"lane_display_id"`
	Title          string                 `json:"title"`
	Status         string                 `json:"status"`
	Evidence       string                 `json:"evidence"`
	Round          int                    `json:"round"`
	SubmittedBy    string                 `json:"submitted_by"`
	SubmittedAt    *time.Time             `json:"submitted_at"`
	DecidedBy      string                 `json:"decided_by"`
	DecidedAt      *time.Time             `json:"decided_at"`
	DecisionNotes  string                 `json:"decision_notes"`
	OpenItems      int                    `json:"open_items"`
	Items          []gateItemView         `json:"items"`
	Acceptance     acceptanceView         `json:"acceptance"`
	Version        string                 `json:"version"`
	WithoutResults string                 `json:"approved_without_results"`
	Benchmarks     *models.GateBenchmarks `json:"benchmarks"`
	Unblocks       []struct {
		DisplayID string `json:"display_id"`
		Status    string `json:"status"`
	} `json:"unblocks"`
}

func cmdGate(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(gateUsage)
	}
	rest := args[1:]
	switch args[0] {
	case "new":
		return gateNew(c, base, rest, out)
	case "show":
		return gateShow(c, base, rest, out)
	case "item":
		return gateItem(c, base, rest, out)
	case "accept":
		return gateAccept(c, base, rest, out)
	case "submit":
		return gateSubmit(c, base, rest, out)
	case "withdraw":
		return gateWithdraw(c, base, rest, out)
	case "decide", "approve", "reject":
		return errors.New("deciding a gate needs an owner key and is done by the owner, not by an agent: there is no command for it")
	default:
		return fmt.Errorf("unknown gate command: %s\n%s", args[0], gateUsage)
	}
}

// getGate reads a gate with its checklist.
func getGate(c *Client, base, ref string) (*gateView, error) {
	data, err := c.Get(base + "/gates/" + seg(ref))
	if err != nil {
		return nil, err
	}
	return decodeAs[gateView](data, "the gate")
}

func gateNew(c *Client, base string, args []string, out io.Writer) error {
	if len(args) < 2 {
		return errors.New(`usage: hadron gate new <lane> "title"`)
	}
	data, err := c.Post(base+"/lanes/"+seg(args[0])+"/gates", map[string]any{"title": strings.Join(args[1:], " ")})
	if err != nil {
		return err
	}
	gate, err := decodeAs[gateView](data, "the gate")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "gate %s opened (%s) on lane %s: %s\n", gate.DisplayID, gate.Status, gate.LaneDisplayID, oneLine(gate.Title))
	return nil
}

func gateShow(c *Client, base string, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: hadron gate show <gate>")
	}
	gate, err := getGate(c, base, args[0])
	if err != nil {
		return err
	}
	printGate(out, gate)
	return nil
}

// itemCount words how many of a gate's items are open: "2 of 3 items open".
func itemCount(gate *gateView) string {
	switch {
	case len(gate.Items) == 0:
		return "no items"
	case len(gate.Items) == 1:
		return fmt.Sprintf("%d of 1 item open", gate.OpenItems)
	}
	return fmt.Sprintf("%d of %d items open", gate.OpenItems, len(gate.Items))
}

// printGateBenchmarks prints what the gate needs of the project's benchmarks, or
// what it was approved without.
func printGateBenchmarks(out io.Writer, gate *gateView) {
	if gate.WithoutResults != "" {
		fmt.Fprintf(out, "approved without benchmark results: %s\n", oneLine(gate.WithoutResults))
	}
	need := gate.Benchmarks
	if need == nil {
		return
	}
	fmt.Fprintf(out, "benchmarks in %s, version %s:", need.Environment, orDash(need.Version))
	if len(need.Missing)+len(need.Flagged) == 0 {
		fmt.Fprintln(out, " nothing keeps the gate from being approved")
		return
	}
	fmt.Fprintln(out)
	for _, m := range need.Missing {
		line := "  no result: " + m.DisplayID + " " + oneLine(m.Name)
		if m.Error != "" {
			line += ", failed: " + oneLine(m.Error)
		}
		fmt.Fprintln(out, line)
	}
	for _, f := range need.Flagged {
		line := "  worse: "
		if !f.Worse {
			line = "  over target: "
		}
		line += f.DisplayID + " " + oneLine(f.Name) + " in " + f.Environment
		if f.DecisionKey != "" {
			line += ", decision " + f.DecisionKey
		} else {
			line += ", nobody was asked yet: the next run there, or a change to the benchmark, asks"
		}
		if f.TicketDisplayID != "" {
			line += ", ticket " + f.TicketDisplayID
		}
		fmt.Fprintln(out, line)
	}
}

// printGate prints a gate with its checklist, its last decision and its
// evidence.
func printGate(out io.Writer, gate *gateView) {
	fmt.Fprintf(out, "gate %s %s (lane %s, round %d, %s): %s\n",
		gate.DisplayID, gate.Status, gate.LaneDisplayID, gate.Round, itemCount(gate), oneLine(gate.Title))
	if gate.SubmittedAt != nil {
		fmt.Fprintf(out, "submitted: %s by %s\n", clock(*gate.SubmittedAt), orDash(gate.SubmittedBy))
	}
	if gate.DecidedAt != nil {
		// On a gate submitted again, the decision is the earlier rejection.
		verdict := gate.Status
		if gate.Status != "approved" {
			verdict = "rejected"
		}
		line := fmt.Sprintf("decision: %s %s by %s", verdict, clock(*gate.DecidedAt), orDash(gate.DecidedBy))
		if gate.DecisionNotes != "" {
			line += ": " + oneLine(gate.DecisionNotes)
		}
		fmt.Fprintln(out, line)
	}
	printGateBenchmarks(out, gate)
	for _, lane := range gate.Unblocks {
		fmt.Fprintf(out, "unblocks: lane %s (%s)\n", lane.DisplayID, lane.Status)
	}
	for i, item := range gate.Items {
		line := fmt.Sprintf("  %2d  %-6s %-11s %s", i+1, item.State, item.Kind, oneLine(item.Text))
		if item.SourceTicketDisplayID != "" {
			line += " [" + item.SourceTicketDisplayID + "]"
		}
		if item.WaiveNote != "" {
			line += " (waived: " + oneLine(item.WaiveNote) + ")"
		}
		fmt.Fprintln(out, line)
	}
	printAcceptance(out, gate)
	if gate.Evidence != "" {
		fmt.Fprintf(out, "evidence:\n%s\n", strings.TrimRight(gate.Evidence, "\n"))
	}
}

const gateItemUsage = `usage: hadron gate item add <gate> [--kind=check|decision|deploy_step] [--ticket=<ticket>] "text"
       hadron gate item done <gate> <item>
       hadron gate item waive <gate> <item> --note="why the gate may pass without it"
       hadron gate item reopen <gate> <item>
(an item is its number in 'hadron gate show <gate>', or its UUID)`

// itemStates maps the item commands to the state each asks for.
var itemStates = map[string]string{"done": "done", "waive": "waived", "reopen": "open"}

func gateItem(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(gateItemUsage)
	}
	if args[0] == "add" {
		return gateItemAdd(c, base, args[1:], out)
	}
	state, known := itemStates[args[0]]
	if !known {
		return fmt.Errorf("unknown gate item command: %s\n%s", args[0], gateItemUsage)
	}
	a, err := parseArgs(args[1:], []string{"note"}, nil)
	if err != nil {
		return err
	}
	note, noted := a.value("note")
	switch {
	case len(a.pos) != 2:
		return errors.New(gateItemUsage)
	case state == "waived" && strings.TrimSpace(note) == "":
		return errors.New(`usage: hadron gate item waive <gate> <item> --note="why the gate may pass without it"`)
	case state != "waived" && noted:
		return errors.New("--note goes with 'gate item waive'")
	}

	gate, err := getGate(c, base, a.pos[0])
	if err != nil {
		return err
	}
	number, item, err := findItem(gate, a.pos[1])
	if err != nil {
		return err
	}
	body := map[string]any{"state": state}
	if state == "waived" {
		body["waive_note"] = note
	}
	data, err := c.Patch(base+"/gate-items/"+seg(item.ID), body)
	if err != nil {
		return err
	}
	changed, err := decodeAs[gateItemView](data, "the item")
	if err != nil {
		return err
	}
	line := fmt.Sprintf("gate %s item %d %s: %s", gate.DisplayID, number, changed.State, oneLine(changed.Text))
	if changed.WaiveNote != "" {
		line += " (note: " + oneLine(changed.WaiveNote) + ")"
	}
	fmt.Fprintln(out, line)
	return nil
}

// findItem finds an item of the gate by its number in the checklist, from 1,
// or by its UUID.
func findItem(gate *gateView, ref string) (int, *gateItemView, error) {
	if n, err := strconv.Atoi(ref); err == nil {
		if n < 1 || n > len(gate.Items) {
			return 0, nil, fmt.Errorf("gate %s has no item %d: it has %d (see: hadron gate show %s)", gate.DisplayID, n, len(gate.Items), gate.DisplayID)
		}
		return n, &gate.Items[n-1], nil
	}
	if _, err := uuid.Parse(ref); err != nil {
		return 0, nil, fmt.Errorf("%q is not an item: expected its number in 'hadron gate show %s', or its UUID", ref, gate.DisplayID)
	}
	for i := range gate.Items {
		if strings.EqualFold(gate.Items[i].ID, ref) {
			return i + 1, &gate.Items[i], nil
		}
	}
	return 0, nil, fmt.Errorf("gate %s has no item %s", gate.DisplayID, ref)
}

func gateItemAdd(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"kind", "ticket"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) < 2 {
		return errors.New(`usage: hadron gate item add <gate> [--kind=check|decision|deploy_step] [--ticket=<ticket>] "text"`)
	}
	body := map[string]any{"text": strings.Join(a.pos[1:], " ")}
	a.setString(body, "kind", "kind")
	a.setString(body, "ticket", "source_ticket")
	data, err := c.Post(base+"/gates/"+seg(a.pos[0])+"/items", body)
	if err != nil {
		return err
	}
	item, err := decodeAs[gateItemView](data, "the item")
	if err != nil {
		return err
	}
	// The item's number is its place in the checklist, which only the gate
	// knows.
	gate, err := getGate(c, base, a.pos[0])
	if err != nil {
		return err
	}
	number, _, err := findItem(gate, item.ID)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "gate %s item %d added (%s, %s): %s\n", gate.DisplayID, number, item.Kind, item.State, oneLine(item.Text))
	return nil
}

func gateSubmit(c *Client, base string, args []string, out io.Writer) error {
	const usage = `usage: hadron gate submit <gate> (--evidence="markdown" | --evidence-file=<path>) [--version=<commit>]`
	a, err := parseArgs(args, []string{"evidence", "evidence-file", "version"}, nil)
	if err != nil {
		return err
	}
	evidence, inline := a.value("evidence")
	path, fromFile := a.value("evidence-file")
	if len(a.pos) != 1 || inline == fromFile {
		return errors.New(usage)
	}
	if fromFile {
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read the evidence: %w", err)
		}
		evidence = string(raw)
	}
	body := map[string]any{"evidence": evidence}
	a.setString(body, "version", "version")
	data, err := c.Post(base+"/gates/"+seg(a.pos[0])+"/submit", body)
	if err != nil {
		return err
	}
	gate, err := decodeAs[gateView](data, "the gate")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "gate %s %s (round %d): lane %s is at its gate, awaiting the owner\n", gate.DisplayID, gate.Status, gate.Round, gate.LaneDisplayID)
	return nil
}

func gateWithdraw(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"reason"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) != 1 {
		return errors.New(`usage: hadron gate withdraw <gate> [--reason="..."]`)
	}
	body := map[string]any{}
	a.setString(body, "reason", "reason")
	data, err := c.Post(base+"/gates/"+seg(a.pos[0])+"/withdraw", body)
	if err != nil {
		return err
	}
	gate, err := decodeAs[gateView](data, "the gate")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "gate %s withdrawn: %s again, lane %s is active\n", gate.DisplayID, gate.Status, gate.LaneDisplayID)
	return nil
}
