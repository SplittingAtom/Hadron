package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const decisionUsage = `usage: hadron decision <command>
  ask <key> "question" (--ticket=<ticket> | --lane=<lane> | --spec=<spec-uuid>) [--option=A --option=B ...]
        [--supersedes=<key>] [--chosen="..." --by=<who> [--note="..."]]
  answer <key> "chosen" --by=<who decided> [--note="..."] [--supersede]
  ls [--status=open|decided|superseded] [--q="text"] [--key=K] [--ticket=<ticket>] [--lane=<lane>] [--spec=<spec-uuid>] [--page=N]`

// decisionView is the part of a decision the CLI prints.
type decisionView struct {
	Key             string   `json:"key"`
	Question        string   `json:"question"`
	Options         []string `json:"options"`
	Status          string   `json:"status"`
	Chosen          string   `json:"chosen"`
	DecidedBy       string   `json:"decided_by"`
	TicketDisplayID string   `json:"ticket_display_id"`
	TicketID        string   `json:"ticket_id"`
	LaneDisplayID   string   `json:"lane_display_id"`
	LaneID          string   `json:"lane_id"`
	SpecID          string   `json:"spec_id"`
}

// target is what the decision is about: a ticket or a lane by display id, or
// a spec.
func (d *decisionView) target() string {
	switch {
	case d.TicketDisplayID != "":
		return d.TicketDisplayID
	case d.LaneDisplayID != "":
		return d.LaneDisplayID
	case d.TicketID != "":
		return d.TicketID
	case d.LaneID != "":
		return d.LaneID
	case d.SpecID != "":
		return "spec " + d.SpecID
	}
	return ""
}

// asked is the question with its options: Keep it? [keep | drop]
func (d *decisionView) asked() string {
	q := oneLine(d.Question)
	if len(d.Options) > 0 {
		q += " [" + strings.Join(d.Options, " | ") + "]"
	}
	return q
}

// answered is the answer and who gave it: keep (by owner)
func (d *decisionView) answered() string {
	return fmt.Sprintf("%s (by %s)", oneLine(d.Chosen), d.DecidedBy)
}

func cmdDecision(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(decisionUsage)
	}
	rest := args[1:]
	switch args[0] {
	case "ask":
		return decisionAsk(c, base, rest, out)
	case "answer":
		return decisionAnswer(c, base, rest, out)
	case "ls":
		return decisionList(c, base, rest, out)
	default:
		return fmt.Errorf("unknown decision command: %s\n%s", args[0], decisionUsage)
	}
}

// decisionAskBody builds the body of POST /decisions. The API checks that
// the decision has exactly one target and says so when it has not.
func decisionAskBody(args []string) (map[string]any, error) {
	a, err := parseArgs(args, []string{"ticket", "lane", "spec", "option", "options", "supersedes", "chosen", "by", "note"}, nil)
	if err != nil {
		return nil, err
	}
	if len(a.pos) < 2 {
		return nil, errors.New(`usage: hadron decision ask <key> "question" (--ticket=<ticket> | --lane=<lane> | --spec=<spec-uuid>) [--option=A --option=B ...] [--supersedes=<key>] [--chosen="..." --by=<who> [--note="..."]]`)
	}
	body := map[string]any{"key": a.pos[0], "question": strings.Join(a.pos[1:], " ")}
	// --option repeats, and keeps an option that holds a comma whole;
	// --options is the short form, split at commas.
	options := append(a.values["option"], splitList(a.values["options"])...)
	if len(options) > 0 {
		body["options"] = options
	}
	a.setString(body, "ticket", "ticket_id")
	a.setString(body, "lane", "lane_id")
	a.setString(body, "spec", "spec_id")
	a.setString(body, "supersedes", "supersedes")
	a.setString(body, "chosen", "chosen")
	a.setString(body, "by", "decided_by")
	a.setString(body, "note", "note")
	return body, nil
}

func decisionAsk(c *Client, base string, args []string, out io.Writer) error {
	body, err := decisionAskBody(args)
	if err != nil {
		return err
	}
	data, err := c.Post(base+"/decisions", body)
	if err != nil {
		return err
	}
	d, err := decodeAs[decisionView](data, "the decision")
	if err != nil {
		return err
	}
	if d.Status == "decided" {
		fmt.Fprintf(out, "decision %s recorded (%s): %s -> %s\n", d.Key, d.target(), d.asked(), d.answered())
		return nil
	}
	fmt.Fprintf(out, "decision %s asked (%s): %s\n", d.Key, d.target(), d.asked())
	return nil
}

func decisionAnswer(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"by", "note"}, []string{"supersede"})
	if err != nil {
		return err
	}
	if len(a.pos) < 2 {
		return errors.New(`usage: hadron decision answer <key> "chosen" --by=<who decided> [--note="..."] [--supersede]`)
	}
	// The API refuses an answer with nobody named as having decided.
	body := map[string]any{"chosen": strings.Join(a.pos[1:], " ")}
	a.setString(body, "by", "decided_by")
	a.setString(body, "note", "note")
	if a.bools["supersede"] {
		body["supersede"] = true
	}
	data, status, err := c.send(http.MethodPost, base+"/decisions/"+seg(a.pos[0])+"/answer", body)
	if err != nil {
		return err
	}
	d, err := decodeAs[decisionView](data, "the decision")
	if err != nil {
		return err
	}
	// 201 is a new record that replaces an earlier answer.
	suffix := ""
	if status == http.StatusCreated {
		suffix = ", replacing the earlier answer"
	}
	fmt.Fprintf(out, "decision %s decided: %s%s\n", d.Key, d.answered(), suffix)
	return nil
}

func decisionList(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"status", "q", "key", "ticket", "lane", "spec", "page"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) > 0 {
		return errors.New(`usage: hadron decision ls [--status=open|decided|superseded] [--q="text"] [--key=K] [--ticket=<ticket>] [--lane=<lane>] [--spec=<spec-uuid>] [--page=N]`)
	}
	data, err := c.Get(base + "/decisions" + a.query("status", "status", "q", "q", "key", "key",
		"ticket", "ticket_id", "lane", "lane_id", "spec", "spec_id", "page", "page"))
	if err != nil {
		return err
	}
	decisions, err := decodeAs[page[decisionView]](data, "the decisions")
	if err != nil {
		return err
	}
	if len(decisions.Items) == 0 {
		fmt.Fprintln(out, "No decisions.")
		return nil
	}
	for i := range decisions.Items {
		fmt.Fprintln(out, decisionLine(&decisions.Items[i]))
	}
	decisions.more(out)
	return nil
}

// decisionLine is a decision on one line of `decision ls`.
func decisionLine(d *decisionView) string {
	line := fmt.Sprintf("%-10s %-10s %-10s %s", d.Key, d.Status, orDash(d.target()), d.asked())
	if d.Chosen != "" {
		line += " -> " + d.answered()
	}
	return line
}
