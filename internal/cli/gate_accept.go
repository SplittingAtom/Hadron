package cli

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const gateAcceptUsage = `usage: hadron gate accept add <gate> --expect="what they should see" [--url=<address>] [--ticket=<ticket>] "what a person does"
       hadron gate accept remove <gate> <item>
(an item is its number in 'hadron gate show <gate>', or its UUID)`

// acceptanceView is the part of a user acceptance list the CLI prints.
type acceptanceView struct {
	Total    int                  `json:"total"`
	Passed   int                  `json:"passed"`
	Failed   int                  `json:"failed"`
	Skipped  int                  `json:"skipped"`
	Unmarked int                  `json:"unmarked"`
	Items    []acceptanceItemView `json:"items"`
}

type acceptanceItemView struct {
	ID       string              `json:"id"`
	Step     string              `json:"step"`
	Expect   string              `json:"expect"`
	URL      string              `json:"url"`
	Mark     *acceptanceMarkView `json:"mark"`
	Previous *acceptanceMarkView `json:"previous"`
}

type acceptanceMarkView struct {
	Result   string `json:"result"`
	Note     string `json:"note"`
	MarkedBy string `json:"marked_by"`
}

func (m *acceptanceMarkView) String() string {
	text := m.Result + " by " + orDash(m.MarkedBy)
	if m.Note != "" {
		text += ": " + oneLine(m.Note)
	}
	return text
}

func printAcceptance(out io.Writer, gate *gateView) {
	a := gate.Acceptance
	if a.Total == 0 {
		return
	}
	fmt.Fprintf(out, "user acceptance: %d of %d passed, %d failed, %d skipped, %d not marked\n", a.Passed, a.Total, a.Failed, a.Skipped, a.Unmarked)
	for i, item := range a.Items {
		line := fmt.Sprintf("  %2d  %s -> %s", i+1, oneLine(item.Step), oneLine(item.Expect))
		if item.URL != "" {
			line += " <" + item.URL + ">"
		}
		switch {
		case item.Mark != nil:
			line += " (" + item.Mark.String() + ")"
		case item.Previous != nil:
			line += " (not marked; before: " + item.Previous.String() + ")"
		}
		fmt.Fprintln(out, line)
	}
}

func gateAccept(c *Client, base string, args []string, out io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "add":
			return gateAcceptAdd(c, base, args[1:], out)
		case "remove":
			return gateAcceptRemove(c, base, args[1:], out)
		case "pass", "fail", "skip", "mark":
			return errors.New("a person marks what they tried, in the web UI: there is no command for it")
		}
	}
	return errors.New(gateAcceptUsage)
}

func gateAcceptAdd(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"expect", "url", "ticket"}, nil)
	if err != nil {
		return err
	}
	if expect, _ := a.value("expect"); len(a.pos) < 2 || strings.TrimSpace(expect) == "" {
		return errors.New(gateAcceptUsage)
	}
	body := map[string]any{"step": strings.Join(a.pos[1:], " ")}
	a.setString(body, "expect", "expect")
	a.setString(body, "url", "url")
	a.setString(body, "ticket", "source_ticket")
	data, err := c.Post(base+"/gates/"+seg(a.pos[0])+"/acceptance", body)
	if err != nil {
		return err
	}
	item, err := decodeAs[acceptanceItemView](data, "the item")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "user acceptance item added to gate %s: %s -> %s\n", a.pos[0], oneLine(item.Step), oneLine(item.Expect))
	return nil
}

func gateAcceptRemove(c *Client, base string, args []string, out io.Writer) error {
	if len(args) != 2 {
		return errors.New(gateAcceptUsage)
	}
	gate, err := getGate(c, base, args[0])
	if err != nil {
		return err
	}
	item, err := findAcceptance(gate, args[1])
	if err != nil {
		return err
	}
	if err := c.Delete(base + "/gate-acceptance/" + seg(item.ID)); err != nil {
		return err
	}
	fmt.Fprintf(out, "user acceptance item removed from gate %s: %s\n", gate.DisplayID, oneLine(item.Step))
	return nil
}

// findAcceptance finds an item of the gate's list by its number, from 1, or
// by its UUID.
func findAcceptance(gate *gateView, ref string) (*acceptanceItemView, error) {
	items := gate.Acceptance.Items
	if n, err := strconv.Atoi(ref); err == nil && n >= 1 && n <= len(items) {
		return &items[n-1], nil
	}
	if _, err := uuid.Parse(ref); err == nil {
		for i := range items {
			if strings.EqualFold(items[i].ID, ref) {
				return &items[i], nil
			}
		}
	}
	return nil, fmt.Errorf("gate %s has no user acceptance item %q: it has %d (see: hadron gate show %s)", gate.DisplayID, ref, len(items), gate.DisplayID)
}
