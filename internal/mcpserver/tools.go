package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// tools holds what every tool needs. Each tool is a method on it.
type tools struct{ Services }

// all lists the tools in the order a client is shown them.
func (t *tools) all() []tool {
	return []tool{
		define("hadron_brief", "Where the project stands: notes, lanes, open decisions, work in progress, ready and blocked. Start a session with it.",
			hints(true, false, true), t.brief),
		define("hadron_take", "Claim the next ready task, or the one named, and get all you need to start on it.",
			hints(false, false, false), t.take),
		define("hadron_report", "Report on a task you hold: any of these in one call, stored together or not at all.",
			hints(false, false, false), t.report),
		define("hadron_complete", "Finish a task: what was done, with evidence. It moves to review.",
			hints(false, false, false), t.complete),
		define("hadron_read", "Read one record by its reference, or one part of it. A long spec answers with its outline.",
			hints(true, false, true), t.read),
		define("hadron_find", "Search or list tasks, or another kind. Text and filters combine.",
			hints(true, false, true), t.find),
		define("hadron_decision", "Ask what the owner must settle, or record their answer. Send question, or chosen, or both.",
			hints(false, false, false), t.decision),
		define("hadron_remember", "Store a fact for later sessions of this project: a convention, a gotcha.",
			hints(false, false, false), t.remember),
	}
}

type briefArgs struct{}

func (t *tools) brief(ctx context.Context, c *caller, _ briefArgs) (string, error) {
	brief, err := t.Briefing.Brief(ctx, c.project, c.agent, briefRows)
	if err != nil {
		return "", err
	}
	return projectBrief(c.project, c.agent, brief, time.Now()), nil
}

type takeArgs struct {
	Task  string `json:"task"`
	Agent string `json:"agent" doc:"Your name, when several agents share the key"`
}

func (t *tools) take(ctx context.Context, c *caller, a takeArgs) (string, error) {
	claim := models.ClaimTicketRequest{AgentID: c.agent, AgentProvider: c.client}
	if agent := strings.TrimSpace(a.Agent); agent != "" {
		if len(agent) > models.MaxKeyAgentIDLength {
			return "", fmt.Errorf("agent: must be %d characters or fewer", models.MaxKeyAgentIDLength)
		}
		claim.AgentID = agent
	}
	var id *uuid.UUID
	if strings.TrimSpace(a.Task) != "" {
		named, err := t.Lookup.Task(ctx, c.project, a.Task)
		if err != nil {
			return "", err
		}
		id = &named
	}
	brief, err := t.Work.Take(ctx, c.project.ID, id, claim)
	if err != nil {
		return "", err
	}
	return workingBrief(brief), nil
}

// workingBrief is a task with everything needed to start on it.
func workingBrief(b *service.WorkingBrief) string {
	place := taskPlace{position: b.Position}
	if b.Wave != nil {
		place.wave = b.Wave.DisplayID
	}
	return taskBrief(b.Ticket, b.Spec, place)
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
