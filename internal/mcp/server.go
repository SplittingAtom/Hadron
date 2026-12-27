package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/splittingatom/hadron/internal/cli"
)

type Server struct {
	client  *cli.Client
	slug    string
	profile string
	tools   []Tool
	allowed map[string]bool
}

func NewServer() (*Server, error) {
	client, err := cli.NewClient()
	if err != nil {
		return nil, err
	}

	slug := os.Getenv("HADRON_PROJECT")
	if slug == "" {
		return nil, fmt.Errorf("HADRON_PROJECT environment variable is required")
	}

	profile := os.Getenv("HADRON_MCP_TOOLSET")
	tools, err := toolsForProfile(profile)
	if err != nil {
		return nil, err
	}
	if profile == "" {
		profile = "full"
	}

	allowed := make(map[string]bool, len(tools))
	for _, t := range tools {
		allowed[t.Name] = true
	}

	return &Server{
		client:  client,
		slug:    slug,
		profile: profile,
		tools:   tools,
		allowed: allowed,
	}, nil
}

func (s *Server) Run() error {
	reader := bufio.NewReader(os.Stdin)
	writer := os.Stdout

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))

	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("read stdin: %w", err)
		}

		line = []byte(strings.TrimSpace(string(line)))
		if len(line) == 0 {
			continue
		}

		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			slog.Error("invalid JSON-RPC request", "error", err)
			continue
		}

		resp := s.handleRequest(req)
		if resp != nil {
			respBytes, _ := json.Marshal(resp)
			writer.Write(respBytes)
			writer.Write([]byte("\n"))
		}
	}
}

func (s *Server) handleRequest(req Request) *Response {
	switch req.Method {
	case "initialize":
		return s.handleInitialize(req)
	case "notifications/initialized":
		return nil // notification, no response
	case "tools/list":
		return s.handleListTools(req)
	case "tools/call":
		return s.handleCallTool(req)
	case "ping":
		return &Response{JSONRPC: "2.0", ID: req.ID, Result: map[string]string{}}
	default:
		slog.Warn("unknown method", "method", req.Method)
		return &Response{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error: &RPCError{
				Code:    -32601,
				Message: fmt.Sprintf("method not found: %s", req.Method),
			},
		}
	}
}

func (s *Server) handleInitialize(req Request) *Response {
	return &Response{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: InitializeResult{
			ProtocolVersion: "2024-11-05",
			Capabilities: ServerCapabilities{
				Tools: &ToolsCapability{},
			},
			ServerInfo: ServerInfo{
				Name:    "hadron",
				Version: "0.1.0",
			},
		},
	}
}

func (s *Server) handleListTools(req Request) *Response {
	return &Response{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: ListToolsResult{
			Tools: s.tools,
		},
	}
}

func (s *Server) handleCallTool(req Request) *Response {
	var params CallToolParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return &Response{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error: &RPCError{
				Code:    -32602,
				Message: "invalid params",
			},
		}
	}

	var args map[string]string
	_ = json.Unmarshal(params.Arguments, &args)

	result, err := s.executeTool(params.Name, args)
	if err != nil {
		return &Response{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: CallToolResult{
				Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("Error: %s", err.Error())}},
				IsError: true,
			},
		}
	}

	return &Response{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: CallToolResult{
			Content: []ToolContent{{Type: "text", Text: result}},
		},
	}
}

func (s *Server) executeTool(name string, args map[string]string) (string, error) {
	if !s.allowed[name] {
		return "", fmt.Errorf("tool %s is not in the active toolset (HADRON_MCP_TOOLSET=%s)", name, s.profile)
	}

	base := fmt.Sprintf("/api/v1/projects/%s", s.slug)

	switch name {
	case "hadron_ignite":
		return s.toolIgnite(base)
	case "hadron_create_ticket":
		return s.toolCreateTicket(base, args)
	case "hadron_list_tickets":
		return s.toolListTickets(base, args)
	case "hadron_search_tickets":
		return s.toolSearchTickets(base, args)
	case "hadron_next_ticket":
		return s.toolNextTicket(base, args)
	case "hadron_get_ticket":
		return s.toolGetTicket(base, args)
	case "hadron_get_spec":
		return s.toolGetSpec(base, args)
	case "hadron_claim_ticket":
		return s.toolClaimTicket(base, args)
	case "hadron_update_status":
		return s.toolUpdateStatus(base, args)
	case "hadron_post_notes":
		return s.toolPostNotes(base, args)
	case "hadron_report_cost":
		return s.toolReportCost(base, args)
	case "hadron_report_criterion":
		return s.toolReportCriterion(base, args)
	case "hadron_complete_ticket":
		return s.toolCompleteTicket(base, args)
	case "hadron_remember":
		return s.toolRemember(base, args)
	case "hadron_link_tickets":
		return s.toolLinkTickets(base, args)
	case "hadron_log":
		return s.toolLog(base, args)
	default:
		return "", fmt.Errorf("unknown tool: %s", name)
	}
}

func (s *Server) toolIgnite(base string) (string, error) {
	hostname, _ := os.Hostname()
	data, err := s.client.Get(base + "/ignite?agent=" + url.QueryEscape("claude-code-"+hostname))
	if err != nil {
		return "", err
	}

	var resp struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || resp.Content == "" {
		return formatJSON(data), nil
	}
	return resp.Content, nil
}

func (s *Server) toolCreateTicket(base string, args map[string]string) (string, error) {
	if args["title"] == "" || args["description"] == "" || args["idempotency_key"] == "" {
		return "", fmt.Errorf("title, description, and idempotency_key are required")
	}

	body := map[string]string{
		"title":           args["title"],
		"description":     args["description"],
		"idempotency_key": args["idempotency_key"],
	}
	if v := args["type"]; v != "" {
		body["ticket_type"] = v
	}
	if v := args["priority"]; v != "" {
		body["priority"] = v
	}
	if v := args["spec_id"]; v != "" {
		body["spec_id"] = v
	}
	if v := args["effort"]; v != "" {
		body["effort"] = v
	}

	data, err := s.client.Post(base+"/tickets", body)
	if err != nil {
		return "", err
	}

	var t struct {
		ID        string `json:"id"`
		DisplayID string `json:"display_id"`
		Title     string `json:"title"`
		Status    string `json:"status"`
	}
	if err := json.Unmarshal(data, &t); err != nil {
		return formatJSON(data), nil
	}
	ref := t.DisplayID
	if ref == "" {
		ref = t.ID
	}
	return fmt.Sprintf("Ticket %s [%s]: %s (idempotent — a replayed key returns this same ticket)", ref, t.Status, t.Title), nil
}

// listTicketFilters are the hadron_list_tickets arguments, which GET /tickets
// takes under the same names.
var listTicketFilters = []string{
	"status", "type", "priority", "spec_id", "label", "assigned_to", "q",
	"created_after", "created_before", "closed_after", "closed_before", "updated_after",
	"sort", "order",
}

func (s *Server) toolListTickets(base string, args map[string]string) (string, error) {
	params := url.Values{}
	for _, name := range listTicketFilters {
		if v := args[name]; v != "" {
			params.Set(name, v)
		}
	}

	query := ""
	if len(params) > 0 {
		query = "?" + params.Encode()
	}

	data, err := s.client.Get(base + "/tickets" + query)
	if err != nil {
		return "", err
	}
	return formatJSON(data), nil
}

func (s *Server) toolSearchTickets(base string, args map[string]string) (string, error) {
	q := strings.TrimSpace(args["query"])
	if q == "" {
		return "", fmt.Errorf("query is required")
	}

	// Free-text query must be escaped, unlike the token-valued params elsewhere.
	params := "?q=" + url.QueryEscape(q)
	if v := args["limit"]; v != "" {
		params += "&limit=" + url.QueryEscape(v)
	}

	data, err := s.client.Get(base + "/tickets/search" + params)
	if err != nil {
		return "", err
	}

	out, err := cli.FormatSearchResults(data)
	if err != nil {
		return formatJSON(data), nil
	}
	return out, nil
}

func (s *Server) toolNextTicket(base string, args map[string]string) (string, error) {
	var params []string
	if v, ok := args["type"]; ok && v != "" {
		params = append(params, "type="+v)
	}
	if v, ok := args["priority"]; ok && v != "" {
		params = append(params, "priority="+v)
	}
	query := ""
	if len(params) > 0 {
		query = "?" + strings.Join(params, "&")
	}

	data, err := s.client.Get(base + "/tickets/next" + query)
	if err != nil {
		return "", err
	}
	return formatJSON(data), nil
}

func (s *Server) toolGetTicket(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	if id == "" {
		return "", fmt.Errorf("ticket_id is required")
	}
	data, err := s.client.Get(base + "/tickets/" + id)
	if err != nil {
		return "", err
	}
	return formatJSON(data), nil
}

func (s *Server) toolGetSpec(base string, args map[string]string) (string, error) {
	id := args["spec_id"]
	if id == "" {
		return "", fmt.Errorf("spec_id is required")
	}
	data, err := s.client.Get(base + "/specs/" + id)
	if err != nil {
		return "", err
	}
	return formatJSON(data), nil
}

func (s *Server) toolClaimTicket(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	if id == "" {
		return "", fmt.Errorf("ticket_id is required")
	}

	hostname, _ := os.Hostname()
	data, err := s.client.Post(base+"/tickets/"+id+"/claim", map[string]string{
		"agent_id":       "claude-code-" + hostname,
		"agent_provider": "claude-code",
	})
	if err != nil {
		return "", err
	}
	return formatJSON(data), nil
}

func (s *Server) toolUpdateStatus(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	status := args["status"]
	if id == "" || status == "" {
		return "", fmt.Errorf("ticket_id and status are required")
	}

	body := map[string]string{"status": status}
	if reason := args["reason"]; reason != "" {
		body["reason"] = reason
	}
	data, err := s.client.Post(base+"/tickets/"+id+"/transition", body)
	if err != nil {
		return "", err
	}
	return formatJSON(data), nil
}

func (s *Server) toolPostNotes(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	notes := args["notes"]
	if id == "" || notes == "" {
		return "", fmt.Errorf("ticket_id and notes are required")
	}

	_, err := s.client.Post(base+"/tickets/"+id+"/notes", map[string]string{
		"notes": notes,
	})
	if err != nil {
		return "", err
	}
	return "Notes updated successfully.", nil
}

func (s *Server) toolReportCost(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	if id == "" {
		return "", fmt.Errorf("ticket_id is required")
	}

	tokensIn, _ := strconv.ParseInt(args["tokens_in"], 10, 64)
	tokensOut, _ := strconv.ParseInt(args["tokens_out"], 10, 64)
	dollars, _ := strconv.ParseFloat(args["dollars"], 64)

	body := map[string]any{
		"tokens_in":  tokensIn,
		"tokens_out": tokensOut,
		"dollars":    dollars,
	}
	if v, ok := args["model"]; ok && v != "" {
		body["model"] = v
	}
	// Only an explicit "false" claims measured figures; the server counts
	// anything else as an estimate.
	source := "estimated"
	if args["estimated"] == "false" {
		body["estimated"] = false
		source = "measured"
	}

	_, err := s.client.Post(base+"/tickets/"+id+"/cost", body)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Cost added to the ticket's total (%s): %d in, %d out, $%.2f", source, tokensIn, tokensOut, dollars), nil
}

func (s *Server) toolReportCriterion(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	cid := args["criterion_id"]
	passedStr := args["passed"]
	if id == "" || cid == "" || passedStr == "" {
		return "", fmt.Errorf("ticket_id, criterion_id, and passed are required")
	}

	passed := passedStr == "true"
	body := map[string]any{
		"passed": passed,
	}
	if v, ok := args["notes"]; ok && v != "" {
		body["notes"] = v
	}

	_, err := s.client.Post(base+"/tickets/"+id+"/criteria/"+cid, body)
	if err != nil {
		return "", err
	}

	result := "PASSED"
	if !passed {
		result = "FAILED"
	}
	return fmt.Sprintf("Criterion %s: %s", cid, result), nil
}

func (s *Server) toolCompleteTicket(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	if id == "" {
		return "", fmt.Errorf("ticket_id is required")
	}

	body := map[string]string{}
	if v, ok := args["summary"]; ok {
		body["summary"] = v
	}
	if v, ok := args["branch"]; ok {
		body["branch"] = v
	}
	if v, ok := args["pr_url"]; ok {
		body["pr_url"] = v
	}
	if v, ok := args["commit_sha"]; ok {
		body["commit_sha"] = v
	}
	if v, ok := args["verification"]; ok {
		body["verification"] = v
	}

	data, err := s.client.Post(base+"/tickets/"+id+"/complete", body)
	if err != nil {
		return "", err
	}
	return formatJSON(data), nil
}

func (s *Server) toolRemember(base string, args map[string]string) (string, error) {
	body := strings.TrimSpace(args["body"])
	if body == "" {
		return "", fmt.Errorf("body is required")
	}

	hostname, _ := os.Hostname()
	_, err := s.client.Post(base+"/memories", map[string]string{
		"body":   body,
		"author": "claude-code-" + hostname,
	})
	if err != nil {
		return "", err
	}
	return "Remembered. It will appear in future hadron_ignite briefings.", nil
}

func (s *Server) toolLinkTickets(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	target := args["target_id"]
	linkType := args["link_type"]
	if id == "" || target == "" || linkType == "" {
		return "", fmt.Errorf("ticket_id, target_id, and link_type are required")
	}

	_, err := s.client.Post(base+"/tickets/"+id+"/links", map[string]string{
		"ticket_id": target,
		"link_type": linkType,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Linked: %s %s %s", id, linkType, target), nil
}

func (s *Server) toolLog(base string, args map[string]string) (string, error) {
	id := args["ticket_id"]
	message := args["message"]
	if id == "" || message == "" {
		return "", fmt.Errorf("ticket_id and message are required")
	}

	eventType := args["event_type"]
	if eventType == "" {
		eventType = "progress"
	}

	body := map[string]string{
		"event_type": eventType,
		"message":    message,
	}
	if kind := args["kind"]; kind != "" {
		body["kind"] = kind
	}
	_, err := s.client.Post(base+"/tickets/"+id+"/log", body)
	if err != nil {
		return "", err
	}
	return "Log entry added.", nil
}

func formatJSON(data json.RawMessage) string {
	var pretty bytes.Buffer
	if json.Indent(&pretty, data, "", "  ") == nil {
		return pretty.String()
	}
	return string(data)
}
