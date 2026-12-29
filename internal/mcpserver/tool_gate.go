package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

type gateItemArg struct {
	Text string              `json:"text"`
	Task string              `json:"task"`
	Kind models.GateItemKind `json:"kind"`
}

type waiveArg struct {
	Item int    `json:"item"`
	Note string `json:"note"`
}

// tryArg is an item of the user acceptance list. People mark them; no
// argument does.
type tryArg struct {
	Step   string `json:"step"`
	Expect string `json:"expect"`
	URL    string `json:"url"`
	Task   string `json:"task"`
}

type gateArgs struct {
	Lane     string        `json:"lane" openapi:"required"`
	Title    string        `json:"title" doc:"Opens a gate"`
	Add      []gateItemArg `json:"add" schema:"names" doc:"kind is check, decision or deploy_step"`
	Done     []int         `json:"done" doc:"Item numbers"`
	Waive    []waiveArg    `json:"waive" schema:"names"`
	Try      []tryArg      `json:"try" schema:"names" doc:"For people to try"`
	Untry    []int         `json:"untry"`
	Submit   string        `json:"submit" doc:"The evidence, Markdown"`
	Withdraw string        `json:"withdraw" doc:"Why"`
}

// gate works a lane's gate up to its submission. Deciding it is the owner's,
// and no tool does it.
func (t *tools) gate(ctx context.Context, c *caller, a gateArgs) (string, error) {
	found, err := t.Lookup.Find(ctx, c.project, a.Lane)
	if err != nil {
		return "", fmt.Errorf("lane: %w", err)
	}
	step := service.GateStep{Title: strings.TrimSpace(a.Title), Done: a.Done, Untry: a.Untry, Evidence: strings.TrimSpace(a.Submit), Withdraw: strings.TrimSpace(a.Withdraw)}
	for _, item := range a.Add {
		step.Add = append(step.Add, models.AddGateItemRequest{Text: item.Text, Kind: item.Kind, SourceTicket: item.Task})
	}
	for _, item := range a.Try {
		step.Try = append(step.Try, models.AddAcceptanceItemRequest{Step: item.Step, Expect: item.Expect, URL: item.URL, SourceTicket: item.Task})
	}
	for _, w := range a.Waive {
		step.Waive = append(step.Waive, service.Waived{Item: w.Item, Note: w.Note})
	}
	lane := found.Lane
	if found.Gate != nil {
		step.Gate = found.Gate
		lane, err = t.Lanes.ResolveLane(ctx, c.project.ID, found.Gate.LaneID.String())
		if err != nil {
			return "", err
		}
	}
	if lane == nil {
		return "", fmt.Errorf("lane: %s is not a lane", clip(a.Lane, 80))
	}
	gate, err := t.LaneWork.WorkGate(ctx, lane, step, c.agent)
	if err != nil {
		return "", err
	}
	text := gateText(gate, 0, time.Now())
	if gate.Status == models.GateStatusSubmitted {
		text += "\nThe owner decides it in the web UI."
		if gate.Acceptance.Total > 0 {
			text += " People mark what to try there first."
		}
	}
	return text, nil
}
