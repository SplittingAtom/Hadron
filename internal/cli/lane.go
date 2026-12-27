package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const laneUsage = `usage: hadron lane <command>
  new "name" [--goal="..."] [--spec=<spec-uuid>] [--coordinator=<agent-id>] [--requires=<gate>] [--cap=N]
  ls [--status=planned,active,at_gate,closed,abandoned] [--page=N]
  show <lane>
  telemetry <lane>
  edit <lane> [--name="..."] [--goal="..."] [--spec=<spec-uuid>|none] [--cap=N] [--coordinator=<agent-id>] [--requires=<gate>|none]
  start <lane> [--reason="..."]
  next <lane> "what the coordinator does next"
  log <lane> [--kind=note|plan_change|decision] [--reason="..."] [--wave=<wave>] [--decision=<key>] "message"
  log <lane> [--kind=K] [--page=N]        (no message: read the log, newest first)
  close <lane> [--reason="..."]
  close <lane> --abandon --reason="why it will not be finished"
--cap needs an owner key in HADRON_API_KEY: the owner sets agent caps. A new
lane gets the project's default agent cap.`

// laneView is the part of a lane the CLI prints. Waves are present only in
// the answer to GET /lanes/{id}.
type laneView struct {
	DisplayID       string     `json:"display_id"`
	Name            string     `json:"name"`
	Goal            string     `json:"goal"`
	Status          string     `json:"status"`
	AgentCap        int        `json:"agent_cap"`
	Next            string     `json:"next"`
	Coordinator     string     `json:"coordinator"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at"`
	Waves           []waveView `json:"waves"`
	// Gates and RequiresGate are present only in the answer to GET
	// /lanes/{id}: the lane's own gates, and the gate it waits on.
	Gates        []gateView `json:"gates"`
	RequiresGate *gateView  `json:"requires_gate"`
}

type laneLogView struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
	Reason  string    `json:"reason"`
}

func cmdLane(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(laneUsage)
	}
	rest := args[1:]
	switch args[0] {
	case "new":
		return laneNew(c, base, rest, out)
	case "ls":
		return laneList(c, base, rest, out)
	case "show":
		return laneShow(c, base, rest, out)
	case "telemetry":
		return laneTelemetry(c, base, rest, out)
	case "edit":
		return laneEdit(c, base, rest, out)
	case "start":
		return laneTransition(c, base, rest, out, "start")
	case "close":
		return laneTransition(c, base, rest, out, "close")
	case "next":
		return laneNext(c, base, rest, out)
	case "log":
		return laneLog(c, base, rest, out)
	default:
		return fmt.Errorf("unknown lane command: %s\n%s", args[0], laneUsage)
	}
}

func laneNew(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"goal", "spec", "cap", "coordinator", "requires"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) == 0 {
		return errors.New(`usage: hadron lane new "name" [--goal="..."] [--spec=<spec-uuid>] [--coordinator=<agent-id>] [--requires=<gate>] [--cap=N]
  --cap needs an owner key; without it the lane gets the project's default agent cap`)
	}
	body := map[string]any{"name": strings.Join(a.pos, " ")}
	a.setString(body, "goal", "goal")
	a.setString(body, "spec", "spec_id")
	a.setString(body, "coordinator", "coordinator")
	a.setString(body, "requires", "requires_gate_id")
	if err := a.setInt(body, "cap", "agent_cap"); err != nil {
		return err
	}
	data, err := c.Post(base+"/lanes", body)
	if err != nil {
		return err
	}
	lane, err := decodeAs[laneView](data, "the lane")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "lane %s created (%s, cap %d): %s\n", lane.DisplayID, lane.Status, lane.AgentCap, oneLine(lane.Name))
	return nil
}

func laneList(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"status", "page"}, nil)
	if err != nil {
		return err
	}
	data, err := c.Get(base + "/lanes" + a.query("status", "status", "page", "page"))
	if err != nil {
		return err
	}
	lanes, err := decodeAs[page[laneView]](data, "the lanes")
	if err != nil {
		return err
	}
	if len(lanes.Items) == 0 {
		fmt.Fprintln(out, "No lanes.")
		return nil
	}
	for _, lane := range lanes.Items {
		fmt.Fprintln(out, laneLine(lane))
	}
	lanes.more(out)
	return nil
}

// laneLine is a lane on one line of `lane ls`.
func laneLine(lane laneView) string {
	line := fmt.Sprintf("%-10s %-9s cap %-2d %s", lane.DisplayID, lane.Status, lane.AgentCap, oneLine(lane.Name))
	if lane.Next != "" {
		line += "  | next: " + oneLine(lane.Next)
	}
	return line
}

func laneShow(c *Client, base string, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: hadron lane show <lane>")
	}
	data, err := c.Get(base + "/lanes/" + seg(args[0]))
	if err != nil {
		return err
	}
	lane, err := decodeAs[laneView](data, "the lane")
	if err != nil {
		return err
	}
	printLane(out, lane)
	return nil
}

// printLane prints a lane with its waves and their tickets in rank order.
func printLane(out io.Writer, lane *laneView) {
	detail := fmt.Sprintf("cap %d", lane.AgentCap)
	if lane.Coordinator != "" {
		detail += ", coordinator " + lane.Coordinator
	}
	fmt.Fprintf(out, "lane %s %s (%s): %s\n", lane.DisplayID, lane.Status, detail, oneLine(lane.Name))
	if lane.Goal != "" {
		fmt.Fprintf(out, "goal: %s\n", oneLine(lane.Goal))
	}
	if lane.Next != "" {
		fmt.Fprintf(out, "next: %s\n", oneLine(lane.Next))
	}
	if lane.LastHeartbeatAt != nil {
		fmt.Fprintf(out, "heartbeat: %s\n", clock(*lane.LastHeartbeatAt))
	}
	if gate := lane.RequiresGate; gate != nil {
		fmt.Fprintf(out, "requires: gate %s (%s): %s\n", gate.DisplayID, gate.Status, oneLine(gate.Title))
	}
	for i := range lane.Gates {
		gate := &lane.Gates[i]
		fmt.Fprintf(out, "gate %s %s (round %d, %s): %s\n", gate.DisplayID, gate.Status, gate.Round, itemCount(gate), oneLine(gate.Title))
	}
	if len(lane.Waves) == 0 {
		fmt.Fprintln(out, "no waves")
	}
	for _, wave := range lane.Waves {
		fmt.Fprintf(out, "wave %s %s%s: %s\n", wave.DisplayID, wave.Status, quotedName(wave.Name), ticketCount(len(wave.Tickets)))
		for _, t := range wave.Tickets {
			fmt.Fprintf(out, "  %2d  %-9s %-12s %s\n", t.Position, orDash(t.DisplayID), t.Status, oneLine(t.Title))
		}
	}
}

func laneEdit(c *Client, base string, args []string, out io.Writer) error {
	const usage = `usage: hadron lane edit <lane> [--name="..."] [--goal="..."] [--spec=<spec-uuid>|none] [--coordinator=<agent-id>] [--requires=<gate>|none] [--cap=N]
  --cap needs an owner key`
	a, err := parseArgs(args, []string{"name", "goal", "spec", "cap", "coordinator", "requires"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) != 1 {
		return errors.New(usage)
	}
	body := map[string]any{}
	a.setString(body, "name", "name")
	a.setString(body, "goal", "goal")
	a.setString(body, "coordinator", "coordinator")
	if spec, ok := a.value("spec"); ok {
		body["spec_id"] = spec
		if spec == "none" {
			body["spec_id"] = nil
		}
	}
	if gate, ok := a.value("requires"); ok {
		body["requires_gate_id"] = gate
		if gate == "none" {
			body["requires_gate_id"] = nil
		}
	}
	if err := a.setInt(body, "cap", "agent_cap"); err != nil {
		return err
	}
	if len(body) == 0 {
		return errors.New("nothing to change; " + usage)
	}
	data, err := c.Patch(base+"/lanes/"+seg(a.pos[0]), body)
	if err != nil {
		return err
	}
	lane, err := decodeAs[laneView](data, "the lane")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "lane %s updated (%s, cap %d): %s\n", lane.DisplayID, lane.Status, lane.AgentCap, oneLine(lane.Name))
	return nil
}

// laneTransition is `lane start` and `lane close`. Start moves the lane to
// active. Close moves it to closed, or with --abandon to abandoned, which
// needs --reason. The API refuses either while the lane has an open wave or a
// running run or deploy, and says what is in the way.
func laneTransition(c *Client, base string, args []string, out io.Writer, verb string) error {
	var flags []string
	usage := "usage: hadron lane start <lane> [--reason=\"...\"]"
	if verb == "close" {
		flags = []string{"abandon"}
		usage = "usage: hadron lane close <lane> [--reason=\"...\"]   (or --abandon --reason=\"why it will not be finished\")"
	}
	a, err := parseArgs(args, []string{"reason"}, flags)
	if err != nil {
		return err
	}
	if len(a.pos) != 1 {
		return errors.New(usage)
	}
	status := "active"
	if verb == "close" {
		status = "closed"
		if a.bools["abandon"] {
			status = "abandoned"
		}
	}
	body := map[string]any{"status": status}
	a.setString(body, "reason", "reason")
	data, err := c.Post(base+"/lanes/"+seg(a.pos[0])+"/transition", body)
	if err != nil {
		return err
	}
	lane, err := decodeAs[laneView](data, "the lane")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "lane %s %s\n", lane.DisplayID, lane.Status)
	return nil
}

func laneNext(c *Client, base string, args []string, out io.Writer) error {
	if len(args) < 2 {
		return errors.New(`usage: hadron lane next <lane> "what the coordinator does next"`)
	}
	data, err := c.Post(base+"/lanes/"+seg(args[0])+"/next", map[string]any{"next": strings.Join(args[1:], " ")})
	if err != nil {
		return err
	}
	lane, err := decodeAs[laneView](data, "the lane")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "lane %s next: %s\n", lane.DisplayID, oneLine(lane.Next))
	return nil
}

// laneLog appends to a lane's log, or with no message reads it.
func laneLog(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"kind", "reason", "wave", "decision", "page"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) == 0 {
		return errors.New(`usage: hadron lane log <lane> [--kind=note|plan_change|decision] [--reason="..."] [--wave=<wave>] [--decision=<key>] "message"`)
	}
	path := base + "/lanes/" + seg(a.pos[0]) + "/log"

	if len(a.pos) == 1 {
		data, err := c.Get(path + a.query("kind", "kind", "page", "page"))
		if err != nil {
			return err
		}
		entries, err := decodeAs[page[laneLogView]](data, "the lane's log")
		if err != nil {
			return err
		}
		if len(entries.Items) == 0 {
			fmt.Fprintln(out, "No log entries.")
			return nil
		}
		for _, e := range entries.Items {
			fmt.Fprintln(out, laneLogLine(e))
		}
		entries.more(out)
		return nil
	}

	// The API checks the kind and says what a plan_change or a decision
	// entry still needs.
	body := map[string]any{"message": strings.Join(a.pos[1:], " ")}
	a.setString(body, "kind", "kind")
	a.setString(body, "reason", "reason")
	a.setString(body, "wave", "wave")
	a.setString(body, "decision", "decision_id")
	data, err := c.Post(path, body)
	if err != nil {
		return err
	}
	entry, err := decodeAs[laneLogView](data, "the log entry")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "lane %s log: %s recorded\n", refName(a.pos[0]), entry.Kind)
	return nil
}

// laneLogLine is a log entry on one line of `lane log`.
func laneLogLine(e laneLogView) string {
	line := fmt.Sprintf("%s  %-12s %s", clock(e.At), e.Kind, oneLine(e.Message))
	if e.Reason != "" {
		line += " (reason: " + oneLine(e.Reason) + ")"
	}
	return line
}

// cmdHeartbeat is `hadron hb <lane>`: the coordinator is alive, for a wait
// in which it writes nothing else.
func cmdHeartbeat(c *Client, base string, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: hadron hb <lane>")
	}
	data, err := c.Post(base+"/lanes/"+seg(args[0])+"/heartbeat", nil)
	if err != nil {
		return err
	}
	lane, err := decodeAs[laneView](data, "the lane")
	if err != nil {
		return err
	}
	at := "recorded"
	if lane.LastHeartbeatAt != nil {
		at = clock(*lane.LastHeartbeatAt)
	}
	fmt.Fprintf(out, "lane %s heartbeat %s\n", lane.DisplayID, at)
	return nil
}
