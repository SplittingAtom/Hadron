package githubsync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// threeOpen is three tickets, each with an open pull request that passed CI.
func threeOpen(f *fixture) []string {
	var tickets []string
	for i := range 3 {
		ticket := f.ticket(fmt.Sprintf("Limited %d", i+1))
		// The first is the oldest, so it is read first.
		pr := f.gh.open(ticket+" limited", fmt.Sprintf("limited-%d", i+1), "", time.Duration(10-i)*time.Hour)
		f.gh.ci(pr.Head.SHA, "completed", "success", time.Hour, 5*time.Minute)
		tickets = append(tickets, ticket)
	}
	return tickets
}

// ac-4: the job respects GitHub's rate limits. A run that meets the limit
// stops asking at once, exits 0, and the next run does the rest.
func TestRateLimitHitMidRunAndResume(t *testing.T) {
	for _, style := range []string{"primary", "secondary"} {
		t.Run(style, func(t *testing.T) {
			f := newFixture(t)
			tickets := threeOpen(f)
			// The two lists, the first pull request's three reads, then
			// the limit: the second pull request's first read is refused.
			f.gh.limitAfter, f.gh.limitStyle = 5, style

			code, out := f.sync(nil)
			if code != 0 {
				t.Fatalf("a rate limit is not a failure, and the run exited %d:\n%s", code, out)
			}
			if !strings.Contains(out, "stopped early, the next run carries on: GitHub's rate limit is reached") || !strings.Contains(out, "resets at") {
				t.Errorf("the run did not say it stopped for the rate limit:\n%s", out)
			}
			if style == "secondary" && !strings.Contains(out, "GitHub asks for 60 seconds") {
				t.Errorf("Retry-After was not read:\n%s", out)
			}
			if n := f.gh.requestCount(); n != 6 {
				t.Errorf("%d requests, want 6: the run must not ask again once it is limited", n)
			}
			if got := []string{f.counts(tickets[0]), f.counts(tickets[1]), f.counts(tickets[2])}; got[0] != "pr_opened=1 ci=1" || got[1] != "pr_opened=1" || got[2] != "" {
				t.Errorf("after the limited run: %q", got)
			}

			// The limit lifts. The next run does what was left and repeats
			// nothing.
			f.gh.update(func() { f.gh.limitAfter = 0 })
			out = f.mustSync()
			for _, ticket := range tickets {
				if got := f.counts(ticket); got != "pr_opened=1 ci=1" {
					t.Errorf("%s after the next run: %q", ticket, got)
				}
			}
			if !strings.Contains(out, "3 events recorded") || strings.Contains(out, "stopped early") {
				t.Errorf("the next run:\n%s", out)
			}
		})
	}
}

// A run leaves a reserve of the hour's requests, and makes no more requests
// than it may; both end it cleanly.
func TestRunStopsAtItsOwnLimits(t *testing.T) {
	t.Run("the reserve", func(t *testing.T) {
		f := newFixture(t)
		tickets := threeOpen(f)
		f.gh.update(func() { f.gh.remaining = 203 })
		code, out := f.sync(nil) // the default reserve is 200
		if code != 0 || !strings.Contains(out, "200 requests are left of GitHub's hourly limit, and 200 are kept in reserve") {
			t.Errorf("exit %d:\n%s", code, out)
		}
		if n := f.gh.requestCount(); n != 3 {
			t.Errorf("%d requests, want 3", n)
		}
		if !strings.Contains(out, "200 left of GitHub's hourly limit") {
			t.Errorf("the summary does not say what is left:\n%s", out)
		}
		// A smaller reserve lets the run finish.
		if code, out := f.sync(map[string]string{ReserveEnv: "10"}); code != 0 || strings.Contains(out, "stopped early") {
			t.Errorf("exit %d:\n%s", code, out)
		}
		if got := f.counts(tickets[2]); got != "pr_opened=1 ci=1" {
			t.Errorf("%s: %q", tickets[2], got)
		}
	})
	t.Run("the request limit", func(t *testing.T) {
		f := newFixture(t)
		tickets := threeOpen(f)
		code, out := f.sync(map[string]string{MaxRequestsEnv: "4"})
		if code != 0 || !strings.Contains(out, "the run's limit of 4 requests is reached") || !strings.Contains(out, "4 requests") {
			t.Errorf("exit %d:\n%s", code, out)
		}
		if n := f.gh.requestCount(); n != 4 {
			t.Errorf("%d requests, want 4", n)
		}
		f.mustSync()
		if got := f.counts(tickets[2]); got != "pr_opened=1 ci=1" {
			t.Errorf("%s after a full run: %q", tickets[2], got)
		}
	})
}

// A real failure exits 1, so that the CronJob's history shows it: a token
// GitHub refuses, a repository it does not know, a server error, an answer
// that is not JSON, a permission the token lacks.
func TestRealFailuresExitNonZero(t *testing.T) {
	f := newFixture(t)
	ticket := f.ticket("Fails")
	f.gh.open(ticket+" fails", "fails", "", time.Hour)

	cases := []struct {
		name   string
		env    map[string]string
		before func()
		want   string
	}{
		{"a wrong token", map[string]string{TokenEnv: "ghp_wrongWRONGwrong"}, nil, "GitHub refused the token (401)"},
		{"a server error", nil, func() { f.gh.update(func() { f.gh.fail = http.StatusInternalServerError }) }, "GitHub answered 500"},
		{"a missing permission", nil, func() { f.gh.update(func() { f.gh.fail = http.StatusForbidden }) },
			"The token needs read access to this repository's Pull requests, Actions and Commit statuses"},
		{"an answer that is not JSON", nil, func() { f.gh.update(func() { f.gh.garbage = true }) }, "is not the JSON expected"},
		{"a repository GitHub does not know", nil, func() {
			f.call(http.MethodPatch, f.base(), f.key, map[string]any{"repository": "acme/nowhere"}, http.StatusOK, nil)
		}, "the repository does not exist or the token has no access to it"},
		{"a repository that is no repository", nil, func() {
			f.call(http.MethodPatch, f.base(), f.key, map[string]any{"repository": "the widgets monorepo"}, http.StatusOK, nil)
		}, "is not a GitHub repository such as acme/widgets"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.before != nil {
				c.before()
			}
			code, out := f.sync(c.env)
			f.gh.update(func() { f.gh.fail, f.gh.garbage = 0, false })
			if code != 1 || !strings.Contains(out, c.want) || !strings.Contains(out, "Error: project "+f.slug) {
				t.Errorf("exit %d, want 1 and %q:\n%s", code, c.want, out)
			}
			// The summary is printed all the same.
			if !strings.Contains(out, "github-sync: 1 projects") {
				t.Errorf("a failed run printed no summary:\n%s", out)
			}
		})
	}
}

// The configuration is checked before anything is opened, and each refusal
// names the variable.
func TestConfigurationIsRefused(t *testing.T) {
	connected := false
	connect := func(context.Context) (*pgxpool.Pool, error) {
		connected = true
		return nil, errors.New("the database is not reachable")
	}
	cases := []struct {
		name string
		env  map[string]string
		args []string
		want string
	}{
		{"no token", map[string]string{}, nil, "HADRON_GITHUB_TOKEN is not set"},
		{"a blank token", map[string]string{TokenEnv: "  "}, nil, "HADRON_GITHUB_TOKEN is not set"},
		{"plain http", map[string]string{TokenEnv: "tok-1234567890", APIURLEnv: "http://github.example.com/api/v3"}, nil, "must be https"},
		{"no URL", map[string]string{TokenEnv: "tok-1234567890", APIURLEnv: "api-github"}, nil, "is not a URL"},
		{"credentials in the URL", map[string]string{TokenEnv: "tok-1234567890", APIURLEnv: "https://user:pass@github.example.com"}, nil, "must not carry credentials"},
		{"a bad look-back", map[string]string{TokenEnv: "tok-1234567890", LookBackEnv: "yesterday"}, nil, `HADRON_GITHUB_SYNC_LOOKBACK "yesterday" is not a duration`},
		{"a bad timeout", map[string]string{TokenEnv: "tok-1234567890", TimeoutEnv: "-1m"}, nil, "HADRON_GITHUB_SYNC_TIMEOUT"},
		{"a bad request limit", map[string]string{TokenEnv: "tok-1234567890", MaxRequestsEnv: "0"}, nil, "HADRON_GITHUB_SYNC_MAX_REQUESTS"},
		{"a bad reserve", map[string]string{TokenEnv: "tok-1234567890", ReserveEnv: "few"}, nil, "HADRON_GITHUB_SYNC_RATE_RESERVE"},
		{"a bad merge queue switch", map[string]string{TokenEnv: "tok-1234567890", MergeQueueEnv: "maybe"}, nil, "HADRON_GITHUB_SYNC_MERGE_QUEUE"},
		{"an unknown flag", map[string]string{TokenEnv: "tok-1234567890"}, []string{"--forever"}, "Usage:"},
		{"an argument", map[string]string{TokenEnv: "tok-1234567890"}, []string{"now"}, "Usage:"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Main(context.Background(), c.args, &out, &errOut, func(name string) string { return c.env[name] }, connect)
			if code != 1 || !strings.Contains(errOut.String(), c.want) {
				t.Errorf("exit %d, want 1 and %q on standard error:\n%s", code, c.want, errOut.String())
			}
			if connected {
				t.Error("the database was opened before the configuration was checked")
			}
		})
	}

	// A database that cannot be reached is a failure too.
	var out, errOut bytes.Buffer
	code := Main(context.Background(), nil, &out, &errOut, func(name string) string {
		return map[string]string{TokenEnv: "tok-1234567890", MergeQueueEnv: "off", LookBackEnv: "36h", TimeoutEnv: "30s", MaxRequestsEnv: "10", ReserveEnv: "0"}[name]
	}, connect)
	if code != 1 || !strings.Contains(errOut.String(), "connect to the database: the database is not reachable") {
		t.Errorf("exit %d:\n%s", code, errOut.String())
	}
}

// ac-4: the token is never printed. Every path of the command runs here with
// its output captured (the run that works, the dry run, both rate limits,
// each failure, with a stand-in GitHub that echoes the token back in its
// error bodies), and none of it holds the token.
func TestTokenIsNeverPrinted(t *testing.T) {
	f := newFixture(t)
	f.setting("merged_means_done", true)
	whole, part := f.ticket("Token whole"), f.ticket("Token part")
	pr := f.gh.open(whole+" token", "token", "Part of "+part, 3*time.Hour)
	f.gh.ci(pr.Head.SHA, "completed", "success", 2*time.Hour, 5*time.Minute)
	f.gh.queueEvent(pr, "added_to_merge_queue", time.Hour)

	var captured strings.Builder
	run := func(name string, env map[string]string, args ...string) {
		code, out := f.sync(env, args...)
		fmt.Fprintf(&captured, "== %s (exit %d)\n%s\n", name, code, out)
	}
	with := func(change func(), then func()) {
		f.gh.reset()
		f.gh.update(change)
		then()
		f.gh.update(func() { f.gh.fail, f.gh.garbage, f.gh.limitAfter = 0, false, 0 })
		f.gh.reset()
	}

	run("dry run", nil, "--dry-run")
	with(func() { f.gh.limitAfter = 3 }, func() { run("primary rate limit", nil) })
	with(func() { f.gh.limitAfter, f.gh.limitStyle = 3, "secondary" }, func() { run("secondary rate limit", nil) })
	// These bodies carry the token, as a server that echoes its request might.
	with(func() { f.gh.fail = 500 }, func() { run("server error", nil) })
	with(func() { f.gh.fail = 403 }, func() { run("forbidden", nil) })
	with(func() { f.gh.fail = 422 }, func() { run("unprocessable", nil) })
	with(func() { f.gh.garbage = true }, func() { run("not JSON", nil) })
	run("request limit", map[string]string{MaxRequestsEnv: "1"})
	run("reserve", map[string]string{ReserveEnv: "100000"})
	run("timeout", map[string]string{TimeoutEnv: "1ns"})
	run("works", nil)
	f.gh.merge(pr, sha("70ce"), time.Minute)
	run("merge", nil)
	run("nothing new", nil)
	run("usage", nil, "--no-such-flag")
	// Configuration that holds the token where it should not be.
	run("token in the API URL", map[string]string{APIURLEnv: "ftp://" + testToken + "@github.example.com"})
	run("token as a number", map[string]string{MaxRequestsEnv: testToken})
	run("token as a duration", map[string]string{LookBackEnv: testToken, TimeoutEnv: testToken})
	// Nothing listens here: a transport error, which names the URL.
	run("unreachable", map[string]string{APIURLEnv: "http://127.0.0.1:1"})
	// A database error that carries the token.
	var out bytes.Buffer
	code := Main(context.Background(), nil, &out, &out, func(name string) string {
		return map[string]string{TokenEnv: testToken}[name]
	}, func(context.Context) (*pgxpool.Pool, error) { return nil, errors.New("cannot connect as " + testToken) })
	fmt.Fprintf(&captured, "== database (exit %d)\n%s\n", code, out.String())

	all := captured.String()
	if strings.Contains(all, testToken) {
		t.Errorf("the token was printed:\n%s", all)
	}
	// The paths did run, and said what happened.
	for _, want := range []string{
		"would record pr_opened", "GitHub's rate limit is reached (403)", "GitHub's rate limit is reached (429)",
		"GitHub answered 500", "GitHub refused", "GitHub answered 422", "is not the JSON expected",
		"the run's limit of 1 requests is reached", "kept in reserve", "the run took longer than 1ns",
		"recorded pr_opened", "recorded ci", "recorded merge_queued", "recorded merged", "ticket moved from", "logged pull request",
		"0 events recorded, 0 already known", "Usage:", "must be https", "[redacted]",
		"== unreachable (exit 1)", "cannot connect as [redacted]",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the captured output lacks %q; that path did not run as the test means it to", want)
		}
	}
	if t.Failed() {
		t.Logf("captured:\n%s", all)
	}
	// And the events were recorded while all that was going on.
	if got := f.counts(whole); got != "pr_opened=1 ci=1 merge_queued=1 merged=1" {
		t.Errorf("%s: %q", whole, got)
	}
}

// A pull request that fails does not keep the ones after it from being read,
// and every failure is reported, with a failing exit. A limit still ends the
// run, and does not hide what failed before it.
func TestAFailingPullRequestDoesNotStopTheOthers(t *testing.T) {
	setUp := func(t *testing.T, failing ...int) (*fixture, []string) {
		f := newFixture(t)
		tickets := threeOpen(f)
		f.gh.update(func() {
			f.gh.failRuns = map[string]bool{}
			for _, i := range failing {
				f.gh.failRuns[f.gh.pulls[i].Head.SHA] = true
			}
		})
		return f, tickets
	}
	t.Run("two of three", func(t *testing.T) {
		f, tickets := setUp(t, 0, 1)
		code, out := f.sync(nil)
		if code != 1 || strings.Count(out, "GitHub answered 500") != 2 || strings.Count(out, "project "+f.slug+": pull request #") != 2 || strings.Contains(out, "stopped early") {
			t.Errorf("exit %d:\n%s", code, out)
		}
		if got := f.counts(tickets[2]); got != "pr_opened=1 ci=1" {
			t.Errorf("the one after them: %q", got)
		}
		f.gh.update(func() { f.gh.failRuns = nil })
		f.mustSync()
		if got := f.counts(tickets[0]); got != "pr_opened=1 ci=1" {
			t.Errorf("the first after the next run: %q", got)
		}
	})
	t.Run("then the limit", func(t *testing.T) {
		f, tickets := setUp(t, 0)
		code, out := f.sync(map[string]string{MaxRequestsEnv: "3"}) // two lists and the read that fails
		if code != 1 || strings.Count(out, "GitHub answered 500") != 1 || strings.Count(out, "stopped early") != 1 || strings.Count(out, "Error: ") != 1 {
			t.Errorf("exit %d:\n%s", code, out)
		}
		if got := f.counts(tickets[2]); got != "" {
			t.Errorf("read after the limit: %q", got)
		}
	})
}
