package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/service"
)

// tools holds what every tool needs. Each tool is a method on it.
type tools struct{ Services }

const (
	reader      = models.ToolSetReader
	core        = models.ToolSetCore
	planner     = models.ToolSetPlanner
	coordinator = models.ToolSetCoordinator
)

// all lists the tools in the order a client is shown them.
func (t *tools) all() []tool {
	return []tool{
		define(reader, policy.Read, "hadron_brief", "Where the project or a lane stands. Start here.",
			hints(true, false, true), t.brief),
		define(core, policy.Work, "hadron_take", "Claim the next ready task, or a named one, with all you need to start.",
			hints(false, false, false), t.take),
		define(core, policy.Work, "hadron_report", "Report on your task: any of these in one call.",
			hints(false, false, false), t.report),
		define(core, policy.Work, "hadron_complete", "Finish your task, with evidence. It moves to review.",
			hints(false, false, false), t.complete),
		define(reader, policy.Read, "hadron_read", "Read a record, or a part of it.",
			hints(true, false, true), t.read),
		define(reader, policy.Read, "hadron_find", "Search or list tasks, or other records.",
			hints(true, false, true), t.find),
		define(core, policy.Work, "hadron_decision", "Ask the owner a question, or record the answer.",
			hints(false, false, false), t.decision),
		define(core, policy.Work, "hadron_remember", "Store a fact later sessions need.",
			hints(false, false, false), t.remember),
		define(planner, policy.Work, "hadron_file", "File a task unless one like it exists.",
			hints(false, false, true), t.file),
		define(planner, policy.Work, "hadron_update", "Change tasks, or close merged ones with evidence.",
			hints(false, false, false), t.update),
		define(planner, policy.Work, "hadron_spec", "Write a spec, revise it, or move it.",
			hints(false, false, false), t.spec),
		define(coordinator, policy.Work, "hadron_lane", "Plan a lane, change its plan, or move it.",
			hints(false, false, false), t.lane),
		define(coordinator, policy.Work, "hadron_wave", "Move a wave, or record its deploy.",
			hints(false, false, false), t.wave),
		define(coordinator, policy.Work, "hadron_run", "Record a sub-agent: launch, usage, end.",
			hints(false, false, false), t.agentRun),
		define(coordinator, policy.Work, "hadron_gate", "Bring a lane to the owner's gate. Only the owner decides it.",
			hints(false, false, false), t.gate),
	}
}

type briefArgs struct {
	Lane string `json:"lane"`
}

func (t *tools) brief(ctx context.Context, c *caller, a briefArgs) (string, error) {
	if strings.TrimSpace(a.Lane) != "" {
		lane, err := t.findLane(ctx, c, a.Lane)
		if err != nil {
			return "", err
		}
		return t.laneBrief(ctx, c, lane, time.Now(), laneBriefTokens)
	}
	brief, err := t.Briefing.Brief(ctx, c.project, c.agent, briefRows)
	if err != nil {
		return "", err
	}
	return projectBrief(c.project, c.agent, brief, time.Now()), nil
}

type takeArgs struct {
	Task  string `json:"task"`
	Agent string `json:"agent" doc:"Your name, if agents share the key"`
}

func (t *tools) take(ctx context.Context, c *caller, a takeArgs) (string, error) {
	claim := models.ClaimTicketRequest{AgentID: c.agent, AgentProvider: c.client}
	if agent := strings.TrimSpace(a.Agent); agent != "" {
		if len(agent) > models.MaxKeyAgentIDLength {
			return "", fmt.Errorf("agent: must be %d characters or fewer", models.MaxKeyAgentIDLength)
		}
		claim.AgentID = c.key.ActorFor(agent)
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
	var blocked *service.BlockedError
	if errors.As(err, &blocked) {
		return "", fmt.Errorf("%w. A blocker counts as finished when it is done or cancelled, not while it is in review. "+
			"hadron_take without a task gives the next one that is free", err)
	}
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
	note, err := t.Memories.Create(ctx, c.project, models.CreateMemoryRequest{Body: a.Note, Author: c.agent})
	if err != nil {
		return "", err
	}
	if note.NoteFields != nil {
		return fmt.Sprintf("Remembered as %s, unreviewed until a coordinator or a person accepts it.", note.DisplayID), nil
	}
	return "Remembered. The next briefings show it.", nil
}
