package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// This file is how an event reported twice, once by a coordinator and once by
// the GitHub sync, is found to be one event when the two reports cannot carry
// the same dedupe key: the coordinator counts CI attempts and reports when it
// gets to it, and the sync knows commits and GitHub's own times. Every rule
// here ends in one of two ways: the new report is a duplicate of a stored
// event (which may take a field the new report knows and it did not), or it
// is stored.

// pairSkew is how far two clocks may differ when the times of two reports
// are compared: the reporter's and GitHub's.
const pairSkew = "interval '1 minute'"

// storedPullRequest is the pull request of a stored ci event, as text: the
// one in its data, or for an event stored without one the pull request the
// ticket had opened last when it occurred.
func storedPullRequest(alias string) string {
	return `COALESCE(` + alias + `.data->>'pr_number', ` + pullRequestBefore(alias+".ticket_id", alias+".occurred_at") + `)`
}

// storedDropPullRequest is the pull request of a stored merge_dropped event,
// as text: the one in its data, or for one stored without it the pull request
// of the ticket's newest merge_queued event at or before it.
func storedDropPullRequest(alias string) string {
	return `COALESCE(` + alias + `.data->>'pr_number',
	         (SELECT q.data->>'pr_number' FROM ticket_events q
	           WHERE q.ticket_id = ` + alias + `.ticket_id AND q.type = 'merge_queued' AND q.occurred_at <= ` + alias + `.occurred_at
	           ORDER BY q.occurred_at DESC, q.created_at DESC, q.id DESC LIMIT 1))`
}

// QueuedPullRequestAt returns the pull request of the ticket's newest
// merge_queued event at or before an instant (now when at is nil), and 0 when
// the ticket had none.
func (r *TicketEventRepo) QueuedPullRequestAt(ctx context.Context, e *models.TicketEvent) (int, error) {
	var instant any // NULL is now
	if !e.OccurredAt.IsZero() {
		instant = e.OccurredAt
	}
	var number *int
	err := r.pool.QueryRow(ctx,
		`SELECT (q.data->>'pr_number')::int FROM ticket_events q
		  WHERE q.ticket_id = $1 AND q.type = 'merge_queued' AND q.occurred_at <= COALESCE($2, NOW())
		  ORDER BY q.occurred_at DESC, q.created_at DESC, q.id DESC LIMIT 1`, e.TicketID, instant).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil || number == nil {
		return 0, err
	}
	return *number, nil
}

// placeInQueue fills e.QueueRound for a merge_queued or merge_dropped event:
// its place in its pull request's history of queueing and dropping, which
// its dedupe key is made of.
//
// A reporter that does not know the history is placed by the times of the
// events the ticket has: a queueing by the number of drops of its pull
// request at or before it, a drop by the number of queueings of its pull
// request at or before it.
//
// The GitHub sync knows the pull request's history and says which queueing
// this is, or which queueing the drop followed (QueueOrdinal). It is placed
// by that, which is the round a coordinator reporting each event as it
// happened gets: so the two agree whichever comes first, and a sync that
// reports an hour late still gets the key of the event it reports.
func placeInQueue(ctx context.Context, q querier, e *models.TicketEvent, occurredAt any) error {
	counterpart := queueCounterpart(e.Type)
	if counterpart == "" {
		return nil
	}
	pr, named := models.EventNumber(e.Data["pr_number"])
	switch {
	case !named:
		// Only a drop can name no pull request, and only when nothing was
		// queued before it or the caller did not ask the service.
		return q.QueryRow(ctx,
			`SELECT count(*) FROM ticket_events
			  WHERE ticket_id = $1 AND type = $2 AND occurred_at <= COALESCE($3::timestamptz, NOW())`,
			e.TicketID, string(counterpart), occurredAt).Scan(&e.QueueRound)
	case e.QueueOrdinal > 0 && e.Type == models.EventTypeMergeQueued:
		e.QueueRound = e.QueueOrdinal - 1
		return nil
	case e.QueueOrdinal > 0:
		e.QueueRound = e.QueueOrdinal
		return nil
	case e.Type == models.EventTypeMergeQueued:
		return q.QueryRow(ctx,
			`SELECT count(*) FROM ticket_events d
			  WHERE d.ticket_id = $1 AND d.type = 'merge_dropped' AND d.occurred_at <= COALESCE($2::timestamptz, NOW())
			    AND `+storedDropPullRequest("d")+` = $3::text`,
			e.TicketID, occurredAt, pr).Scan(&e.QueueRound)
	}
	return q.QueryRow(ctx,
		`SELECT count(*) FROM ticket_events
		  WHERE ticket_id = $1 AND type = 'merge_queued' AND occurred_at <= COALESCE($2::timestamptz, NOW())
		    AND data->>'pr_number' = $3::text`,
		e.TicketID, occurredAt, pr).Scan(&e.QueueRound)
}

// syncedQueueEvent finds a merge_queued or merge_dropped event that is
// already on the ticket under another key.
//
// From a coordinator: once the GitHub sync has recorded a queueing (or a
// drop) of a pull request, GitHub's history is the record of that pull
// request's queueings (or drops), and a coordinator's report of one is a
// duplicate of the newest the sync recorded. A coordinator reports when it
// gets to it, so its report cannot be placed among events that carry
// GitHub's times; the sync records every queueing and drop there was, so
// nothing is lost, though a queueing the coordinator reports before the sync
// has seen it appears only at the sync's next run.
//
// From the sync: a drop that a coordinator reported for a ticket with no
// queueing on it was stored without a key. The sync's report of that drop
// takes it over (the stored event gets the key and the pull request) instead
// of storing a second one.
//
// From anyone: a drop stored before drops carried pr_number has the key
// "queue:<round>", counted over the ticket. A report of the same round of the
// pull request that drop was of (the one queued last before it) is that
// drop, which then gets the pull request and today's key.
func syncedQueueEvent(ctx context.Context, q querier, e *models.TicketEvent, occurredAt any) (bool, error) {
	if queueCounterpart(e.Type) == "" {
		return false, nil
	}
	pr, named := models.EventNumber(e.Data["pr_number"])
	if !named {
		return false, nil
	}
	if key := e.DedupeKey(); e.Type == models.EventTypeMergeDropped && key != "" {
		err := scanTicketEvent(q.QueryRow(ctx,
			`UPDATE ticket_events SET dedupe_key = $3, data = data || jsonb_build_object('pr_number', ($2::text)::int)
			  WHERE id = (SELECT s.id FROM ticket_events s
			               WHERE s.ticket_id = $1 AND s.type = 'merge_dropped' AND s.dedupe_key = $4
			                 AND NOT (s.data ? 'pr_number') AND `+storedDropPullRequest("s")+` = $2::text
			                 AND NOT EXISTS (SELECT 1 FROM ticket_events k
			                                  WHERE k.ticket_id = $1 AND k.type = 'merge_dropped' AND k.dedupe_key = $3))
			 RETURNING `+ticketEventColumns,
			e.TicketID, pr, key, "queue:"+strconv.Itoa(e.QueueRound)), e)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}

	var query string
	args := []any{e.TicketID, pr}
	switch {
	case e.Source != models.EventSourceGitHubSync && e.Type == models.EventTypeMergeQueued:
		query = `SELECT ` + ticketEventColumns + ` FROM ticket_events s
		          WHERE s.ticket_id = $1 AND s.type = 'merge_queued' AND s.source = 'github_sync' AND s.data->>'pr_number' = $2::text
		          ORDER BY ` + latestEventOrder + ` LIMIT 1`
	case e.Source != models.EventSourceGitHubSync:
		query = `SELECT ` + ticketEventColumns + ` FROM ticket_events s
		          WHERE s.ticket_id = $1 AND s.type = 'merge_dropped' AND s.source = 'github_sync' AND ` + storedDropPullRequest("s") + ` = $2::text
		          ORDER BY ` + latestEventOrder + ` LIMIT 1`
	case e.Type == models.EventTypeMergeDropped && e.DedupeKey() != "":
		query = `UPDATE ticket_events SET dedupe_key = $3, data = data || jsonb_build_object('pr_number', ($2::text)::int)
		          WHERE id = (SELECT s.id FROM ticket_events s
		                       WHERE s.ticket_id = $1 AND s.type = 'merge_dropped' AND s.dedupe_key IS NULL
		                         AND COALESCE(s.data->>'pr_number', $2::text) = $2::text
		                         AND s.occurred_at >= COALESCE($4::timestamptz, NOW()) - ` + pairSkew + `
		                         AND NOT EXISTS (SELECT 1 FROM ticket_events k
		                                          WHERE k.ticket_id = $1 AND k.type = 'merge_dropped' AND k.dedupe_key = $3)
		                       ORDER BY s.occurred_at, s.created_at, s.id LIMIT 1)
		         RETURNING ` + ticketEventColumns
		args = append(args, e.DedupeKey(), occurredAt)
	default:
		return false, nil
	}
	err := scanTicketEvent(q.QueryRow(ctx, query, args...), e)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// pairCIEvent finds a ci event that is already on the ticket under another
// key. A coordinator tells CI runs apart by attempt ("the second run of pull
// request 65") and the GitHub sync by commit ("pull request 65 passed on
// 0123abc"); neither knows the other's field. These are the rules, for two
// ci events of one ticket and one pull request, tried in this order:
//
//  1. The same key (models.TicketEvent.DedupeKey): the same attempt, or with
//     no attempt the same commit and result.
//  2. Both name a commit, the commits and the results agree, and at most one
//     names an attempt. If the new report names the attempt, the stored event
//     takes it.
//  3. One names a commit and no attempt (the sync's), the other an attempt
//     and no commit (a coordinator's), the results agree, and the
//     coordinator's report is not older than the start of the run the sync
//     saw (a report of a result cannot come before the run that had it; the
//     start is the event's time less its minutes, and a minute is allowed
//     for clocks). Of several stored events that fit, the oldest is the one.
//
// In 2 and 3 the stored event takes the field it lacked from the new report
// (the attempt and with it the attempt's key, or the commit; minutes and the
// run when it had none) and from then on names both, so it cannot be paired
// a second time and each later report of either kind finds it by rule 1 or 2.
// Two runs with the same result therefore stay two events: the second report
// by attempt finds no unpaired event and is stored.
//
// A ci event that names neither an attempt nor a commit is never a duplicate,
// as before, and an event that names no pull request (the ticket has no
// pr_opened event) is paired with nothing.
func pairCIEvent(ctx context.Context, q querier, e *models.TicketEvent, occurredAt any) (bool, error) {
	if e.Type != models.EventTypeCI {
		return false, nil
	}
	pr, named := models.EventNumber(e.Data["pr_number"])
	if !named {
		return false, nil
	}
	sha := models.ShortSHA(e.Data["head_sha"])
	attempt, counted := models.EventNumber(e.Data["attempt"])
	result, _ := e.Data["result"].(string)
	key := e.DedupeKey()
	if key == "" {
		return false, nil
	}
	found := func(query string, args ...any) (bool, error) {
		err := scanTicketEvent(q.QueryRow(ctx, query, args...), e)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return err == nil, err
	}

	// Rule 1, asked here so that a repeat of a stored event is answered
	// before the rules below look for something to pair it with.
	if ok, err := found(`SELECT `+ticketEventColumns+` FROM ticket_events
	                      WHERE ticket_id = $1 AND type = 'ci' AND dedupe_key = $2`, e.TicketID, key); err != nil || ok {
		return ok, err
	}

	const samePR = ` s.ticket_id = $1 AND s.type = 'ci' AND s.data->>'result' = $2::text AND `
	stored := storedPullRequest("s") + ` = $3::text`
	const shaOf = `left(lower(btrim(s.data->>'head_sha')), 12)`

	// What the stored event takes from the new report, whichever rule found
	// it: nothing it already has.
	var minutes any
	if m, sent := e.Data["minutes"]; sent && m != nil {
		minutes = m
	}
	adopt := func(where string, fields string, args ...any) (bool, error) {
		return found(`UPDATE ticket_events SET `+fields+`
		               WHERE id = (SELECT s.id FROM ticket_events s WHERE`+samePR+stored+where+`
		                            ORDER BY s.occurred_at, s.created_at, s.id LIMIT 1)
		              RETURNING `+ticketEventColumns, append([]any{e.TicketID, result, pr}, args...)...)
	}
	// The stored event's minutes and run are kept when it has them.
	const takeAttempt = `dedupe_key = $4,
	        run_id = COALESCE(run_id, $7::uuid),
	        data = jsonb_strip_nulls(jsonb_build_object('minutes', ($6::text)::jsonb) || data || jsonb_build_object('attempt', ($5::text)::int, 'pr_number', ($3::text)::int))`
	minutesJSON, err := jsonOrNull(minutes)
	if err != nil {
		return false, err
	}

	if sha != "" {
		// Rule 2.
		if counted {
			if ok, err := adopt(` AND `+shaOf+` = $8::text AND NOT (s.data ? 'attempt')`, takeAttempt,
				key, attempt, minutesJSON, e.RunID, sha); err != nil || ok {
				return ok, err
			}
			return false, nil
		}
		if ok, err := found(`SELECT `+ticketEventColumns+` FROM ticket_events s WHERE`+samePR+stored+` AND `+shaOf+` = $4::text
		                      ORDER BY s.occurred_at, s.created_at, s.id LIMIT 1`, e.TicketID, result, pr, sha); err != nil || ok {
			return ok, err
		}
		// Rule 3, the sync's report after the coordinator's.
		return adopt(` AND s.data ? 'attempt' AND NOT (s.data ? 'head_sha')
		               AND s.occurred_at >= COALESCE($4::timestamptz, NOW()) - make_interval(secs => COALESCE(NULLIF($5::text, 'null')::float8, 0) * 60) - `+pairSkew,
			`data = jsonb_strip_nulls(jsonb_build_object('minutes', ($5::text)::jsonb) || data || jsonb_build_object('head_sha', $6::text, 'pr_number', ($3::text)::int))`,
			occurredAt, minutesJSON, e.Data["head_sha"])
	}
	if !counted {
		return false, nil
	}
	// Rule 3, the coordinator's report after the sync's.
	return adopt(` AND s.data ? 'head_sha' AND NOT (s.data ? 'attempt')
	               AND s.occurred_at - make_interval(secs => COALESCE((s.data->>'minutes')::float8, 0) * 60)
	                   <= COALESCE($8::timestamptz, NOW()) + `+pairSkew, takeAttempt,
		key, attempt, minutesJSON, e.RunID, occurredAt)
}

// jsonOrNull is a value as a JSON parameter, and JSON null for nil.
func jsonOrNull(v any) (string, error) {
	if v == nil {
		return "null", nil
	}
	encoded, err := json.Marshal(v)
	return string(encoded), err
}
