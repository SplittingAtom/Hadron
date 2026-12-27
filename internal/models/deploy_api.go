package models

// The requests and answers of the deploy endpoints. A deploy record says that
// a wave was deployed somewhere: where, what, and how it went. It has no
// display id: it is named by its UUID, or, while it runs, by its wave.

// Limits of a deploy's text fields: the widths of the columns.
const (
	MaxDeployEnvironment = 100
	MaxDeployVersion     = 255
	MaxDeployCommitSHA   = 64
)

// StartDeployRequest is the body of POST /waves/{id}/deploys.
type StartDeployRequest struct {
	Environment string `json:"environment" openapi:"required" doc:"Where the wave is being deployed, such as production or staging. A wave has one running deploy for each environment at most."`
	Version     string `json:"version,omitempty" doc:"What is being deployed: a release, a tag or an image tag."`
	CommitSHA   string `json:"commit_sha,omitempty" doc:"The commit that is being deployed."`
	Notes       string `json:"notes,omitempty"`
	// AgentID names who started the deploy, for started_by and the lane log.
	// Left out, it is the key's agent label or name.
	AgentID string `json:"agent_id,omitempty"`
}

// FinishDeployRequest is the body of POST /deploys/{id}/finish.
type FinishDeployRequest struct {
	// Status is how the deploy ended. The decoder accepts any deploy status;
	// the service refuses running.
	Status        DeployStatus `json:"status" openapi:"required" doc:"How the deploy ended: succeeded, failed or rolled_back. running is refused."`
	BrowserPassed *int         `json:"browser_passed,omitempty" doc:"How many browser checks of the deploy passed, zero or more. 0 when never sent."`
	BrowserFailed *int         `json:"browser_failed,omitempty" doc:"How many browser checks of the deploy failed, zero or more. 0 when never sent."`
	Notes         *string      `json:"notes,omitempty" doc:"Replaces the deploy's notes when sent. On a failed or rolled_back deploy it is also the reason kept in the lane log."`
	Version       *string      `json:"version,omitempty" doc:"Replaces the version given at the start, for one known only once the deploy ran."`
	CommitSHA     *string      `json:"commit_sha,omitempty" doc:"Replaces the commit given at the start."`
	Environment   string       `json:"environment,omitempty" doc:"Only when the path names a wave that has running deploys to more than one environment: which of them to finish."`
	// AgentID names who finished the deploy, for the lane log. Left out, it
	// is the key's agent label or name.
	AgentID string `json:"agent_id,omitempty"`
}

// DeployDetail is one deploy with what it did to its wave: the wave's status
// now, and the tickets that hold a deployed event for this deploy, in the
// wave's rank order.
type DeployDetail struct {
	Deploy
	WaveStatus      WaveStatus `json:"wave_status"`
	DeployedTickets []string   `json:"deployed_tickets"`
}

// DeployedEventData is the data of the deployed event a succeeded deploy
// writes on each merged ticket of its wave.
func DeployedEventData(d *Deploy) EventData {
	data := EventData{"deploy_id": d.ID.String()}
	if d.Environment != "" {
		data["environment"] = d.Environment
	}
	if d.Version != "" {
		data["version"] = d.Version
	}
	if d.CommitSHA != "" {
		data["commit_sha"] = d.CommitSHA
	}
	return data
}
