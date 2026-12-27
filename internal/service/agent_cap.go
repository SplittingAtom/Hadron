package service

import (
	"fmt"

	"github.com/splittingatom/hadron/internal/models"
)

// The agent cap is the owner's limit on how many agents a lane runs at once
// (owner decision, 2026-12-27):
//
//   - a project's default_agent_cap is a setting only an owner key changes;
//   - a lane gets it when it is created, unless an owner key names another;
//   - only an owner key changes a lane's cap afterwards.
//
// A request that names the cap a lane would have, or already has, changes
// nothing and so is taken from anyone: a client that sends back what it read
// is not refused.

// LaneCaller is who asks for a lane to be created or changed.
type LaneCaller struct {
	// Actor names the caller in the lane log.
	Actor string
	// Owner says the request came with an owner key of the lane's project.
	// An agent key and the web UI, which sends no key, are not owners.
	Owner bool
}

// OwnerKeyRequiredError refuses a change that only an owner key of the
// project may make. Handlers answer it with 403 OWNER_KEY_REQUIRED.
type OwnerKeyRequiredError struct {
	Message string
}

func (e *OwnerKeyRequiredError) Error() string { return e.Message }

func checkAgentCap(agentCap *int) error {
	if agentCap != nil && (*agentCap < 1 || *agentCap > models.MaxDefaultAgentCap) {
		return &InvalidFieldError{Field: "agent_cap", Message: fmt.Sprintf("expected a whole number of agents from 1 to %d, got %d", models.MaxDefaultAgentCap, *agentCap)}
	}
	return nil
}

// newLaneAgentCap is the cap of a lane being created: the project's default,
// or the cap an owner key asked for.
func newLaneAgentCap(project *models.Project, requested *int, caller LaneCaller) (int, error) {
	if err := checkAgentCap(requested); err != nil {
		return 0, err
	}
	byDefault := project.Settings.NewLaneAgentCap()
	if requested == nil || *requested == byDefault {
		return byDefault, nil
	}
	if !caller.Owner {
		return 0, &OwnerKeyRequiredError{Message: fmt.Sprintf(
			"agent_cap: the owner sets agent caps, so creating a lane with a cap of %d takes an owner API key for this project; "+
				"an agent key and the web UI cannot choose one. Leave agent_cap out: the lane gets the project's default_agent_cap, which is %d",
			*requested, byDefault)}
	}
	return *requested, nil
}

// agentCapChange reads the agent_cap of a lane update. It returns nil when
// the request leaves the cap as it is, and the new cap when an owner key
// changes it. Anyone else who asks for another cap is refused.
func agentCapChange(lane *models.Lane, requested *int, caller LaneCaller) (*int, error) {
	if requested == nil || *requested == lane.AgentCap {
		return nil, nil
	}
	if err := checkAgentCap(requested); err != nil {
		return nil, err
	}
	if !caller.Owner {
		return nil, &OwnerKeyRequiredError{Message: fmt.Sprintf(
			"agent_cap: the owner sets agent caps, so changing the cap of lane %s from %d to %d takes an owner API key for this project; "+
				"an agent key and the web UI cannot change it. Ask the owner, and leave agent_cap out to change the lane's other fields",
			lane.DisplayID, lane.AgentCap, *requested)}
	}
	return requested, nil
}

// agentCapEntry is the lane log entry of a cap change.
func agentCapEntry(lane *models.Lane, to int, caller LaneCaller) *models.LaneLogEntry {
	return &models.LaneLogEntry{
		LaneID:  lane.ID,
		Kind:    models.LaneLogKindPlanChange,
		Message: fmt.Sprintf("Agent cap of lane %s changed from %d to %d", lane.DisplayID, lane.AgentCap, to),
		Metadata: withActor(caller.Actor, map[string]any{
			"event": "agent_cap_changed", "from": lane.AgentCap, "to": to,
		}),
	}
}

// overCapWarning is the warning of a run started in a lane that already had
// as many running runs as its cap: "over agent cap 3/2 in lane HDN-L1", the
// runs now running over the cap.
func overCapWarning(lane *models.Lane, running int) string {
	return fmt.Sprintf("over agent cap %d/%d in lane %s", running, lane.AgentCap, lane.DisplayID)
}
