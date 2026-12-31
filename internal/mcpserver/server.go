// Package mcpserver is Hadron's MCP server: the tools an agent works Hadron
// with, served over HTTP at /mcp by the same process as the REST API. The
// requirement is Specs/Hadron-MCP-server.md.
//
// A tool calls the service layer, as a REST handler does, and holds no
// business rule of its own: what REST refuses, a tool refuses, in the same
// place. The server keeps nothing between requests. The transport is the
// official Go SDK in stateless mode, which serves revision 2026-07-28 and,
// beside it, the older revisions that open with a handshake.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/version"
)

// Services is what the tools call.
type Services struct {
	Briefing  *service.IgniteService
	Work      *service.AgentWorkService
	LaneWork  *service.LaneWorkService
	Planning  *service.PlannerWorkService
	Lookup    *service.LookupService
	Short     *service.ShortReferenceService
	Tickets   *service.TicketService
	Specs     *service.SpecService
	Lanes     *service.LaneService
	Runs      *service.AgentRunService
	Deploys   *service.DeployService
	Gates     *service.GateService
	Decisions *service.DecisionService
	Telemetry *service.TelemetryService
	Memories  *service.MemoryService
}

// maxRequestBytes bounds one request. The largest thing an agent sends is a
// spec.
const maxRequestBytes = 2 << 20

// How long a client may keep the tool list and the instructions. Both change
// only with a release or with the key.
const listTTLMs = 5 * 60 * 1000

// NewHandler returns the handler of the MCP endpoint. It expects
// middleware.MCPAuth in front of it.
func NewHandler(svc Services) http.Handler {
	return newHandler((&tools{Services: svc}).all())
}

func newHandler(all []tool) http.Handler {
	// One server for each tool set: the list follows the key and nothing else.
	servers := map[models.ToolSet]*mcp.Server{}
	for _, set := range models.ToolSets {
		servers[set] = newServer(all, set)
	}
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return servers[middleware.GetAPIKey(r.Context()).Tools()]
	}, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: maxRequestBytes,
		// A client that has gone away gets no answer, so its work stops.
		PropagateRequestCancellation: true,
		// The SDK's own check refuses a proxy on the same machine that keeps
		// the public Host. MCPAuth checks the Origin, and needs a key.
		DisableLocalhostProtection: true,
		Logger:                     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

// newServer is the server of the keys that carry set.
func newServer(all []tool, set models.ToolSet) *mcp.Server {
	server := mcp.NewServer(
		&mcp.Implementation{Name: "hadron", Title: "Hadron", Version: version.Get().Version},
		&mcp.ServerOptions{
			Instructions: instructionsFor(set),
			// Tools only, and a list that does not change while a client
			// watches: no logging and no listChanged.
			Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
			SetCacheable: func(_ context.Context, _ mcp.Request, c *mcp.Cacheable) {
				c.TTLMs, c.CacheScope = listTTLMs, "private"
			},
		})
	server.AddReceivingMiddleware(onlyWhatIsOffered, namesTheSetOf(all, set))
	for _, def := range all {
		if !set.Has(def.set) {
			continue
		}
		server.AddTool(&mcp.Tool{
			Name:        def.name,
			Description: def.description,
			Annotations: def.hints,
			InputSchema: def.schema,
		}, def.handler())
	}
	return server
}

// onlyWhatIsOffered refuses the parts of MCP that Hadron does not declare:
// prompts, resources, completion, and streams of change notifications. The SDK
// would answer some of them with an empty list, which says to a client that
// they are there.
func onlyWhatIsOffered(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch method {
		case "server/discover", "tools/list", "tools/call",
			// The handshake of older revisions, and what goes with it.
			"initialize", "ping", "notifications/initialized", "notifications/cancelled":
			return next(ctx, method, req)
		}
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "method not found: " + method + "; Hadron offers tools only"}
	}
}

// namesTheSetOf refuses a call to a tool that is not in the key's set, and
// says which set has it. The answer is the tool's result, so that the model
// that made the call reads it.
func namesTheSetOf(all []tool, set models.ToolSet) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if call, ok := req.(*mcp.CallToolRequest); ok {
				for _, def := range all {
					if def.name != call.Params.Name || set.Has(def.set) {
						continue
					}
					if middleware.GetAPIKey(ctx).ReadsOnly() {
						return refused(readsOnly(def.name)), nil
					}
					return refused(fmt.Sprintf("%s is in the %s tool set and this key has %s. A person changes a key's set where "+
						"the web UI lists the keys, or with hadron keys set.", def.name, def.set, set)), nil
				}
			}
			return next(ctx, method, req)
		}
	}
}

// refused is a tool's answer that it did not do what was asked.
func refused(why string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: why}}}
}

func readsOnly(tool string) string {
	return tool + " changes the project, and this key may only read it."
}

// caller is who a tool call acts for, read off its key.
type caller struct {
	project *models.Project
	key     *models.APIKey
	// agent names the caller in every record of who did something: the key's
	// agent label, else the client's own name, else the key's name; and with a
	// personal key, whose agent it is.
	agent string
	// client is the name the MCP client gives itself, empty without one.
	client string
}

func callerOf(ctx context.Context, req *mcp.CallToolRequest) *caller {
	c := &caller{project: middleware.GetProject(ctx), key: middleware.GetAPIKey(ctx)}
	if info := req.ClientInfo(); info != nil {
		c.client = clip(info.Name, models.MaxKeyAgentIDLength)
	}
	c.agent = c.key.Actor()
	if (c.key.AgentID == nil || *c.key.AgentID == "") && c.client != "" {
		c.agent = c.client
	}
	c.agent = c.key.ActorFor(c.agent)
	return c
}

// tool is one tool: how it is described to a client, and what runs it.
type tool struct {
	set         models.ToolSet // the smallest set that has it
	action      policy.Action  // what it does, as roles tell actions apart
	name        string
	description string
	hints       *mcp.ToolAnnotations
	schema      json.RawMessage
	run         func(ctx context.Context, c *caller, arguments json.RawMessage) (string, error)
}

// define builds a tool from the function that runs it. The tool's input
// schema is read off the function's argument struct, and the arguments of a
// call are checked against the same struct, so the two cannot disagree.
//
// action is what the policy is asked about before the tool runs, as it is about
// a REST route. A tool whose rule depends on its arguments asks again.
func define[A any](set models.ToolSet, action policy.Action, name, description string, hints *mcp.ToolAnnotations, run func(context.Context, *caller, A) (string, error)) tool {
	return tool{
		set: set, action: action, name: name, description: description, hints: hints, schema: schemaOf[A](),
		run: func(ctx context.Context, c *caller, arguments json.RawMessage) (string, error) {
			var args A
			if err := handlers.DecodeArguments(arguments, &args); err != nil {
				return "", err
			}
			return run(ctx, c, args)
		},
	}
}

func (d tool) handler() mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		c := callerOf(ctx, req)
		if c.project.ArchivedAt != nil && d.action != policy.Read {
			return refused(service.ErrProjectArchived.Error()), nil
		}
		// The set decided what the agent was shown. This is the control.
		if c.key.Held() {
			if err := policy.CheckKey(c.key.Rights, d.action); err != nil {
				if c.key.ReadsOnly() {
					return refused(readsOnly(d.name)), nil
				}
				return refused(d.name + ": " + err.Error()), nil
			}
		}
		text, err := d.run(ctx, c, req.Params.Arguments)
		if err == nil {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
		}
		return refused(told(d.name, err)), nil
	}
}

// told is what an agent reads about an error of a tool. A fault of the server
// goes to its log and not to the agent.
func told(tool string, err error) string {
	message, refused := refusal(err)
	if !refused {
		slog.Error("MCP tool failed", "tool", tool, "error", err)
		return "Hadron could not carry this out because of an error on the server. Nothing was changed; try again."
	}
	return toolWords(message)
}

// refusal says what to tell an agent about an error, and whether it is the
// answer to what the agent asked for rather than a fault of the server.
func refusal(err error) (string, bool) {
	var (
		network net.Error
		connect *pgconn.ConnectError
	)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "not found in this project", true
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded),
		errors.As(err, &connect), errors.As(err, &network), errors.Is(err, pgx.ErrTxClosed), errors.Is(err, pgx.ErrTxCommitRollback):
		return "", false
	}
	return handlers.RefusalText(err)
}

// hints are a tool's annotations. A client reads them to decide what to ask
// a person about and what it may retry.
func hints(readOnly, destructive, idempotent bool) *mcp.ToolAnnotations {
	h := &mcp.ToolAnnotations{ReadOnlyHint: readOnly, IdempotentHint: idempotent}
	if !readOnly {
		h.DestructiveHint = &destructive
	}
	return h
}

// clip cuts a text to at most n bytes, on a character boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
