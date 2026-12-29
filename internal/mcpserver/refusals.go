package mcpserver

import (
	"regexp"
	"strings"
)

// The services word their refusals for REST, and name the request that puts a
// thing right. toolWords names the tool that makes that request instead, and
// leaves out the UUIDs, which no tool takes.

var (
	restCall  = regexp.MustCompile(`(?:GET|POST|PATCH|PUT|DELETE) /([a-z-]+)((?:/[\w{}-]+)*)`)
	refusedID = regexp.MustCompile(`(?:, id | )[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\b`)
	cliHint   = regexp.MustCompile(` \(hadron [a-z][^)]*\)`)
	bodyHint  = regexp.MustCompile(`(hadron_\w+) \{"(\w+)": ?"(\w+)"\}`)
	// relatedLink is how a create names the tickets it links to.
	relatedLink = regexp.MustCompile(`\blinks\[(\d+)\]\.ticket_id`)
	// ticketWord finds what the tools call a task, and with it what stays as
	// it is: quoted texts, REST paths and the names of fields.
	ticketWord = regexp.MustCompile(`"[^"]*"|/tickets?\b|\btickets?[:\[]|\b[Tt]ickets?\b`)
	twiceNamed = regexp.MustCompile(`(hadron_\w+), or (hadron_\w+)`)
)

var restTools = map[string]string{
	"waves": "hadron_wave", "deploys": "hadron_wave", "lanes": "hadron_lane", "gates": "hadron_gate",
	"gate-items": "hadron_gate", "gate-acceptance": "hadron_gate", "runs": "hadron_run", "decisions": "hadron_decision",
}

// ticketTool names the tool for a request about tickets.
func ticketTool(call, rest string) string {
	switch {
	case strings.HasPrefix(call, "GET "), strings.HasSuffix(rest, "/reopen"):
		return call
	case strings.HasSuffix(rest, "/events"), strings.HasSuffix(rest, "/cost"), strings.HasSuffix(rest, "/log"), strings.Contains(rest, "/criteria"):
		return "hadron_report"
	case strings.HasSuffix(rest, "/claim"):
		return "hadron_take"
	case strings.HasSuffix(rest, "/complete"):
		return "hadron_complete"
	case rest == "":
		return "hadron_file"
	}
	return "hadron_update"
}

func toolWords(message string) string {
	message = strings.ReplaceAll(message, "only POST /tickets/{id}/reopen with an owner key opens it again", "only the owner opens it again; ask with hadron_decision")
	message = strings.ReplaceAll(message, "only a ticket that is in progress or in review can be closed", "only a task that is in progress or in review can be closed; hadron_take it first")
	message = restCall.ReplaceAllStringFunc(message, func(call string) string {
		m := restCall.FindStringSubmatch(call)
		what, rest := m[1], m[2]
		switch {
		case what == "waves" && strings.HasSuffix(rest, "/tickets"):
			return "hadron_lane"
		case what == "tickets":
			return ticketTool(call, rest)
		case what == "specs" && !strings.HasPrefix(call, "GET ") && !strings.HasPrefix(call, "DELETE "):
			return "hadron_spec"
		case strings.HasPrefix(call, "PATCH /lanes"):
			// The gate a lane requires, and its agent cap: no tool changes them.
			return call
		}
		if tool, ok := restTools[what]; ok {
			return tool
		}
		return call
	})
	message = relatedLink.ReplaceAllString(message, "related[$1]")
	message = twiceNamed.ReplaceAllStringFunc(message, func(pair string) string {
		if m := twiceNamed.FindStringSubmatch(pair); m[1] == m[2] {
			return m[1]
		}
		return pair
	})
	message = bodyHint.ReplaceAllString(cliHint.ReplaceAllString(message, ""), `$1, $2 $3`)
	message = refusedID.ReplaceAllString(message, "")
	return ticketWord.ReplaceAllStringFunc(message, func(word string) string {
		if strings.ContainsAny(word, "\"/:[") {
			return word
		}
		return strings.NewReplacer("ticket", "task", "Ticket", "Task").Replace(word)
	})
}
