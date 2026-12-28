package mcpserver

import (
	"context"

	"github.com/splittingatom/hadron/internal/models"
)

// tools holds what every tool needs. Each tool is a method on it.
type tools struct{ Services }

// all lists the tools in the order a client is shown them.
func (t *tools) all() []tool {
	return []tool{
		define("hadron_remember", "Store a fact for later sessions of this project: a convention, a gotcha.",
			hints(false, false, false), t.remember),
	}
}

type rememberArgs struct {
	Note string `json:"note" openapi:"required"`
}

func (t *tools) remember(ctx context.Context, c *caller, a rememberArgs) (string, error) {
	if _, err := t.Memories.Create(ctx, c.project.ID, models.CreateMemoryRequest{Body: a.Note, Author: c.agent}); err != nil {
		return "", err
	}
	return "Remembered. The next briefings show it.", nil
}
