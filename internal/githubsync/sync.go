package githubsync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// Store is what the sync reads and writes in Hadron. The real one
// (NewStore) goes through the service layer, so an event the sync records
// meets the same deduplication and the same merged_means_done rule as one a
// coordinator posts.
type Store interface {
	// Projects returns the projects that have github_sync on.
	Projects(ctx context.Context) ([]models.Project, error)
	// Ticket finds a project's ticket by display id. It returns nil for a
	// ticket that does not exist or was deleted.
	Ticket(ctx context.Context, projectID uuid.UUID, displayID string) (*models.Ticket, error)
	// Events returns a ticket's events.
	Events(ctx context.Context, ticketID uuid.UUID) ([]models.TicketEvent, error)
	// Record stores an event with source github_sync; see
	// service.TicketEventService.RecordFromGitHub.
	Record(ctx context.Context, projectID, ticketID uuid.UUID, req models.CreateTicketEventRequest, queueOrdinal int) (*models.TicketEvent, bool, error)
	// Note writes an entry to the ticket's log unless one with the same mark
	// is there, and says whether it wrote.
	Note(ctx context.Context, ticket *models.Ticket, mark, message string, metadata map[string]any) (bool, error)
}

// Options are a run's settings.
type Options struct {
	// LookBack is how far back a run reads closed pull requests: those
	// updated since then. Open pull requests are all read.
	LookBack time.Duration
	// MaxPages bounds each list of pull requests, at a hundred a page.
	MaxPages int
	// MergeQueue reads each pull request's history for merge queue events.
	MergeQueue bool
	// DryRun reads and decides but records nothing.
	DryRun bool
	// Project restricts the run to one project, by slug.
	Project string
	// Now is the clock.
	Now func() time.Time
}

// Summary counts what a run did.
type Summary struct {
	Projects       int
	PullRequests   int // read from GitHub
	Named          int // of those, naming at least one known ticket
	Recorded       int // events stored
	Known          int // events the ticket already had
	Notes          int // log entries written for partial mentions and closed pull requests
	UnknownTickets int // keys that name no ticket of the project
	Moved          int // tickets an event moved (merged_means_done)
	Stopped        *StopError
}

// queueSettle is how long a removal from the merge queue must be old before
// it is read as a drop. GitHub takes a pull request out of the queue a moment
// before it marks it merged, so a removal seen in that moment is not yet
// known to be a drop.
const queueSettle = time.Minute

// Syncer runs the sync.
type Syncer struct {
	GitHub *Client
	Store  Store
	Opts   Options
	// Out gets one line for each thing recorded and one for each project.
	Out io.Writer

	summary Summary
}

func (s *Syncer) now() time.Time {
	if s.Opts.Now != nil {
		return s.Opts.Now()
	}
	return time.Now()
}

func (s *Syncer) say(format string, args ...any) {
	fmt.Fprintln(s.Out, s.GitHub.redact(fmt.Sprintf(format, args...)))
}

// Run syncs every project that has github_sync on. A project or a pull request
// that fails does not stop the others; the errors are returned together. When GitHub's rate
// limit or the run's own limit is reached the run stops, which is no error, and
// Summary.Stopped says why: the next run carries on, since nothing that is
// already recorded is recorded or asked for again.
func (s *Syncer) Run(ctx context.Context) (Summary, error) {
	projects, err := s.Store.Projects(ctx)
	if err != nil {
		return s.summary, fmt.Errorf("read the projects: %w", err)
	}
	var failures []error
	for i := range projects {
		project := &projects[i]
		if s.Opts.Project != "" && project.Slug != s.Opts.Project {
			continue
		}
		// The setting says the project wants the sync; without a repository
		// there is nothing to read, which is not a failure of the run.
		if strings.TrimSpace(project.Repository) == "" {
			s.say("project %s has github_sync on and no repository: skipped", project.Slug)
			continue
		}
		s.summary.Projects++
		for _, err := range s.syncProject(ctx, project) {
			var stop *StopError
			if errors.As(err, &stop) {
				s.summary.Stopped = stop
				continue
			}
			failures = append(failures, fmt.Errorf("project %s: %w", project.Slug, err))
		}
		if s.summary.Stopped != nil || ctx.Err() != nil {
			break
		}
	}
	return s.summary, errors.Join(failures...)
}

// syncProject reads one project's repository and returns everything that went
// wrong. A pull request that fails does not keep the ones after it from being
// read; a *StopError and the end of ctx do, and are the last error then.
//
// Nothing is kept between runs: no cursor, no list of what was seen. Each run
// reads every open pull request and the closed ones updated within LookBack,
// and the ticket's own events say what is already recorded. A run that was
// missed, cut short or rate limited therefore needs no repair, as long as the
// next one comes within LookBack of a pull request closing.
func (s *Syncer) syncProject(ctx context.Context, project *models.Project) (failures []error) {
	if project.Code == "" {
		return []error{errors.New("the project has no code, so no ticket key to look for")}
	}
	owner, repo, err := ParseRepository(project.Repository)
	if err != nil {
		return []error{err}
	}
	since := s.now().Add(-s.Opts.LookBack)

	// Closed first: a merge is the event that matters most, and once it is
	// recorded the pull request costs no request in later runs.
	closed, err := s.GitHub.listPulls(ctx, owner, repo, "closed", since, s.Opts.MaxPages)
	if err != nil {
		return []error{err}
	}
	open, err := s.GitHub.listPulls(ctx, owner, repo, "open", time.Time{}, s.Opts.MaxPages)
	if err != nil {
		return []error{err}
	}
	s.summary.PullRequests += len(closed) + len(open)

	tickets := map[string]*models.Ticket{}
	recorded, known := s.summary.Recorded, s.summary.Known
	for _, list := range [][]pullRequest{closed, open} {
		// Oldest first, so that a ticket's events are written in the order
		// they happened.
		for i := len(list) - 1; i >= 0; i-- {
			err := s.syncPullRequest(ctx, project, owner, repo, &list[i], since, tickets)
			if err == nil {
				continue
			}
			failures = append(failures, fmt.Errorf("pull request #%d: %w", list[i].Number, err))
			var stop *StopError
			if errors.As(err, &stop) || ctx.Err() != nil {
				return failures
			}
		}
	}
	s.say("project %s (%s/%s): %d pull requests read, %d events recorded, %d already known",
		project.Slug, owner, repo, len(closed)+len(open), s.summary.Recorded-recorded, s.summary.Known-known)
	return failures
}

// target is a ticket a pull request names in full, with what the ticket
// already has about that pull request.
type target struct {
	ticket *models.Ticket
	events []models.TicketEvent
}

// has reports whether the ticket has an event of the type for the pull
// request that fits.
func (t *target) has(eventType models.EventType, number int, fits func(models.EventData) bool) bool {
	for _, e := range t.events {
		if e.Type != eventType {
			continue
		}
		if n, ok := models.EventNumber(e.Data["pr_number"]); !ok || n != fmt.Sprint(number) {
			continue
		}
		if fits == nil || fits(e.Data) {
			return true
		}
	}
	return false
}

// count is how many events of the type the ticket has for the pull request.
func (t *target) count(eventType models.EventType, number int) int {
	n := 0
	t.has(eventType, number, func(models.EventData) bool { n++; return false })
	return n
}

// syncPullRequest records what one pull request says about the tickets it
// names. What it does, by the pull request's state:
//
//   - A ticket named as partial gets a line in its log when the pull request
//     is first seen and another when it merges. No event is recorded for it
//     and it never moves.
//   - Open: pr_opened, the result of CI on its head commit once CI has
//     finished, and its merge queue history.
//   - Merged: the same, then merged with the merge commit. A pull request
//     whose merged event is already on every ticket it names is passed over
//     without a request.
//   - Closed without merging: no event. A ticket that has the pull request's
//     pr_opened event gets a line in its log saying it was closed; nothing
//     moves, since the work may continue in another pull request.
func (s *Syncer) syncPullRequest(ctx context.Context, project *models.Project, owner, repo string, pr *pullRequest, since time.Time, tickets map[string]*models.Ticket) error {
	var full []*target
	var partial []*models.Ticket
	for _, mention := range Mentions(project.Code, pr.Title, pr.Body, pr.Head.Ref) {
		ticket, looked := tickets[mention.Key]
		if !looked {
			var err error
			if ticket, err = s.Store.Ticket(ctx, project.ID, mention.Key); err != nil {
				return err
			}
			tickets[mention.Key] = ticket
			if ticket == nil {
				s.summary.UnknownTickets++
			}
		}
		if ticket == nil {
			continue
		}
		if mention.Partial {
			partial = append(partial, ticket)
			continue
		}
		events, err := s.Store.Events(ctx, ticket.ID)
		if err != nil {
			return err
		}
		full = append(full, &target{ticket: ticket, events: events})
	}
	if len(full)+len(partial) == 0 {
		return nil
	}
	s.summary.Named++

	for _, ticket := range partial {
		if err := s.note(ctx, ticket, pr, "mentioned",
			"Pull request #%d names this ticket as partial (%s): %s. It is logged only: no event is recorded and the ticket does not move.",
			pr.Number, pr.HTMLURL, oneLine(pr.Title)); err != nil {
			return err
		}
		if pr.merged() {
			if err := s.note(ctx, ticket, pr, "merged",
				"Pull request #%d, which names this ticket as partial, merged as %s (%s). The ticket stays %s.",
				pr.Number, models.ShortSHA(pr.MergeCommitSHA), pr.HTMLURL, ticket.Status); err != nil {
				return err
			}
		}
	}
	if len(full) == 0 {
		return nil
	}

	if !pr.open() && !pr.merged() {
		for _, t := range full {
			if !t.has(models.EventTypePROpened, pr.Number, nil) {
				continue
			}
			if err := s.note(ctx, t.ticket, pr, "closed",
				"Pull request #%d was closed without merging (%s). The ticket stays %s.",
				pr.Number, pr.HTMLURL, t.ticket.Status); err != nil {
				return err
			}
		}
		return nil
	}

	// A merge that every ticket has is a pull request that is done with.
	done := pr.merged()
	for _, t := range full {
		done = done && t.has(models.EventTypeMerged, pr.Number, nil)
	}
	if done {
		return nil
	}

	for _, t := range full {
		if t.has(models.EventTypePROpened, pr.Number, nil) {
			continue
		}
		data := models.EventData{"pr_number": pr.Number, "pr_url": pr.HTMLURL}
		if pr.Head.Ref != "" {
			data["branch"] = pr.Head.Ref
		}
		if err := s.record(ctx, project, t, models.EventTypePROpened, data, pr.CreatedAt, 0); err != nil {
			return err
		}
	}
	if err := s.syncCI(ctx, project, owner, repo, pr, since, full); err != nil {
		return err
	}
	if s.Opts.MergeQueue && (pr.merged() || !pr.UpdatedAt.Before(since)) {
		if err := s.syncQueue(ctx, project, owner, repo, pr, full); err != nil {
			return err
		}
	}
	if !pr.merged() {
		return nil
	}
	if pr.MergeCommitSHA == "" {
		s.say("pull request #%d is merged but GitHub gave no merge commit yet; it is read again next run", pr.Number)
		return nil
	}
	for _, t := range full {
		if t.has(models.EventTypeMerged, pr.Number, nil) {
			continue
		}
		data := models.EventData{"pr_number": pr.Number, "commit_sha": pr.MergeCommitSHA}
		if err := s.record(ctx, project, t, models.EventTypeMerged, data, *pr.MergedAt, 0); err != nil {
			return err
		}
	}
	return nil
}

// syncCI records the result of CI on the pull request's head commit, once CI
// has finished. While it is pending nothing is recorded and the next run
// looks again.
//
// GitHub does not change a pull request's updated time when CI finishes, so
// every open pull request is asked about, with two exceptions that save
// requests: a commit the tickets already have a result for is not asked about
// again once the pull request has gone LookBack without an update (a re-run
// on such a commit is then missed), and a merged pull request is asked about
// once.
func (s *Syncer) syncCI(ctx context.Context, project *models.Project, owner, repo string, pr *pullRequest, since time.Time, full []*target) error {
	if pr.Head.SHA == "" {
		return nil
	}
	sha := models.ShortSHA(pr.Head.SHA)
	onCommit := func(result models.CIResult) func(models.EventData) bool {
		return func(data models.EventData) bool {
			stored, _ := data["result"].(string)
			return models.ShortSHA(data["head_sha"]) == sha && (result == "" || stored == string(result))
		}
	}
	if pr.open() && pr.UpdatedAt.Before(since) {
		settled := true
		for _, t := range full {
			settled = settled && t.has(models.EventTypeCI, pr.Number, onCommit(""))
		}
		if settled {
			return nil
		}
	}

	runs, err := s.GitHub.workflowRuns(ctx, owner, repo, pr.Head.SHA)
	if err != nil {
		return err
	}
	status, err := s.GitHub.commitStatus(ctx, owner, repo, pr.Head.SHA)
	if err != nil {
		return err
	}
	ci := outcome(runs, status)
	if ci.Result == "" {
		return nil
	}
	for _, t := range full {
		if t.has(models.EventTypeCI, pr.Number, onCommit(ci.Result)) {
			continue
		}
		data := models.EventData{
			"result":    string(ci.Result),
			"minutes":   ci.minutes(),
			"pr_number": pr.Number,
			"head_sha":  strings.ToLower(pr.Head.SHA),
		}
		if err := s.record(ctx, project, t, models.EventTypeCI, data, ci.Finished, 0); err != nil {
			return err
		}
	}
	return nil
}

// syncQueue records the pull request's merge queue history: a merge_queued
// for each time it was added to the queue, and a merge_dropped for each time
// it was taken out without merging.
//
// GitHub also takes a pull request out of the queue when it merges it, about
// a second before the merge. That removal is not a drop: a removal within
// queueSettle before the merge is passed over, and so is one younger than
// queueSettle on a pull request that is still open, which the next run reads
// again. GitHub's REST history gives no reason for a removal, so every drop
// is recorded with the reason failure.
func (s *Syncer) syncQueue(ctx context.Context, project *models.Project, owner, repo string, pr *pullRequest, full []*target) error {
	history, err := s.GitHub.issueEvents(ctx, owner, repo, pr.Number)
	if err != nil {
		return err
	}
	// A ticket that already has as many queueings (or drops) of the pull
	// request as the history has so far is not asked to record another.
	queued, dropped := 0, 0
	for _, entry := range history {
		switch entry.Event {
		case "added_to_merge_queue":
			queued++
			for _, t := range full {
				if t.count(models.EventTypeMergeQueued, pr.Number) >= queued {
					continue
				}
				data := models.EventData{"pr_number": pr.Number}
				if err := s.record(ctx, project, t, models.EventTypeMergeQueued, data, entry.CreatedAt, queued); err != nil {
					return err
				}
			}
		case "removed_from_merge_queue":
			if queued == 0 {
				continue
			}
			if pr.merged() {
				if gap := pr.MergedAt.Sub(entry.CreatedAt); gap >= -queueSettle && gap <= queueSettle {
					continue
				}
			} else if s.now().Sub(entry.CreatedAt) < queueSettle {
				continue
			}
			dropped++
			for _, t := range full {
				if t.count(models.EventTypeMergeDropped, pr.Number) >= dropped {
					continue
				}
				data := models.EventData{"reason": string(models.MergeDropReasonFailure), "pr_number": pr.Number}
				if err := s.record(ctx, project, t, models.EventTypeMergeDropped, data, entry.CreatedAt, queued); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// record stores one event on one ticket and counts it.
func (s *Syncer) record(ctx context.Context, project *models.Project, t *target, eventType models.EventType, data models.EventData, at time.Time, queueOrdinal int) error {
	if s.Opts.DryRun {
		s.summary.Recorded++
		s.say("%s %s: would record %s for pull request #%v", project.Slug, t.ticket.DisplayID, eventType, data["pr_number"])
		return nil
	}
	req := models.CreateTicketEventRequest{Type: eventType, Data: data}
	if !at.IsZero() {
		// GitHub's clock and this one may differ; an event is never in the
		// future.
		if now := s.now(); at.After(now) {
			at = now
		}
		req.OccurredAt = &at
	}
	event, created, err := s.Store.Record(ctx, project.ID, t.ticket.ID, req, queueOrdinal)
	if err != nil {
		return fmt.Errorf("record %s on %s: %w", eventType, t.ticket.DisplayID, err)
	}
	t.events = append(t.events, *event)
	if !created {
		s.summary.Known++
		return nil
	}
	s.summary.Recorded++
	line := fmt.Sprintf("%s %s: recorded %s for pull request #%v", project.Slug, t.ticket.DisplayID, eventType, data["pr_number"])
	if event.Transition != nil {
		s.summary.Moved++
		line += fmt.Sprintf("; ticket moved from %s to %s", event.Transition.From, event.Transition.To)
	}
	s.say("%s", line)
	return nil
}

// note writes a line to a ticket's log, once for each pull request and kind.
func (s *Syncer) note(ctx context.Context, ticket *models.Ticket, pr *pullRequest, kind, format string, args ...any) error {
	if s.Opts.DryRun {
		return nil
	}
	mark := fmt.Sprintf("pr:%d:%s", pr.Number, kind)
	wrote, err := s.Store.Note(ctx, ticket, mark, fmt.Sprintf(format, args...), map[string]any{
		"source": string(models.EventSourceGitHubSync), "pr_number": pr.Number, "pr_url": pr.HTMLURL, "note": kind,
	})
	if err != nil {
		return fmt.Errorf("log on %s: %w", ticket.DisplayID, err)
	}
	if wrote {
		s.summary.Notes++
		s.say("%s: logged pull request #%d (%s)", ticket.DisplayID, pr.Number, kind)
	}
	return nil
}

// oneLine is a title fit for a log line.
func oneLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	return shorten(text, 120)
}

// shorten cuts a text to at most n bytes, between two characters, and says with
// an ellipsis that it did.
func shorten(text string, n int) string {
	if len(text) <= n {
		return text
	}
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n] + "..."
}
