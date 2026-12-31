package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

func Run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}

	client, err := NewClient()
	if err != nil {
		return err
	}

	slug := projectSlug()
	if slug == "" {
		return fmt.Errorf("HADRON_PROJECT environment variable is required")
	}

	base := fmt.Sprintf("/api/v1/projects/%s", slug)

	switch args[0] {
	case "ignite":
		return cmdIgnite(client, base)
	case "next":
		return cmdNext(client, base, args[1:])
	case "claim":
		return cmdClaim(client, base, args[1:])
	case "spec":
		return cmdSpec(client, base, args[1:])
	case "note":
		return cmdNote(client, base, args[1:])
	case "criterion":
		return cmdCriterion(client, base, args[1:])
	case "cost":
		return cmdCost(client, base, args[1:])
	case "done":
		return cmdDone(client, base, args[1:])
	case "log":
		return cmdLog(client, base, args[1:])
	case "close":
		return cmdClose(client, base, args[1:], ghReader{}, os.Stdout)
	case "reopen":
		return cmdReopen(client, base, args[1:])
	case "tickets":
		return cmdTickets(client, base, args[1:])
	case "search":
		return cmdSearch(client, base, args[1:])
	case "link":
		return cmdLink(client, base, args[1:])
	case "unlink":
		return cmdUnlink(client, base, args[1:])
	case "block":
		return cmdBlock(client, base, args[1:])
	case "unblock":
		return cmdUnblock(client, base, args[1:])
	case "remember":
		return cmdRemember(client, base, args[1:])
	case "memories":
		return cmdMemories(client, base)
	case "forget":
		return cmdForget(client, base, args[1:])
	case "ticket":
		return cmdTicket(client, base, args[1:])
	case "lane":
		return cmdLane(client, base, args[1:], os.Stdout)
	case "wave":
		return cmdWave(client, base, args[1:], os.Stdout)
	case "gate":
		return cmdGate(client, base, args[1:], os.Stdout)
	case "run":
		return cmdRun(client, base, args[1:], os.Stdout)
	case "deploy":
		return cmdDeploy(client, base, args[1:], os.Stdout)
	case "event":
		return cmdEvent(client, base, args[1:], os.Stdout)
	case "hb":
		return cmdHeartbeat(client, base, args[1:], os.Stdout)
	case "decision":
		return cmdDecision(client, base, args[1:], os.Stdout)
	case "keys":
		return cmdKeys(client, base, args[1:], os.Stdout)
	case "settings":
		return cmdSettings(client, base, args[1:], os.Stdout)
	default:
		return fmt.Errorf("unknown command: %s", args[0])
	}
}

func printUsage() {
	fmt.Println(`Hadron CLI - AI Agent Work Management

Usage: hadron <command> [args]

Server commands:
  serve                     Start the API server
  migrate <up|down|status>  Run database migrations; down reverses one (see: hadron migrate)
  keys create               Create an API key on the server, such as a project's first owner key
  admin recover <email>     Make one person a Hadron Admin for an hour; on the server (see: hadron admin)
  github-sync               One pass of the GitHub sync: record pull requests as events (see: hadron github-sync --help)
  project export|import     Move a project between instances, on the database (see: hadron project)
  version                   Print the build's version and commit

Client commands (require HADRON_API_URL, HADRON_API_KEY, HADRON_PROJECT):
  ignite                            Session briefing: your work, ready queue, recent activity
  next [--type=T] [--priority=P]   Get next ready ticket
  claim <ticket-id>                 Claim a ticket
  spec <spec-id>                    Read a spec
  ticket <ticket-id>                Read a ticket
  tickets [--status=S]              List tickets
  search "query" [--limit=N]        Search tickets by similarity (dup check before creating)
  link <tid> <duplicates|supersedes|related> <target-tid>    Link two tickets
  unlink <tid> <type> <target-tid>  Remove a ticket link
  block <blocker-tid> <blocked-tid>   The second ticket cannot start until the first is finished
  unblock <blocker-tid> <blocked-tid> Remove that dependency
  remember "insight"                Store a durable project memory (shown by ignite)
  memories                          List project memories with IDs
  forget <memory-id>                Delete a project memory
  note <ticket-id> "message"        Post agent notes
  criterion <tid> <cid> <pass|fail> ["notes"]  Report criterion
  cost <ticket-id> --tokens-in=N --tokens-out=N --dollars=N [--model=M] [--measured]
  done <ticket-id> --summary="..." [--branch=B] [--pr=URL] [--commit=SHA] [--verified="..."]  Mark ticket complete
  close <ticket-id>... [--pr <n>]   Close tickets from their merged pull request (needs gh)
  reopen <ticket-id> --reason="..." Return a done or cancelled ticket to ready (needs an owner key)
  keys ls                           List the project's API keys: role, label, MCP tool set
  keys set <name> --tools=<set>     The MCP tools a key sees: reader, core, planner or coordinator
  settings set <setting> <value>    Change a project setting (see: hadron settings).
                                    default-agent-cap <N>, the agent cap of lanes created
                                    from now on, needs an owner key
  log <ticket-id> [--kind=K] "message"
                                    Append execution log entry; kind is info (default),
                                    warning, decision, queue_drop or flake

Lanes, waves, runs and events (a lane is CODE-Ln, a wave CODE-Ln-Wm, a run its UUID):
  lane new "name" [--goal=G] [--spec=UUID] [--coordinator=ID] [--requires=GATE] [--cap=N]
                                    Plan a lane. Its agent cap is the project's default;
                                    --cap needs an owner key
  lane ls [--status=S]              List lanes
  lane show <lane>                  A lane with its waves and their tickets in rank order
  lane telemetry <lane>             Progress, median lead time, cost, running agents against the cap, stale or not
  lane edit <lane> [--name=N] [--goal=G] [--spec=UUID|none] [--cap=N] [--coordinator=ID] [--requires=GATE|none]
                                    Change a lane; --cap needs an owner key. --requires names the
                                    gate that must be approved before the lane starts
  lane start <lane>                 planned -> active; a wave starts only in an active lane
  lane next <lane> "text"           Say what the coordinator does next
  lane log <lane> [--kind=note|plan_change|decision] [--reason=R] [--wave=W] [--decision=KEY] "message"
                                    Append to the lane log; with no message, read it
  lane close <lane> [--reason=R]    -> closed: every wave closed or cancelled, no run or deploy running,
                                    no open decision. A lane with a gate closes by its approval instead
  lane close <lane> --abandon --reason=R
                                    -> abandoned, with the reason; waves, runs and deploys as for closed
  wave plan <lane> ["name"] [--tickets=T1,T2 [--reason=R]]
                                    Add a planned wave at the end of the lane
  wave set <wave> <ticket>... --reason="..."
                                    Replace the wave's tickets, in rank order (--empty for none)
  wave rename <wave> "name"
  wave start|merged|close <wave> [--reason=R]
                                    planned -> active -> merged -> closed. merged needs each ticket
                                    merged (or done, or cancelled); close needs each done or cancelled
  wave cancel <wave> --reason=R     From planned or active, with the reason; no run of it running
  deploy start <wave> --env=E [--version=V] [--commit=SHA] [--notes=N]
                                    Record that a merged wave is being deployed; prints the deploy's id
  deploy finish <deploy|wave> <succeeded|failed|rolled_back> [--browser-passed=N] [--browser-failed=N]
            [--notes=N] [--env=E]   succeeded moves a merged wave to deployed and writes its tickets' deployed events
  deploy ls <lane|wave> [--status=S]
  deploy show <deploy>
  gate new <lane> "title"           Open the lane's gate (a gate is CODE-Ln-Gm)
  gate show <gate>                  A gate with its checklist, its last decision and its evidence
  gate item add <gate> [--kind=check|decision|deploy_step] [--ticket=T] "text"
  gate item done|reopen <gate> <item>
  gate item waive <gate> <item> --note="why"
                                    An item is its number in 'gate show', or its UUID
  gate accept add <gate> --expect="what they should see" [--url=U] [--ticket=T] "what a person does"
  gate accept remove <gate> <item>
                                    What a person tries before the gate is approved. Only a
                                    person marks it, in the web UI
  gate submit <gate> (--evidence="markdown" | --evidence-file=PATH)
                                    Ask the owner to decide; refused while an item is open
  gate withdraw <gate> [--reason=R] Take a submission back before the owner decides
                                    Deciding a gate (approve or reject) needs an owner key and is
                                    done by the owner: there is no command for it
  run start [<ticket>] [--lane=L] [--wave=W] [--role=R] [--model=M] [--label=L] [--branch=B]
            [--worktree=P] [--resumed-from=RUN] [--parent=RUN] [--measured]
                                    Record the launch of a sub-agent; prints the run's id
  run end <run> <succeeded|failed|abandoned> [--outcome=O] [--tokens-in=N] [--tokens-out=N]
            [--dollars=N] [--model=M] [--measured]
  run update <run> [--tokens-in=N] [--tokens-out=N] [--dollars=N] [--model=M] [--label=L] ...
                                    Replace a run's figures so far, or correct an ended run
  run ls [--status=S] [--lane=L] [--wave=W] [--ticket=T]
  event <ticket> <type> key=value ...  [--at=TIME] [--source=S] [--run=RUN]
                                    Record a milestone event (see: hadron event); with no type, list them
  hb <lane>                         Heartbeat: the lane's coordinator is alive
  decision ask <key> "question" (--ticket=T | --lane=L | --spec=UUID) [--option=A --option=B]
  decision answer <key> "chosen" --by=WHO [--note=N] [--supersede]
  decision ls [--status=open|decided|superseded] [--q=TEXT] [--ticket=T] [--lane=L]`)
}

func cmdIgnite(c *Client, base string) error {
	hostname, _ := os.Hostname()
	data, err := c.Get(base + "/ignite?agent=" + url.QueryEscape("claude-code-"+hostname))
	if err != nil {
		return err
	}

	var resp struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || resp.Content == "" {
		return printJSON(data)
	}
	fmt.Println(resp.Content)
	return nil
}

func cmdNext(c *Client, base string, args []string) error {
	query := ""
	params := parseFlags(args)
	var parts []string
	if v, ok := params["type"]; ok {
		parts = append(parts, "type="+v)
	}
	if v, ok := params["priority"]; ok {
		parts = append(parts, "priority="+v)
	}
	if len(parts) > 0 {
		query = "?" + strings.Join(parts, "&")
	}

	data, err := c.Get(base + "/tickets/next" + query)
	if err != nil {
		return err
	}

	return printTicketSummary(data)
}

func cmdClaim(c *Client, base string, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hadron claim <ticket-id>")
	}

	agentID, _ := os.Hostname()
	data, err := c.Post(base+"/tickets/"+args[0]+"/claim", map[string]string{
		"agent_id":       "claude-code-" + agentID,
		"agent_provider": "claude-code",
	})
	if err != nil {
		return err
	}

	return printTicketSummary(data)
}

func cmdSpec(c *Client, base string, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hadron spec <spec-id>")
	}

	data, err := c.Get(base + "/specs/" + args[0])
	if err != nil {
		return err
	}

	return printJSON(data)
}

func cmdTicket(c *Client, base string, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hadron ticket <ticket-id>")
	}

	data, err := c.Get(base + "/tickets/" + args[0])
	if err != nil {
		return err
	}

	return printJSON(data)
}

func cmdTickets(c *Client, base string, args []string) error {
	query := ""
	params := parseFlags(args)
	if v, ok := params["status"]; ok {
		query = "?status=" + v
	}

	data, err := c.Get(base + "/tickets" + query)
	if err != nil {
		return err
	}

	var resp struct {
		Items []struct {
			ID         string `json:"id"`
			DisplayID  string `json:"display_id"`
			Title      string `json:"title"`
			Status     string `json:"status"`
			TicketType string `json:"ticket_type"`
			Priority   string `json:"priority"`
			AssignedTo string `json:"assigned_to"`
		} `json:"items"`
		Pagination struct {
			Total int `json:"total"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return printJSON(data)
	}

	fmt.Printf("Tickets (%d total):\n", resp.Pagination.Total)
	for _, t := range resp.Items {
		assigned := ""
		if t.AssignedTo != "" {
			assigned = " -> " + t.AssignedTo
		}
		id := t.DisplayID
		if id == "" {
			id = t.ID[:8]
		}
		fmt.Printf("  %-8s  [%s] %s  (%s/%s)%s\n", id, t.Status, t.Title, t.TicketType, t.Priority, assigned)
	}
	return nil
}

func cmdNote(c *Client, base string, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: hadron note <ticket-id> \"message\"")
	}

	_, err := c.Post(base+"/tickets/"+args[0]+"/notes", map[string]string{
		"notes": strings.Join(args[1:], " "),
	})
	if err != nil {
		return err
	}

	fmt.Println("Notes updated.")
	return nil
}

func cmdCriterion(c *Client, base string, args []string) error {
	if len(args) < 3 {
		return fmt.Errorf("usage: hadron criterion <ticket-id> <criterion-id> <pass|fail> [\"notes\"]")
	}

	passed := args[2] == "pass" || args[2] == "true"
	body := map[string]any{
		"passed": passed,
	}
	if len(args) > 3 {
		body["notes"] = strings.Join(args[3:], " ")
	}

	_, err := c.Post(base+"/tickets/"+args[0]+"/criteria/"+args[1], body)
	if err != nil {
		return err
	}

	result := "PASSED"
	if !passed {
		result = "FAILED"
	}
	fmt.Printf("Criterion %s: %s\n", args[1], result)
	return nil
}

// costBody builds a cost report from the flags of `hadron cost`. --measured
// says the figures are measured usage; without it the server counts the
// report as an estimate. --estimated says so explicitly.
func costBody(args []string) map[string]any {
	params := parseFlags(args)
	body := map[string]any{}
	for _, arg := range args {
		if arg == "--estimated" {
			body["estimated"] = true
		}
		if arg == "--measured" {
			body["estimated"] = false
		}
	}
	if v, ok := params["estimated"]; ok {
		body["estimated"] = v == "true"
	}

	if v, ok := params["tokens-in"]; ok {
		var n int64
		fmt.Sscanf(v, "%d", &n)
		body["tokens_in"] = n
	}
	if v, ok := params["tokens-out"]; ok {
		var n int64
		fmt.Sscanf(v, "%d", &n)
		body["tokens_out"] = n
	}
	if v, ok := params["dollars"]; ok {
		var f float64
		fmt.Sscanf(v, "%f", &f)
		body["dollars"] = f
	}
	if v, ok := params["model"]; ok {
		body["model"] = v
	}
	return body
}

func cmdCost(c *Client, base string, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hadron cost <ticket-id> --tokens-in=N --tokens-out=N --dollars=N [--model=M] [--measured]")
	}

	data, err := c.Post(base+"/tickets/"+args[0]+"/cost", costBody(args[1:]))
	if err != nil {
		return err
	}

	// A report adds to the ticket's total, so say what the total now is.
	var result struct {
		Cost *ticketCost `json:"cost"`
	}
	if json.Unmarshal(data, &result) == nil && result.Cost != nil {
		fmt.Printf("Cost added. Ticket total: %s\n", result.Cost)
		return nil
	}
	fmt.Println("Cost reported.")
	return nil
}

// ticketCost is a ticket's cost as the API returns it: the total, and how
// much of it was measured and how much estimated.
type ticketCost struct {
	Dollars  float64 `json:"dollars"`
	Measured struct {
		Dollars float64 `json:"dollars"`
	} `json:"measured"`
	Estimated struct {
		Dollars float64 `json:"dollars"`
	} `json:"estimated"`
}

func (c *ticketCost) String() string {
	return fmt.Sprintf("$%.2f ($%.2f measured, $%.2f estimated)", c.Dollars, c.Measured.Dollars, c.Estimated.Dollars)
}

func cmdDone(c *Client, base string, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hadron done <ticket-id> --summary=\"what was done\" [--branch=B] [--pr=URL] [--commit=SHA] [--verified=\"how it was verified\"]")
	}

	params := parseFlags(args[1:])
	if params["summary"] == "" {
		return fmt.Errorf("--summary is required: completing a ticket is an explicit claim — describe what was done")
	}

	body := map[string]string{
		"summary": params["summary"],
	}
	if v, ok := params["branch"]; ok {
		body["branch"] = v
	}
	if v, ok := params["pr"]; ok {
		body["pr_url"] = v
	}
	if v, ok := params["commit"]; ok {
		body["commit_sha"] = v
	}
	if v, ok := params["verified"]; ok {
		body["verification"] = v
	}

	data, err := c.Post(base+"/tickets/"+args[0]+"/complete", body)
	if err != nil {
		return err
	}

	return printTicketSummary(data)
}

func cmdLink(c *Client, base string, args []string) error {
	if len(args) < 3 {
		return fmt.Errorf("usage: hadron link <ticket-id> <duplicates|supersedes|related> <target-ticket-id>")
	}

	_, err := c.Post(base+"/tickets/"+args[0]+"/links", map[string]string{
		"ticket_id": args[2],
		"link_type": args[1],
	})
	if err != nil {
		return err
	}

	fmt.Printf("Linked: %s %s %s\n", args[0], args[1], args[2])
	return nil
}

func cmdUnlink(c *Client, base string, args []string) error {
	if len(args) < 3 {
		return fmt.Errorf("usage: hadron unlink <ticket-id> <duplicates|supersedes|related> <target-ticket-id>")
	}

	if err := c.Delete(base + "/tickets/" + args[0] + "/links/" + args[1] + "/" + args[2]); err != nil {
		return err
	}

	fmt.Printf("Unlinked: %s %s %s\n", args[0], args[1], args[2])
	return nil
}

func cmdRemember(c *Client, base string, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hadron remember \"insight worth carrying between sessions\"")
	}

	hostname, _ := os.Hostname()
	_, err := c.Post(base+"/memories", map[string]string{
		"body":   strings.Join(args, " "),
		"author": "claude-code-" + hostname,
	})
	if err != nil {
		return err
	}

	fmt.Println("Remembered. It will appear in future ignite briefings.")
	return nil
}

func cmdMemories(c *Client, base string) error {
	data, err := c.Get(base + "/memories")
	if err != nil {
		return err
	}

	var memories []struct {
		ID        string `json:"id"`
		Body      string `json:"body"`
		Author    string `json:"author"`
		CreatedAt string `json:"created_at"`
	}
	if err := json.Unmarshal(data, &memories); err != nil {
		return printJSON(data)
	}

	if len(memories) == 0 {
		fmt.Println("No project memories stored.")
		return nil
	}
	fmt.Printf("Project memories (%d, newest first):\n", len(memories))
	for _, m := range memories {
		author := ""
		if m.Author != "" {
			author = " — " + m.Author
		}
		fmt.Printf("  %s%s\n    %s\n", m.ID, author, m.Body)
	}
	return nil
}

func cmdForget(c *Client, base string, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hadron forget <memory-id>")
	}

	if err := c.Delete(base + "/memories/" + args[0]); err != nil {
		return err
	}

	fmt.Println("Forgotten.")
	return nil
}

const logUsage = `usage: hadron log <ticket-id> [--kind=info|warning|decision|queue_drop|flake] "message"`

// parseLogArgs reads the arguments of `hadron log`: the ticket, an optional
// --kind (as --kind=K or --kind K, anywhere after the ticket) and the message,
// which is every other word.
func parseLogArgs(args []string) (ticket string, body map[string]string, err error) {
	if len(args) < 2 {
		return "", nil, errors.New(logUsage)
	}
	body = map[string]string{"event_type": "progress"}
	var words []string
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		switch {
		case strings.HasPrefix(rest[i], "--kind="):
			body["kind"] = strings.TrimPrefix(rest[i], "--kind=")
		case rest[i] == "--kind" && i+1 < len(rest):
			i++
			body["kind"] = rest[i]
		default:
			words = append(words, rest[i])
		}
	}
	if len(words) == 0 {
		return "", nil, errors.New(logUsage)
	}
	body["message"] = strings.Join(words, " ")
	return args[0], body, nil
}

func cmdLog(c *Client, base string, args []string) error {
	ticket, body, err := parseLogArgs(args)
	if err != nil {
		return err
	}
	// The API checks the kind and lists the valid ones when it refuses.
	if _, err := c.Post(base+"/tickets/"+ticket+"/log", body); err != nil {
		return err
	}
	fmt.Println("Log entry added.")
	return nil
}

// helpers

func parseFlags(args []string) map[string]string {
	result := make(map[string]string)
	for _, arg := range args {
		if strings.HasPrefix(arg, "--") {
			parts := strings.SplitN(arg[2:], "=", 2)
			if len(parts) == 2 {
				result[parts[0]] = parts[1]
			}
		}
	}
	return result
}

func printJSON(data json.RawMessage) error {
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, data, "", "  "); err != nil {
		fmt.Println(string(data))
		return nil
	}
	fmt.Println(pretty.String())
	return nil
}

func printTicketSummary(data json.RawMessage) error {
	var t struct {
		ID                 string      `json:"id"`
		DisplayID          string      `json:"display_id"`
		Title              string      `json:"title"`
		Status             string      `json:"status"`
		TicketType         string      `json:"ticket_type"`
		Priority           string      `json:"priority"`
		Effort             string      `json:"effort"`
		SpecID             string      `json:"spec_id"`
		AssignedTo         string      `json:"assigned_to"`
		Branch             string      `json:"branch"`
		Attempts           int         `json:"attempts"`
		Cost               *ticketCost `json:"cost"`
		AcceptanceCriteria []struct {
			ID          string `json:"id"`
			Description string `json:"description"`
		} `json:"acceptance_criteria"`
	}

	if err := json.Unmarshal(data, &t); err != nil {
		return printJSON(data)
	}

	if t.DisplayID != "" {
		fmt.Printf("Ticket: %s (%s)\n", t.DisplayID, t.ID)
	} else {
		fmt.Printf("Ticket: %s\n", t.ID)
	}
	fmt.Printf("Title:  %s\n", t.Title)
	fmt.Printf("Status: %s  Type: %s  Priority: %s  Effort: %s\n", t.Status, t.TicketType, t.Priority, t.Effort)
	if t.SpecID != "" {
		fmt.Printf("Spec:   %s\n", t.SpecID)
	}
	if t.AssignedTo != "" {
		fmt.Printf("Agent:  %s\n", t.AssignedTo)
	}
	if t.Branch != "" {
		fmt.Printf("Branch: %s\n", t.Branch)
	}
	if t.Cost != nil {
		fmt.Printf("Cost:   %s\n", t.Cost)
	}
	if len(t.AcceptanceCriteria) > 0 {
		fmt.Println("Acceptance Criteria:")
		for _, ac := range t.AcceptanceCriteria {
			fmt.Printf("  [%s] %s\n", ac.ID, ac.Description)
		}
	}
	return nil
}
