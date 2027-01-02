package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// LookupService finds a record of a project by its reference alone: what
// kind of record it is follows from the reference.
type LookupService struct {
	tickets   *repository.TicketRepo
	specs     *repository.SpecRepo
	runs      *AgentRunService
	lanes     *LaneService
	decisions *DecisionService
	short     *ShortReferenceService
	notes     *MemoryService

	benchmarks *BenchmarkService
}

func NewLookupService(tickets *repository.TicketRepo, specs *repository.SpecRepo, runs *AgentRunService,
	lanes *LaneService, decisions *DecisionService, short *ShortReferenceService, notes *MemoryService, benchmarks *BenchmarkService) *LookupService {
	return &LookupService{tickets: tickets, specs: specs, runs: runs, lanes: lanes, decisions: decisions, short: short, notes: notes, benchmarks: benchmarks}
}

// Found is the record a reference names: one of its fields is set.
type Found struct {
	TicketID *uuid.UUID
	Spec     *models.Spec
	Run      *models.AgentRunView
	Lane     *models.Lane
	Wave     *models.Wave
	Gate     *models.Gate
	Decision *models.DecisionDetail
	Note     *models.ProjectMemory

	Benchmark *models.BenchmarkStatus
}

// NoSuchRecordError says that a reference names nothing in the project.
// Alike are the lanes and specs that have its words in their name.
type NoSuchRecordError struct {
	Ref   string
	Alike []string
	// Notes says that the project has notes, which have references too.
	Notes bool
}

func (e *NoSuchRecordError) Error() string {
	if len(e.Alike) > 0 {
		return fmt.Sprintf("no record %q in this project; by that name there is %s", e.Ref, strings.Join(e.Alike, ", "))
	}
	note := ""
	if e.Notes {
		note = ", HDN-N12 (note)"
	}
	return fmt.Sprintf("no record %q in this project: a reference looks like HDN-12 (task), HDN-S3 (spec), HDN-L1 (lane), "+
		"HDN-L1-W2 (wave), HDN-L1-G1 (gate), HDN-R7 (run), HDN-B3 (benchmark)%s or is a decision's key", e.Ref, note)
}

// Find returns the record ref names, in any case. A decision's key can look
// like another reference; the other record is found first. A ticket's UUID
// is a reference too, for a ticket from before projects had codes. So is the
// whole name of a lane or a spec, when only one has it.
func (s *LookupService) Find(ctx context.Context, project *models.Project, ref string) (*Found, error) {
	ref = strings.TrimSpace(ref)
	out := &Found{}
	upper := strings.ToUpper(ref)
	id, notUUID := uuid.Parse(ref)
	_, isLane := models.ParseLaneRef(upper)
	_, isWave := models.ParseWaveRef(upper)
	_, isGate := models.ParseGateRef(upper)
	kind, _, _, isShort := models.ParseShortRef(ref)
	// A memory has a reference only where the project keeps notes.
	isShort = isShort && (kind != models.ShortRefNote || project.Settings.KeepsNotes())

	var err error
	switch {
	case notUUID == nil:
		if _, err = s.tickets.GetByID(ctx, project.ID, id); err == nil {
			out.TicketID = &id
		}
	case isLane:
		out.Lane, err = s.lanes.ResolveLane(ctx, project.ID, upper)
	case isWave:
		out.Wave, err = s.lanes.ResolveWave(ctx, project.ID, upper)
	case isGate:
		out.Gate, err = s.lanes.ResolveGate(ctx, project.ID, upper)
	case isShort:
		if id, err = s.short.Resolve(ctx, project, kind, ref); err != nil {
			break
		}
		switch kind {
		case models.ShortRefSpec:
			out.Spec, err = s.specs.GetByID(ctx, project.ID, id)
		case models.ShortRefBenchmark:
			out.Benchmark, err = s.benchmarks.Get(ctx, project, ref, "")
		case models.ShortRefNote:
			out.Note, err = s.notes.Get(ctx, project, id)
		default:
			out.Run, err = s.runs.Get(ctx, project.ID, id)
		}
	default:
		if id, err = s.tickets.GetIDByDisplayID(ctx, project.ID, upper); err == nil {
			out.TicketID = &id
		}
	}
	var unknown *UnknownReferenceError
	if !errors.Is(err, pgx.ErrNoRows) && !errors.As(err, &unknown) {
		if err != nil {
			return nil, err
		}
		return out, nil
	}

	decision, err := s.decisions.Get(ctx, project.ID, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.byName(ctx, project, ref)
	}
	if err != nil {
		return nil, err
	}
	return &Found{Decision: decision}, nil
}

// byName finds the lane or spec called name, in any case. With none or more
// than one of that name the refusal lists those that come near.
func (s *LookupService) byName(ctx context.Context, project *models.Project, name string) (*Found, error) {
	refused := &NoSuchRecordError{Ref: name, Notes: project.Settings.KeepsNotes()}
	words := strings.Fields(name)
	if len(words) == 0 {
		return nil, refused
	}
	few := models.PaginationParams{Page: 1, PerPage: 100}
	lanes, _, err := s.lanes.ListLanes(ctx, project.ID, nil, words, few)
	if err != nil {
		return nil, err
	}
	specs, _, err := s.specs.List(ctx, project.ID, models.SpecFilter{Words: words}, few)
	if err != nil {
		return nil, err
	}
	var named []*Found
	near := func(ref, title string, found *Found) {
		if strings.EqualFold(title, name) {
			named = append(named, found)
		}
		if len(refused.Alike) < 5 {
			refused.Alike = append(refused.Alike, fmt.Sprintf("%s %q", ref, title))
		}
	}
	for i := range lanes {
		near(lanes[i].DisplayID, lanes[i].Name, &Found{Lane: &lanes[i]})
	}
	for i := range specs {
		if containsWords(specs[i].Title, words) {
			near(specs[i].DisplayID, specs[i].Title, &Found{Spec: &specs[i]})
		}
	}
	if len(named) == 1 {
		return named[0], nil
	}
	return nil, refused
}

// containsWords reports whether text has every one of words in it, in any
// case.
func containsWords(text string, words []string) bool {
	text = strings.ToLower(text)
	for _, w := range words {
		if !strings.Contains(text, strings.ToLower(w)) {
			return false
		}
	}
	return true
}

// Task returns the id of the ticket ref names. Another kind of record is
// refused with what it is.
func (s *LookupService) Task(ctx context.Context, project *models.Project, ref string) (uuid.UUID, error) {
	found, err := s.Find(ctx, project, ref)
	if err != nil {
		return uuid.Nil, err
	}
	if found.TicketID == nil {
		return uuid.Nil, fmt.Errorf("%s is a %s, not a task", strings.TrimSpace(ref), found.kind())
	}
	return *found.TicketID, nil
}

func (f *Found) kind() string {
	switch {
	case f.Spec != nil:
		return "spec"
	case f.Run != nil:
		return "run"
	case f.Lane != nil:
		return "lane"
	case f.Wave != nil:
		return "wave"
	case f.Gate != nil:
		return "gate"
	case f.Decision != nil:
		return "decision"
	case f.Note != nil:
		return "note"
	}
	return "task"
}

// Get returns one run with the names of its lane, wave and ticket.
func (s *AgentRunService) Get(ctx context.Context, projectID, id uuid.UUID) (*models.AgentRunView, error) {
	run, err := s.runs.GetByID(ctx, projectID, id)
	if err != nil {
		return nil, err
	}
	return s.names(projectID).fill(ctx, runView(run, time.Now())), nil
}
