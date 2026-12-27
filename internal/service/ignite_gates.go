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
// has to act on, or how much of an open gate's checklist is left.
func (lb *laneBriefing) writeLaneGate(b *strings.Builder, l *models.Lane, now time.Time) {
	g, has := lb.gates[l.ID]
	if !has {
		return
	}
	gateAddr := lb.base + "/gates/" + g.DisplayID
	if g.Status == models.GateStatusRejected {
		fmt.Fprintf(b, "Gate %s was rejected by %s %d min ago (round %d). The owner's notes: %s\n",
			g.DisplayID, g.DecidedBy, minutesSince(now, *g.DecidedAt), g.Round, oneLine(g.DecisionNotes, igniteGoalLength))
		fmt.Fprintf(b, "Do what the notes ask, then submit the same gate again: GET %s (hadron gate show %s); POST %s/submit {\"evidence\":\"...\"} (hadron gate submit %s --evidence=\"...\").\n",
			gateAddr, g.DisplayID, gateAddr, g.DisplayID)
		return
	}
	fmt.Fprintf(b, "Gate %s is open, %s: %s. Read it with GET %s (hadron gate show %s); submit it for the owner when the lane's work is done.\n",
		g.DisplayID, counted(g.OpenItems, "open item"), oneLine(g.Title, igniteTitleLength), gateAddr, g.DisplayID)
}
