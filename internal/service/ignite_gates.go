package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// WithGates gives the briefing its gates: the ones awaiting the owner, and
// under each active lane the gate that lane is working towards.
func (s *IgniteService) WithGates(gates *repository.GateRepo) *IgniteService {
	s.gateRepo = gates
	return s
}

// igniteAwaitingGates is how many submitted gates the briefing lists.
const igniteAwaitingGates = 10

// loadGates reads the project's gates that are not approved, in one query:
// the submitted ones, longest wait first, for their own section, and each
// lane's open or rejected gate for the lane's part of the Lanes section.
func (s *IgniteService) loadGates(ctx context.Context, project *models.Project, lb *laneBriefing) error {
	if s.gateRepo == nil {
		return nil
	}
	gates, err := s.gateRepo.List(ctx, project.ID,
		[]models.GateStatus{models.GateStatusOpen, models.GateStatusSubmitted, models.GateStatusRejected})
	if err != nil {
		return fmt.Errorf("list gates: %w", err)
	}
	lb.gates = map[uuid.UUID]models.Gate{}
	for _, g := range gates {
		if g.Status.AwaitsOwner() {
			lb.awaiting = append(lb.awaiting, g)
		} else {
			// A lane has one gate that is not approved.
			lb.gates[g.LaneID] = g
		}
	}
	sort.SliceStable(lb.awaiting, func(i, j int) bool {
		return lb.awaiting[i].SubmittedAt.Before(*lb.awaiting[j].SubmittedAt)
	})
	return nil
}

// writeAwaitingGates writes the gates that are submitted and wait for the
// owner's decision, the one that has waited longest first: the gate, its
// lane, what it asks, who submitted it and how long ago. It writes nothing
// when there are none.
func (lb *laneBriefing) writeAwaitingGates(b *strings.Builder, now time.Time) {
	if len(lb.awaiting) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## Gates awaiting the owner (%d)\n", len(lb.awaiting))
	for i, g := range lb.awaiting {
		if i == igniteAwaitingGates {
			fmt.Fprintf(b, "(%d more)\n", len(lb.awaiting)-i)
			break
		}
		fmt.Fprintf(b, "- %s (lane %s): %s. Submitted by %s, round %d, waiting %s.\n",
			g.DisplayID, g.LaneDisplayID, oneLine(g.Title, igniteTitleLength), g.SubmittedBy, g.Round, waited(now, *g.SubmittedAt))
	}
	fmt.Fprintf(b, "(Only the owner decides a gate, with an owner key: an agent does not approve or reject one, its own least of all. "+
		"The lane is at_gate: it is not moved by hand and takes no new wave or run while it waits. Read a gate with GET %s/gates/<gate> (hadron gate show <gate>); "+
		"to change one that is submitted, take it back first with POST %s/gates/<gate>/withdraw (hadron gate withdraw <gate>).)\n", lb.base, lb.base)
}

// writeLaneGate writes, for an active lane, where its gate stands: the
// owner's notes when the gate was rejected, which are what the coordinator
// has to act on, or how much of an open gate's checklist is left. writeLane
// puts a rejection at the head of the lane and an open gate at its foot.
func (lb *laneBriefing) writeLaneGate(b *strings.Builder, l *models.Lane, now time.Time) {
	g, has := lb.gates[l.ID]
	if !has {
		return
	}
	gateAddr := lb.base + "/gates/" + g.DisplayID
	if g.Status == models.GateStatusRejected {
		fmt.Fprintf(b, "GATE REJECTED: %s, by %s %s ago (round %d). The owner asks: %s\n",
			g.DisplayID, g.DecidedBy, waited(now, *g.DecidedAt), g.Round, oneLine(g.DecisionNotes, igniteGoalLength))
		fmt.Fprintf(b, "Do what the notes ask, then submit the same gate again: GET %s (hadron gate show %s); POST %s/submit {\"evidence\":\"...\"} (hadron gate submit %s --evidence=\"...\").\n",
			gateAddr, g.DisplayID, gateAddr, g.DisplayID)
		return
	}
	fmt.Fprintf(b, "Gate %s is open, %s: %s. Read it with GET %s (hadron gate show %s); submit it for the owner when the lane's work is done.\n",
		g.DisplayID, counted(g.OpenItems, "open item"), oneLine(g.Title, igniteTitleLength), gateAddr, g.DisplayID)
}

// writeLaneAtGate writes a lane whose gate is with the owner, in a few
// lines: what the lane is for, what its coordinator said comes next, what
// the gate waits for (who submitted it, when, in which round, and how much
// of its checklist is open), and that there is nothing to do on it but wait,
// or take the submission back. Its waves are counted by status and not
// listed: a gate is submitted only when every wave is closed or cancelled
// and no run is running.
//
// A lane can also be moved to at_gate by hand, with no gate submitted. Then
// nobody is waiting on the owner, and the lane says so and how it returns to
// active.
func (lb *laneBriefing) writeLaneAtGate(b *strings.Builder, l *models.Lane, now time.Time) {
	laneAddr := lb.base + "/lanes/" + l.DisplayID
	fmt.Fprintf(b, "### %s %s (%s)\n", l.DisplayID, oneLine(l.Name, igniteTitleLength), l.Status)
	if l.Goal != "" {
		goal, cut := goalText(l.Goal)
		fmt.Fprintf(b, "Goal: %s\n", goal)
		if cut {
			fmt.Fprintf(b, "(The goal is longer than %d characters and is cut at a sentence: the whole of it is in GET %s)\n", igniteGoalLength, laneAddr)
		}
	}
	if l.Next == "" {
		b.WriteString("Next: not set\n")
	} else {
		said := ""
		if l.NextUpdatedAt != nil {
			said = fmt.Sprintf(" (said %s ago)", waited(now, *l.NextUpdatedAt))
		}
		next, cut := goalText(l.Next)
		fmt.Fprintf(b, "Next: %s%s\n", next, said)
		if cut {
			fmt.Fprintf(b, "(Next is longer than %d characters and is cut at a sentence: the whole of it is in GET %s)\n", igniteGoalLength, laneAddr)
		}
	}
	coordinator := "no coordinator named"
	if l.Coordinator != "" {
		coordinator = "coordinator " + l.Coordinator
	}
	waves := "no waves"
	if all := lb.waves[l.ID]; len(all) > 0 {
		var parts []string
		for _, status := range models.WaveStatuses {
			n := 0
			for _, w := range all {
				if w.Status == status {
					n++
				}
			}
			if n > 0 {
				parts = append(parts, fmt.Sprintf("%d %s", n, status))
			}
		}
		waves = "waves: " + strings.Join(parts, ", ")
	}
	read := fmt.Sprintf("the lane: GET %s (hadron lane show %s)", laneAddr, l.DisplayID)

	var gate *models.Gate
	for i := range lb.awaiting {
		if lb.awaiting[i].LaneID == l.ID {
			gate = &lb.awaiting[i]
			break
		}
	}
	if gate == nil {
		fmt.Fprintf(b, "At its gate with no gate submitted: the lane was moved to at_gate by hand, so nothing here waits on the owner (%s; %s). "+
			"It takes no new wave or run as it is; to work on it, return it to active: POST %s/transition {\"status\":\"active\"}. Read %s.\n",
			coordinator, waves, laneAddr, read)
		return
	}
	gateAddr := lb.base + "/gates/" + gate.DisplayID
	fmt.Fprintf(b, "At its gate: %s %q waits for the owner's decision, submitted by %s %s ago, round %d, %s (%s; %s).\n",
		gate.DisplayID, oneLine(gate.Title, igniteTitleLength), gate.SubmittedBy, waited(now, *gate.SubmittedAt), gate.Round,
		counted(gate.OpenItems, "open item"), coordinator, waves)
	fmt.Fprintf(b, "Nothing is to be done on this lane but wait: the owner approves, which closes it, or rejects, which returns it to active with notes. "+
		"To change what was submitted, take it back first: POST %s/withdraw {\"reason\":\"...\"} (hadron gate withdraw %s --reason=...). Read the gate: GET %s (hadron gate show %s); %s.\n",
		gateAddr, gate.DisplayID, gateAddr, gate.DisplayID, read)
}
