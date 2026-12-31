package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
)

func TestSchemaOf(t *testing.T) {
	type item struct {
		ID     string `json:"id" openapi:"required"`
		Passed bool   `json:"passed"`
	}
	got := string(schemaOf[struct {
		Task     string          `json:"task" openapi:"required" doc:"A <ref> & more"`
		Priority models.Priority `json:"priority,omitempty"`
		Cost     *float64        `json:"cost,omitempty"`
		Count    int             `json:"count,omitempty"`
		Labels   []string        `json:"labels,omitempty"`
		Items    []item          `json:"items,omitempty" doc:"results"`
		Data     map[string]any  `json:"data,omitempty"`
	}]())
	want := `{"type":"object","properties":{"task":{"type":"string","description":"A <ref> & more"},` +
		`"priority":{"enum":["critical","high","medium","low"]},"cost":{"type":"number"},"count":{"type":"integer"},` +
		`"labels":{"type":"array","items":{"type":"string"}},` +
		`"items":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"passed":{"type":"boolean"}},"required":["id"]},"description":"results"},` +
		`"data":{"type":"object"}},"required":["task"]}`
	if got != want {
		t.Fatalf("schema:\n%s\nwant:\n%s", got, want)
	}
	if !json.Valid([]byte(got)) {
		t.Fatal("not JSON")
	}

	defer func() {
		if recover() == nil {
			t.Fatal("a type with no schema must be refused when the server starts")
		}
	}()
	schemaOf[struct {
		C chan int `json:"c"`
	}]()
}

func TestRefusal(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		text    string
		refused bool
	}{
		"a service's words":     {fmt.Errorf("summary is required"), "summary is required", true},
		"nothing there":         {fmt.Errorf("read: %w", pgx.ErrNoRows), "not found in this project", true},
		"a rule of the schema":  {&pgconn.PgError{Code: "23503"}, "refers to a record that does not exist", true},
		"a fault of the schema": {&pgconn.PgError{Code: "42P01"}, "", false},
		"a cancelled request":   {context.Canceled, "", false},
		"a closed transaction":  {pgx.ErrTxClosed, "", false},
	} {
		text, refused := refusal(tc.err)
		if refused != tc.refused || !strings.Contains(text, tc.text) {
			t.Errorf("%s: %q %v", name, text, refused)
		}
	}
}

// A fault of the server is an error result in fixed words: the cause can hold
// database text, and goes to the log.
func TestToolFaultHidesTheCause(t *testing.T) {
	broken := define(core, policy.Work, "broken", "x", hints(true, false, true), func(context.Context, *caller, struct{}) (string, error) {
		return "", &pgconn.PgError{Code: "XX000", Message: "secret detail"}
	})
	ctx := middleware.WithKey(context.Background(), &models.Project{}, &models.APIKey{Name: "k"})
	result, err := broken.handler()(ctx, &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "broken"}})
	if err != nil || !result.IsError {
		t.Fatalf("%v %+v", err, result)
	}
	if text := result.Content[0].(*mcp.TextContent).Text; strings.Contains(text, "secret") || !strings.Contains(text, "Nothing was changed") {
		t.Fatalf("text: %s", text)
	}
}

func TestClip(t *testing.T) {
	for in, want := range map[string]string{"short": "short", "abcdefgh": "abcdef", "abcdeé": "abcde"} {
		if got := clip(in, 6); got != want {
			t.Errorf("clip(%q) = %q, want %q", in, got, want)
		}
	}
}
