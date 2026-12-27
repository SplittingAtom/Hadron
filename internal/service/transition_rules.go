package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// The words of the refusals that tie a lane's and a wave's transitions to
// the work (HDN-98). The repository makes each check in the transaction of
// the change, under the lane's row lock, and says what is in the way; this
// file says it to the caller: what was refused, what is in the way by the id
// to act on it with, and what to do.
//
// The rules, in one place:
//
//   - A wave starts only in an active lane.
//   - A wave is marked merged, or deployed by hand, only when each of its
//     tickets that is not cancelled is done or has a merged event. Deployed
//     by hand is for a client that keeps no deploy records: it is refused
//     while a deploy of the wave runs, and when the wave has deploy records
//     of which none succeeded.
//   - A wave closes only when each of its tickets is done or cancelled and
//     no deploy of it runs. A ticket that will not finish in the wave is
//     moved out of it first, with a reason.
//   - A wave is cancelled with a reason, and not while a run of it runs.
//   - A lane closes only when its waves are closed or cancelled, no run or
//     deploy of it runs and no decision about it or its tickets is open. A
//     lane that has a gate closes by the gate's approval, never by hand.
//   - A lane is abandoned with a reason, once its waves are closed or
//     cancelled and no run or deploy of it runs. A gate left open and
//     decisions left open are named in the lane log entry. It is refused
//     while a planned lane requires the lane's unapproved gate.
//   - A gate is submitted, and approved, under the rules of closing a lane.
//   - A lane whose gate is submitted takes no new wave and no new run.
//
// Each rule applies to a transition made from now on. A lane or a wave that
// reached its status under the earlier rules stays readable, and the same
// calls that satisfy a rule get it out: end the run, finish the deploy,
// answer the decision, finish the ticket or move it out of the wave.

// LaneGateSubmittedError refuses a run started in a lane whose gate awaits
// the owner. Handlers map it to 409.
type LaneGateSubmittedError struct {
	Message string
}

func (e *LaneGateSubmittedError) Error() string { return e.Message }

// laneOfWave is the display id of a wave's lane: HDN-L3 for HDN-L3-W2.
func laneOfWave(wave *models.Wave) string {
	if i := strings.LastIndex(wave.DisplayID, "-W"); i > 0 {
		return wave.DisplayID[:i]
	}
	return wave.DisplayID
}

// describeUnfinished puts what is in the way into words, and what the caller
// does about each kind. tickets says what the tickets named lack, and
// ticketsDo what to do about them.
func describeUnfinished(u repository.Unfinished, tickets, ticketsDo string) (what, do string) {
	var whats, dos []string
	add := func(names []string, what, do string) {
		if len(names) == 0 {
			return
		}
		whats = append(whats, what+": "+strings.Join(names, ", "))
		dos = append(dos, do)
	}
	add(u.Waves, "waves that are neither closed nor cancelled", "close or cancel each wave with POST /waves/{id}/transition")
	add(u.Tickets, tickets, ticketsDo)
	add(u.Runs, "runs that have not ended", "end each run with POST /runs/{id}/end")
	add(u.Deploys, "deploys that are still running", "finish each deploy with POST /deploys/{id}/finish")
	add(u.Decisions, "open decisions", "have each decision answered (POST /decisions/{id}/answer)")
	return strings.Join(whats, "; "), strings.Join(dos, ", ")
}

// laneMoveRefusal words the repository's refusal of a lane's move by hand.
// An error that is not one of those refusals is returned as it is.
func laneMoveRefusal(lane *models.Lane, to models.LaneStatus, err error) error {
	verb := "closed"
	if to == models.LaneStatusAbandoned {
		verb = "abandoned"
	}
	var unfinished *repository.UnfinishedError
	var gateOpen *repository.GateOpenError
	var required *repository.GateRequiredError
	var requires *repository.RequiredGateError
	var submitted *repository.GateSubmittedError
	switch {
	case errors.As(err, &submitted):
		return gateSubmittedRefusal(lane, submitted.Gate)
	case errors.As(err, &unfinished):
		what, do := describeUnfinished(unfinished.Unfinished, "", "")
		return fmt.Errorf("lane %s cannot be %s while it has %s; %s first", lane.DisplayID, verb, what, do)
	case errors.As(err, &gateOpen):
		return fmt.Errorf("lane %s has gate %s (%s) and is not closed by hand: a lane with a gate closes when the owner approves it. "+
			"Submit the gate with POST /gates/%s/submit; a lane that will not be finished is abandoned instead, with a reason",
			lane.DisplayID, gateOpen.Gate, gateOpen.Status, gateOpen.Gate)
	case errors.As(err, &required):
		return fmt.Errorf("lane %s cannot be abandoned while its gate %s, which will then never be approved, is required by %s: "+
			"those lanes could not start. Lift or change each one's requirement with PATCH /lanes/{id} (\"requires_gate_id\": null, or another gate), or abandon it, first",
			lane.DisplayID, required.Gate, strings.Join(required.Lanes, ", "))
	case errors.As(err, &requires):
		return fmt.Errorf("lane %s requires gate %s (%s), which is %s, not approved: the lane starts once the owner has approved that gate, "+
			"or once the requirement is lifted with PATCH /lanes/{id} and \"requires_gate_id\": null",
			lane.DisplayID, requires.Gate, requires.Title, requires.Status)
	}
	return err
}

// waveMoveRefusal words the repository's refusal of a wave's move. An error
// that is not one of those refusals is returned as it is.
func waveMoveRefusal(wave *models.Wave, to models.WaveStatus, err error) error {
	lane := laneOfWave(wave)
	var laneStatus *repository.LaneStatusError
	var unfinished *repository.UnfinishedError
	var notSucceeded *repository.DeployNotSucceededError
	switch {
	case errors.As(err, &laneStatus):
		switch {
		case laneStatus.Status == models.LaneStatusPlanned:
			return fmt.Errorf("wave %s cannot start while its lane %s is planned: start the lane first with POST /lanes/%s/transition {\"status\":\"active\"} (hadron lane start %s)",
				wave.DisplayID, lane, lane, lane)
		case laneStatus.Status == models.LaneStatusAtGate:
			return fmt.Errorf("wave %s cannot start while its lane %s is at_gate: the lane is waiting at its gate. "+
				"Take a submitted gate back with POST /gates/{id}/withdraw, or return the lane to active with POST /lanes/%s/transition, first",
				wave.DisplayID, lane, lane)
		default:
			return fmt.Errorf("wave %s cannot start: its lane %s is %s, and a finished lane starts no wave; cancel the wave with a reason, and plan the work in another lane",
				wave.DisplayID, lane, laneStatus.Status)
		}
	case errors.As(err, &notSucceeded):
		return fmt.Errorf("wave %s cannot be marked deployed by hand: it has deploy records and none succeeded; the latest is %s. "+
			"Start another deploy with POST /waves/%s/deploys and finish it as succeeded, which moves the wave itself",
			wave.DisplayID, notSucceeded.Deploy, wave.DisplayID)
	case errors.As(err, &unfinished):
		verb := "marked " + string(to)
		tickets := "tickets that are not cancelled and have no merged event"
		ticketsDo := "post each ticket's merged event when its pull request lands (POST /tickets/{id}/events), or take a ticket that will not land in this wave out of it with PUT /waves/" + wave.DisplayID + "/tickets and a reason"
		switch to {
		case models.WaveStatusClosed:
			verb = "closed"
			tickets = "tickets that are neither done nor cancelled"
			ticketsDo = "move each ticket to done once its work is accepted (POST /tickets/{id}/transition, or POST /tickets/bulk/close), cancel it, or move it to another wave with PUT /waves/{id}/tickets and a reason"
		case models.WaveStatusCancelled:
			verb = "cancelled"
		}
		what, do := describeUnfinished(unfinished.Unfinished, tickets, ticketsDo)
		return fmt.Errorf("wave %s cannot be %s while it has %s; %s first", wave.DisplayID, verb, what, do)
	}
	return err
}

// waveCreateRefusal words the repository's refusal of a new wave.
func waveCreateRefusal(lane *models.Lane, err error) error {
	var submitted *repository.GateSubmittedError
	switch {
	case errors.Is(err, repository.ErrLaneClosed):
		return fmt.Errorf("lane %s is closed or abandoned: a finished lane takes no new wave", lane.DisplayID)
	case errors.As(err, &submitted):
		return fmt.Errorf("lane %s takes no new wave while its gate %s is submitted: the owner is deciding on the lane as it stands. "+
			"To change the plan, take the submission back with POST /gates/%s/withdraw", lane.DisplayID, submitted.Gate, submitted.Gate)
	}
	return err
}

// requiredGateRefusal words the repository's refusal of a required gate that
// was found unusable in the transaction of the write: another request changed
// a lane after this one was checked.
func requiredGateRefusal(err error) error {
	switch {
	case errors.Is(err, repository.ErrRequiredGateInvalid):
		return &InvalidFieldError{Field: requiredGateField, Message: "expected a gate of another lane of this project"}
	case errors.Is(err, repository.ErrRequiredGateCycle):
		return &InvalidFieldError{Field: requiredGateField, Message: "the gate's lane now waits, directly or through other lanes, on this lane, so neither could start: " +
			"another request set that requirement while this one was being handled; read the lanes and choose again"}
	case errors.Is(err, repository.ErrRequiredGateAbandoned):
		return &InvalidFieldError{Field: requiredGateField, Message: "the gate's lane is abandoned and the gate is not approved, so it never will be: " +
			"the lane was abandoned while this request was being handled"}
	}
	return err
}
