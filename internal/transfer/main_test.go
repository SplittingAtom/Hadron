package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// adminDSN is HADRON_TEST_DATABASE_URL. The tests need more than one database
// (a source and a target), so each test creates its own scratch databases on
// that server and drops them afterwards. The role must be allowed to create
// databases; the throwaway Postgres that `make test-integration` and CI start
// is.
var adminDSN string

func TestMain(m *testing.M) {
	adminDSN = os.Getenv("HADRON_TEST_DATABASE_URL")
	if adminDSN != "" {
		// database.Migrate finds migrations relative to the working directory.
		if err := os.Chdir("../.."); err != nil {
			fmt.Fprintf(os.Stderr, "chdir to repo root: %v\n", err)
			os.Exit(1)
		}
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	code := m.Run()
	for _, drop := range sharedCleanup {
		drop()
	}
	os.Exit(code)
}

// Seeding a project takes a few seconds, most of it hashing API keys. Tests
// that only need an export to feed the importer share two seeded sources, one
// with a project code and one without, and take a fresh export from them.
var (
	sharedOnce    sync.Once
	sharedPools   = map[bool]*pgxpool.Pool{}
	sharedSeeds   = map[bool]seeded{}
	sharedCleanup []func()
	sharedErr     error
)

const (
	sharedSlug = "shared"
	sharedCode = "SHR"
)

// sharedSource returns the shared seeded source database. Tests must only read it.
func sharedSource(t *testing.T, withCode bool) *pgxpool.Pool {
	t.Helper()
	sharedExport(t, withCode)
	return sharedPools[withCode]
}

// sharedExport returns a fresh export of the shared seeded project. The
// document is the caller's to modify.
func sharedExport(t *testing.T, withCode bool) (*Document, seeded) {
	t.Helper()
	if adminDSN == "" {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping project move test")
	}
	sharedOnce.Do(func() {
		for _, coded := range []bool{true, false} {
			pool, drop, err := createDatabase(true)
			if err != nil {
				sharedErr = err
				return
			}
			sharedCleanup = append(sharedCleanup, drop)
			sharedPools[coded] = pool
			code := ""
			if coded {
				code = sharedCode
			}
			// The seed needs a *testing.T only to report failures.
			sharedSeeds[coded] = seed(t, newInstance(t, pool), sharedSlug, code)
		}
	})
	if sharedErr != nil {
		t.Fatalf("shared source: %v", sharedErr)
	}
	doc, err := Export(context.Background(), sharedPools[withCode], sharedSlug)
	if err != nil {
		t.Fatalf("export the shared project: %v", err)
	}
	return doc, sharedSeeds[withCode]
}

var dbSeq atomic.Int64

// createDatabase creates an empty database on the test server. It returns a
// pool for it and a function that closes the pool and drops the database.
func createDatabase(migrated bool) (*pgxpool.Pool, func(), error) {
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		return nil, nil, fmt.Errorf("connect: %w", err)
	}
	defer admin.Close()

	name := fmt.Sprintf("hadron_move_%d_%d", os.Getpid(), dbSeq.Add(1))
	create := `CREATE DATABASE ` + name
	if migrated {
		// Copying a migrated template is several times faster than running
		// every migration again for each database.
		templateOnce.Do(func() { templateErr = createTemplate(ctx, admin) })
		if templateErr != nil {
			return nil, nil, templateErr
		}
		create += ` TEMPLATE ` + templateName()
	}
	if _, err := admin.Exec(ctx, create); err != nil {
		return nil, nil, fmt.Errorf("create database: %w", err)
	}
	u, err := url.Parse(adminDSN)
	if err != nil {
		return nil, nil, fmt.Errorf("parse dsn: %w", err)
	}
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		return nil, nil, fmt.Errorf("connect to %s: %w", name, err)
	}
	drop := func() {
		pool.Close()
		cleanup, err := pgxpool.New(ctx, adminDSN)
		if err != nil {
			return
		}
		defer cleanup.Close()
		cleanup.Exec(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
	}

	return pool, drop, nil
}

var (
	templateOnce sync.Once
	templateErr  error
)

func templateName() string { return fmt.Sprintf("hadron_move_%d_template", os.Getpid()) }

// createTemplate creates a database with every migration applied, for
// createDatabase to copy.
func createTemplate(ctx context.Context, admin *pgxpool.Pool) error {
	name := templateName()
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		return fmt.Errorf("create template: %w", err)
	}
	sharedCleanup = append(sharedCleanup, func() {
		cleanup, err := pgxpool.New(ctx, adminDSN)
		if err != nil {
			return
		}
		defer cleanup.Close()
		cleanup.Exec(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
	})
	u, err := url.Parse(adminDSN)
	if err != nil {
		return fmt.Errorf("parse dsn: %w", err)
	}
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		return fmt.Errorf("connect to template: %w", err)
	}
	// A database with open connections cannot be used as a template.
	defer pool.Close()

	// Migrate prints a line per migration; keep it out of the test output.
	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	err = database.Migrate(ctx, pool, "up")
	os.Stdout = stdout
	if err != nil {
		return fmt.Errorf("migrate template: %w", err)
	}
	return nil
}

// newDatabase creates an empty database for one test and drops it when the
// test ends. migrated says whether to bring its schema up to date.
func newDatabase(t *testing.T, migrated bool) *pgxpool.Pool {
	t.Helper()
	if adminDSN == "" {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping project move test")
	}
	pool, drop, err := createDatabase(migrated)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(drop)
	return pool
}

// instance is a running Hadron API on one database, for seeding data the way
// real clients create it and for checking an imported project through the API.
type instance struct {
	t    *testing.T
	url  string
	pool *pgxpool.Pool
}

func newInstance(t *testing.T, pool *pgxpool.Pool) *instance {
	t.Helper()
	srv := httptest.NewServer(api.BuildRouter(pool, nil))
	t.Cleanup(srv.Close) // the server is only needed while seeding or checking
	return &instance{t: t, url: srv.URL, pool: pool}
}

// call sends a request and returns the status and the response's data field.
// An empty key sends the request the way the web UI does.
func (in *instance) call(method, path, key string, body any) (int, map[string]any) {
	in.t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, in.url+path, reader)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("X-API-Key", key)
	} else {
		req.Header.Set("Origin", in.url)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		in.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	raw, _ := io.ReadAll(resp.Body)
	json.Unmarshal(raw, &envelope)
	return resp.StatusCode, envelope.Data
}

// must is call that fails the test unless the status is 2xx.
func (in *instance) must(method, path, key string, body any) map[string]any {
	in.t.Helper()
	status, data := in.call(method, path, key, body)
	if status < 200 || status > 299 {
		in.t.Fatalf("%s %s: status %d", method, path, status)
	}
	return data
}

// seeded describes a project created by seed.
type seeded struct {
	Slug    string
	Key     string // the project's first API key, in clear
	Tickets int
}

// seed creates a project that uses every table a project owns: sub-project,
// spec, tickets with a parent, dependencies, links, criteria, cost, evidence
// and log entries, memories, decisions, a second API key and a suggestion, and (when it
// has a code) lanes, waves, lane log entries, agent runs, events, a gate with
// items, a lane that requires the gate, and deploys. code may be
// empty for a project without display ids, as one created before a code was
// required: the API no longer creates such a project, so the code it was
// created with is removed in the database before it has any tickets.
func seed(t *testing.T, in *instance, slug, code string) seeded {
	t.Helper()
	body := map[string]any{"name": "Seeded " + slug, "slug": slug, "description": "Ünïcode — and \"quotes\"",
		"repository": "https://example.com/org/repo"}
	body["code"] = code
	if code == "" {
		body["code"] = "TEMP"
	}
	project := in.must("POST", "/api/v1/projects", "", body)
	if code == "" {
		if _, err := in.pool.Exec(context.Background(), `UPDATE projects SET code = NULL WHERE slug = $1`, slug); err != nil {
			t.Fatalf("remove the seeded project's code: %v", err)
		}
	}
	key := project["api_key"].(string)
	base := "/api/v1/projects/" + slug

	in.must("POST", base+"/sub-projects", key, map[string]any{"name": "Backend", "slug": "backend", "path": "internal/"})
	spec := in.must("POST", base+"/specs", key, map[string]any{
		"title": "A spec", "description": "What and why", "author": "seed",
		"goals":               []string{"one", "two"},
		"acceptance_criteria": []map[string]any{{"id": "ac-1", "description": "it works"}},
	})

	ticket := func(title string, extra map[string]any) string {
		b := map[string]any{"title": title, "description": "Line one\nLine two — ✓", "spec_id": spec["id"]}
		for k, v := range extra {
			b[k] = v
		}
		return in.must("POST", base+"/tickets", key, b)["id"].(string)
	}
	parent := ticket("Parent", map[string]any{
		"labels": []string{"p0", "v0.2"}, "priority": "high", "effort": "large", "ticket_type": "feature",
		"acceptance_criteria": []map[string]any{{"id": "ac-1", "description": "first"}, {"id": "ac-2", "description": "second"}},
	})
	child := ticket("Child", map[string]any{"parent_ticket_id": parent, "idempotency_key": "seed-child"})
	blocked := ticket("Blocked by the child", map[string]any{"blocked_by": []string{child}})
	other := ticket("Related", nil)

	in.must("POST", base+"/tickets/"+other+"/links", key, map[string]any{"ticket_id": parent, "link_type": "related"})
	in.must("POST", base+"/tickets/"+blocked+"/links", key, map[string]any{"ticket_id": other, "link_type": "duplicates"})

	// Take one ticket through the whole work loop.
	in.must("POST", base+"/tickets/"+parent+"/transition", key, map[string]any{"status": "ready"})
	in.must("POST", base+"/tickets/"+parent+"/claim", key, map[string]any{"agent_id": "agent-1", "agent_provider": "test"})
	in.must("POST", base+"/tickets/"+parent+"/log", key, map[string]any{
		"event_type": "progress", "message": "halfway", "metadata": map[string]any{"files": 3, "nested": map[string]any{"ok": true}},
	})
	in.must("POST", base+"/tickets/"+parent+"/notes", key, map[string]any{"notes": "Notes with\ttabs"})
	in.must("POST", base+"/tickets/"+parent+"/criteria/ac-1", key, map[string]any{"passed": true, "notes": "verified"})
	in.must("POST", base+"/tickets/"+parent+"/cost", key, map[string]any{
		"tokens_in": 12345, "tokens_out": 678, "dollars": 1.50, "model": "test-model",
	})
	in.must("POST", base+"/tickets/"+parent+"/complete", key, map[string]any{
		"summary": "Done", "commit_sha": "0123456789abcdef0123456789abcdef01234567",
		"verification": "tests pass", "branch": "feature", "pr_url": "https://example.com/pr/1",
	})

	// Deleted and restored, so that it has a history.
	memory := base + "/memories/" + in.must("POST", base+"/memories", key, map[string]any{"body": "Remember this", "author": "seed"})["id"].(string)
	if status, body := in.call("DELETE", memory, key, nil); status != http.StatusNoContent {
		t.Fatalf("delete a memory: %d %v", status, body)
	}
	in.must("POST", memory+"/restore", key, map[string]any{"as_coordinator": true})
	seedBenchmarks(in, base, key)
	in.must("POST", base+"/keys", key, map[string]any{"name": "second-key", "tool_set": "coordinator"})

	// Decisions: an open question on the spec, and one on a ticket that was
	// answered and then superseded, so a row points back into its own table.
	in.must("POST", base+"/decisions", key, map[string]any{"key": "SD-1", "question": "Open?", "options": []string{"yes", "no"}, "spec_id": spec["id"]})
	in.must("POST", base+"/decisions", key, map[string]any{"key": "SD-2", "question": "Which — ✓?", "ticket_id": parent, "chosen": "this", "decided_by": "owner"})
	in.must("POST", base+"/decisions/SD-2/answer", key, map[string]any{"chosen": "that", "decided_by": "owner", "note": "changed", "supersede": true})
	in.must("POST", "/api/v1/suggestions", key, map[string]any{"project_slug": slug, "body": "A suggestion", "author": "seed"})

	// Lane ids are built from the project's code, so a project without one
	// has no lanes.
	if code != "" {
		seedLanes(t, in.pool, project["id"].(string), spec["id"].(string), parent, child)
		// A decision about the first lane, named by an entry in its log.
		decision := in.must("POST", base+"/decisions", key, map[string]any{
			"key": "SD-3", "question": "Gate the lane?", "lane_id": code + "-L1", "chosen": "yes", "decided_by": "owner"})
		if _, err := in.pool.Exec(context.Background(),
			`INSERT INTO lane_log (lane_id, kind, message, decision_id) VALUES ($1, 'decision', 'Decided SD-3', $2)`,
			decision["lane_id"], decision["id"]); err != nil {
			t.Fatalf("seed a lane log entry that names a decision: %v", err)
		}
	}

	return seeded{Slug: slug, Key: key, Tickets: 4}
}

// seedLanes gives the project a row in every table migration 015 added: two
// lanes, a closed wave and an open one holding the same ticket, log entries,
// a run with a child run, and events. There is no API for these yet, so they
// are written through the repositories.
func seedLanes(t *testing.T, pool *pgxpool.Pool, projectID, specID, parent, child string) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("seed lanes: %v", err)
		}
	}
	project, spec := uuid.MustParse(projectID), uuid.MustParse(specID)
	parentID, childID := uuid.MustParse(parent), uuid.MustParse(child)
	lanes, waves := repository.NewLaneRepo(pool), repository.NewWaveRepo(pool)

	lane := &models.Lane{Name: "First lane", Goal: "Ship it — ✓", SpecID: &spec, Coordinator: "coordinator-1", AgentCap: 3}
	must(lanes.Create(ctx, project, lane))
	must(lanes.Create(ctx, project, &models.Lane{Name: "Second lane"}))
	_, err := lanes.SetStatus(ctx, project, lane.ID, models.LaneStatusPlanned, models.LaneStatusActive)
	must(err)

	closed, open := &models.Wave{Name: "Done"}, &models.Wave{Name: "Now"}
	must(waves.Create(ctx, lane.ID, closed))
	must(waves.Create(ctx, lane.ID, open))
	_, err = waves.AddTicket(ctx, closed.ID, parentID, 1)
	must(err)
	_, err = waves.SetStatus(ctx, project, closed.ID, models.WaveStatusPlanned, models.WaveStatusCancelled)
	must(err)
	_, err = waves.AddTicket(ctx, open.ID, parentID, 1)
	must(err)
	_, err = waves.AddTicket(ctx, open.ID, childID, 2)
	must(err)

	log := repository.NewLaneLogRepo(pool)
	must(log.Append(ctx, &models.LaneLogEntry{LaneID: lane.ID, Message: "A note"}))
	must(log.Append(ctx, &models.LaneLogEntry{LaneID: lane.ID, WaveID: &open.ID, Kind: models.LaneLogKindPlanChange,
		Message: "Moved a ticket", Reason: "it was blocked", Metadata: map[string]any{"added": []string{parent}}}))

	runs := repository.NewAgentRunRepo(pool)
	run := &models.AgentRun{LaneID: &lane.ID, WaveID: &open.ID, TicketID: &parentID, Model: "test-model",
		Label: "implementer 1", Worktree: "/work/tree", Branch: "feature", TokensIn: 1000, TokensOut: 200,
		Dollars: 1.234567, Estimated: true}
	must(runs.Create(ctx, project, run))
	must(runs.Create(ctx, project, &models.AgentRun{Role: models.RunRoleReviewer, ParentRunID: &run.ID,
		ResumedFrom: &run.ID, Status: models.RunStatusSucceeded, Outcome: "approved"}))
	// Ending a run of a ticket that also has a cost report leaves the ticket
	// with both parts of a cost, reported and runs, to carry across.
	_, err = runs.End(ctx, project, run.ID, models.RunStatusSucceeded, "merged", repository.AgentRunChange{})
	must(err)

	events := repository.NewTicketEventRepo(pool)
	_, err = events.Create(ctx, &models.TicketEvent{TicketID: parentID, LaneID: &lane.ID, WaveID: &open.ID, RunID: &run.ID,
		Type: models.EventTypePROpened, Source: models.EventSourceGitHubSync,
		Data: map[string]any{"pr_number": 1, "pr_url": "https://example.com/pr/1", "branch": "feature"}})
	must(err)
	_, err = events.Create(ctx, &models.TicketEvent{TicketID: parentID, Type: models.EventTypeFixRound,
		Data: map[string]any{"round": 1, "reason": "review"}})
	must(err)

	// CI runs keyed three ways: with its pull request ("pr:1:attempt:1"), a
	// fix round that names it (no key), and one stored before ci carried
	// pr_number, whose key is the attempt alone ("attempt:2").
	_, err = events.Create(ctx, &models.TicketEvent{TicketID: parentID, Type: models.EventTypeCI,
		Data: map[string]any{"result": "fail", "minutes": 7, "attempt": 1, "pr_number": 1}})
	must(err)
	_, err = events.Create(ctx, &models.TicketEvent{TicketID: parentID, Type: models.EventTypeFixRound,
		Data: map[string]any{"round": 2, "pr_number": 1}})
	must(err)
	_, err = events.Create(ctx, &models.TicketEvent{TicketID: parentID, Type: models.EventTypeCI,
		Data: map[string]any{"result": "pass", "attempt": 2}})
	must(err)

	seedGates(t, pool, project, lane.ID, open.ID, parentID)
}

// seedGates gives the project a row in every table migration 017 added: a
// gate on the first lane with a done item and a waived one, submitted and
// rejected so that it carries a whole round; the second lane, which requires
// that gate, so lanes and gates point at each other; and two deploys of the
// open wave, one failed and one still running.
func seedGates(t *testing.T, pool *pgxpool.Pool, project, laneID, waveID, ticketID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("seed gates: %v", err)
		}
	}
	lanes, gates, deploys := repository.NewLaneRepo(pool), repository.NewGateRepo(pool), repository.NewDeployRepo(pool)

	gate := &models.Gate{Title: "Phase gate — ✓", CreatedBy: "coordinator-1"}
	must(gates.Create(ctx, project, laneID, gate))
	done := &models.GateItem{Text: "Run the suite", SourceTicketID: &ticketID, CreatedBy: "agent-1"}
	must(gates.AddItem(ctx, project, gate.ID, done))
	waived := &models.GateItem{Text: "Apply the migration", Kind: models.GateItemKindDeployStep}
	must(gates.AddItem(ctx, project, gate.ID, waived))
	doneState, waivedState := models.GateItemStateDone, models.GateItemStateWaived
	_, err := gates.UpdateItem(ctx, project, done.ID, repository.GateItemUpdate{State: &doneState, ResolvedBy: "agent-1"})
	must(err)
	_, err = gates.UpdateItem(ctx, project, waived.ID, repository.GateItemUpdate{
		State: &waivedState, WaiveNote: "nothing to apply", ResolvedBy: "coordinator-1"})
	must(err)
	tried, err := gates.AddAcceptanceItem(ctx, project, gate.ID, models.AcceptanceItem{Step: "Open the list — ✓", Expect: "It opens", URL: "https://example.com", SourceTicketID: &ticketID, CreatedBy: "agent-1"})
	must(err)
	// A gate is submitted only when every wave of its lane is closed or
	// cancelled. The open wave is planned again afterwards, as one planned
	// after the rejection would be.
	_, err = pool.Exec(ctx, `UPDATE waves SET status = 'cancelled' WHERE id = $1`, waveID)
	must(err)
	_, err = gates.Submit(ctx, project, gate.ID, "## Evidence\n\nAll green — ✓", "", "coordinator-1")
	must(err)
	_, err = gates.MarkAcceptance(ctx, project, tried, 1, &models.AcceptanceMark{Result: models.AcceptanceFailed, Note: "Blank page", MarkedBy: "Ada"})
	must(err)
	_, err = gates.Decide(ctx, project, gate.ID, false, "owner", "not yet")
	must(err)
	_, err = pool.Exec(ctx, `UPDATE waves SET status = 'planned' WHERE id = $1`, waveID)
	must(err)

	all, err := lanes.List(ctx, project, []models.LaneStatus{models.LaneStatusPlanned})
	must(err)
	if len(all) == 0 {
		t.Fatal("seed gates: the project has no planned lane to require the gate")
	}
	_, err = lanes.SetRequiredGate(ctx, project, all[0].ID, &gate.ID)
	must(err)

	failed := &models.Deploy{Environment: "staging", Version: "v0.2.0-rc1", StartedBy: "coordinator-1",
		CommitSHA: "0123456789abcdef0123456789abcdef01234567", Notes: "first try"}
	must(deploys.Create(ctx, project, waveID, failed))
	passed, broken := 11, 2
	_, _, err = deploys.Finish(ctx, project, failed.ID, repository.DeployFinish{
		Status: models.DeployStatusFailed, BrowserPassed: &passed, BrowserFailed: &broken})
	must(err)
	must(deploys.Create(ctx, project, waveID, &models.Deploy{Environment: "staging", Version: "v0.2.0-rc2"}))
}

// rowCounts returns the number of rows in every table the importer writes.
func rowCounts(t *testing.T, pool *pgxpool.Pool) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, tbl := range tables {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM `+tbl.Name).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", tbl.Name, err)
		}
		counts[tbl.Name] = n
	}
	return counts
}
