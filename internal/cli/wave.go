package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
)

const waveUsage = `usage: hadron wave <command>
  plan <lane> ["name"] [--tickets=T1,T2,... [--reason="..."]]
  set <wave> <ticket>... --reason="why the plan changed"      (the whole wave, in rank order)
  set <wave> --empty --reason="..."
  rename <wave> "name"
  start <wave> [--reason="..."]                               (its lane must be active)
  merged <wave> [--reason="..."]                              (each ticket merged, done or cancelled)
  close <wave> [--reason="..."]                               (each ticket done or cancelled)
  cancel <wave> --reason="why its work will not be done"`

// plannedReason is the reason `wave plan --tickets` gives for the wave's
// first membership when the caller gives none. The API needs one for every
// membership change.
const plannedReason = "Planned with the wave"

// waveView is the part of a wave the CLI prints.
type waveView struct {
	DisplayID string           `json:"display_id"`
	Name      string           `json:"name"`
	Status    string           `json:"status"`
	Tickets   []waveTicketView `json:"tickets"`
}

type waveTicketView struct {
	TicketID  string `json:"ticket_id"`
	DisplayID string `json:"display_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Position  int    `json:"position"`
}

// waveVerbs maps the transition commands to the status each asks for. The
// API's flow is planned -> active -> merged -> deployed -> closed, with
// cancelled from planned or active; deployed is reached by a deploy that
// succeeded (hadron deploy finish). The API refuses a move the wave's work
// does not bear out, and a cancel without a reason, in its own words.
var waveVerbs = map[string]string{
	"start":  "active",
	"merged": "merged",
	"close":  "closed",
	"cancel": "cancelled",
}

func cmdWave(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(waveUsage)
	}
	rest := args[1:]
	switch args[0] {
	case "plan":
		return wavePlan(c, base, rest, out)
	case "set":
		return waveSet(c, base, rest, out)
	case "rename":
		return waveRename(c, base, rest, out)
	case "start", "merged", "close", "cancel":
		return waveTransition(c, base, rest, out, args[0])
	default:
		return fmt.Errorf("unknown wave command: %s\n%s", args[0], waveUsage)
	}
}

// wavePlan adds a planned wave at the end of a lane. With --tickets it then
// sets the wave's tickets, which is a second call: if that one is refused
// the wave exists and is empty, and the error says so.
func wavePlan(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"tickets", "reason"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) == 0 {
		return errors.New(`usage: hadron wave plan <lane> ["name"] [--tickets=T1,T2,... [--reason="..."]]`)
	}
	tickets := splitList(a.values["tickets"])
	if _, given := a.value("reason"); given && len(tickets) == 0 {
		return errors.New("--reason goes with --tickets: a wave planned empty has no membership change to explain")
	}

	body := map[string]any{}
	if name := strings.Join(a.pos[1:], " "); name != "" {
		body["name"] = name
	}
	data, err := c.Post(base+"/lanes/"+seg(a.pos[0])+"/waves", body)
	if err != nil {
		return err
	}
	wave, err := decodeAs[waveView](data, "the wave")
	if err != nil {
		return err
	}
	if len(tickets) > 0 {
		reason := plannedReason
		if v, ok := a.value("reason"); ok {
			reason = v
		}
		set, err := putWaveTickets(c, base, wave.DisplayID, tickets, reason)
		if err != nil {
			return fmt.Errorf("wave %s is planned, but its tickets were not set: %w", wave.DisplayID, err)
		}
		wave.Tickets = set.Tickets
	}
	fmt.Fprintf(out, "wave %s planned%s: %s\n", wave.DisplayID, quotedName(wave.Name), ticketList(wave.Tickets))
	return nil
}

func putWaveTickets(c *Client, base, wave string, tickets []string, reason string) (*waveView, error) {
	if tickets == nil {
		tickets = []string{}
	}
	data, err := c.Put(base+"/waves/"+seg(wave)+"/tickets", map[string]any{"tickets": tickets, "reason": reason})
	if err != nil {
		return nil, err
	}
	return decodeAs[waveView](data, "the wave")
}

// waveSet replaces a wave's tickets with the ones named, in the order given.
// A ticket left out leaves the wave, so emptying it has to be asked for.
func waveSet(c *Client, base string, args []string, out io.Writer) error {
	const usage = `usage: hadron wave set <wave> <ticket>... --reason="why the plan changed"   (or --empty for no tickets)`
	a, err := parseArgs(args, []string{"reason"}, []string{"empty"})
	if err != nil {
		return err
	}
	if len(a.pos) == 0 {
		return errors.New(usage)
	}
	tickets := splitList(a.pos[1:])
	switch {
	case len(tickets) == 0 && !a.bools["empty"]:
		return errors.New("no tickets named: the list replaces the whole wave; pass --empty to take every ticket out\n" + usage)
	case len(tickets) > 0 && a.bools["empty"]:
		return errors.New("--empty and tickets together; " + usage)
	}
	// The API refuses a missing reason in its own words.
	reason, _ := a.value("reason")
	wave, err := putWaveTickets(c, base, a.pos[0], tickets, reason)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "wave %s set: %s\n", wave.DisplayID, ticketList(wave.Tickets))
	return nil
}

func waveRename(c *Client, base string, args []string, out io.Writer) error {
	if len(args) < 2 {
		return errors.New(`usage: hadron wave rename <wave> "name"`)
	}
	data, err := c.Patch(base+"/waves/"+seg(args[0]), map[string]any{"name": strings.Join(args[1:], " ")})
	if err != nil {
		return err
	}
	wave, err := decodeAs[waveView](data, "the wave")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "wave %s renamed%s\n", wave.DisplayID, quotedName(wave.Name))
	return nil
}

func waveTransition(c *Client, base string, args []string, out io.Writer, verb string) error {
	a, err := parseArgs(args, []string{"reason"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) != 1 {
		if verb == "cancel" {
			return errors.New(`usage: hadron wave cancel <wave> --reason="why its work will not be done"`)
		}
		return fmt.Errorf("usage: hadron wave %s <wave> [--reason=\"...\"]", verb)
	}
	body := map[string]any{"status": waveVerbs[verb]}
	a.setString(body, "reason", "reason")
	data, err := c.Post(base+"/waves/"+seg(a.pos[0])+"/transition", body)
	if err != nil {
		return err
	}
	wave, err := decodeAs[waveView](data, "the wave")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "wave %s %s\n", wave.DisplayID, wave.Status)
	return nil
}

// splitList reads tickets given as separate arguments, comma-separated, or
// both.
func splitList(values []string) []string {
	var out []string
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// quotedName is a wave's name as it follows the wave's id, or nothing.
func quotedName(name string) string {
	if name == "" {
		return ""
	}
	return fmt.Sprintf(" %q", oneLine(name))
}

func ticketCount(n int) string {
	if n == 1 {
		return "1 ticket"
	}
	return fmt.Sprintf("%d tickets", n)
}

// ticketList is a wave's tickets on one line, in rank order.
func ticketList(tickets []waveTicketView) string {
	if len(tickets) == 0 {
		return "0 tickets"
	}
	names := make([]string, len(tickets))
	for i, t := range tickets {
		names[i] = t.DisplayID
		if names[i] == "" {
			names[i] = t.TicketID
		}
	}
	return ticketCount(len(tickets)) + " (" + strings.Join(names, ", ") + ")"
}
