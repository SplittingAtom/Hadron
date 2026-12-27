package cli

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var deployStarted = regexp.MustCompile(`^deploy ([0-9a-f-]{36}) running: `)

// TestDeployCommands is HDN-21 ac-4: deploy start and finish, each printing
// one line, with ls and show. It runs against the real router and database.
func TestDeployCommands(t *testing.T) {
	in := newInstance(t)
	lane := in.newLane("Deploys")
	in.ok(cmdLane, "start", lane)
	a, b := in.newTicket("ready"), in.newTicket("ready")
	wave := lane + "-W1"
	in.ok(cmdWave, "plan", lane, "--tickets="+a.DisplayID+","+b.DisplayID)
	in.ok(cmdEvent, a.DisplayID, "merged", "pr_number=41", "commit_sha=abc1234")
	in.ok(cmdEvent, b.DisplayID, "merged", "pr_number=42", "commit_sha=abc1234")

	want(t, in.ok(cmdDeploy, "ls", lane), "No deploys.\n")
	// A wave that is not merged is not deployed.
	contains(t, in.refused(cmdDeploy, "start", wave, "--env=production"), "WAVE_NOT_MERGED", wave+" is planned")
	in.ok(cmdWave, "start", wave)
	in.ok(cmdWave, "merged", wave)

	// start prints the deploy's id second on its line.
	out := in.ok(cmdDeploy, "start", strings.ToLower(wave), "--env=production", "--version=v1.4.0", "--commit=abc1234def5678", "--notes=first try")
	m := deployStarted.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("deploy start printed %q", out)
	}
	first := m[1]
	want(t, out, "deploy "+first+" running: "+wave+" to production (v1.4.0, abc1234def56)\n")
	contains(t, in.refused(cmdDeploy, "start", wave, "--env=production"), "DEPLOY_RUNNING", first)

	// A failed deploy leaves the wave merged. finish takes the wave.
	want(t, in.ok(cmdDeploy, "finish", wave, "failed", "--browser-passed=10", "--browser-failed=2", "--notes=two checks failed"),
		"deploy "+first+" failed: "+wave+" to production (v1.4.0, abc1234def56), browser 10 passed 2 failed, wave merged\n")
	contains(t, in.refused(cmdDeploy, "finish", wave, "succeeded"), "DEPLOY_NOT_RUNNING")
	contains(t, in.refused(cmdDeploy, "finish", first, "succeeded"), "DEPLOY_FINISHED")

	// A succeeded one moves the wave to deployed and writes the events: the
	// CLI's way to a deployed wave.
	out = in.ok(cmdDeploy, "start", wave, "--env", "production")
	second := deployStarted.FindStringSubmatch(out)[1]
	want(t, out, "deploy "+second+" running: "+wave+" to production\n")
	staging := deployStarted.FindStringSubmatch(in.ok(cmdDeploy, "start", wave, "--env=staging"))[1]
	contains(t, in.refused(cmdDeploy, "finish", wave, "succeeded"), "environment", "staging", "production")
	want(t, in.ok(cmdDeploy, "finish", wave, "rolled_back", "--env=staging"),
		"deploy "+staging+" rolled_back: "+wave+" to staging, wave merged\n")
	succeeded := "deploy " + second + " succeeded: " + wave + " to production (v1.4.1, abc1234), wave deployed, deployed event on 2 tickets (" + a.DisplayID + ", " + b.DisplayID + ")\n"
	want(t, in.ok(cmdDeploy, "finish", second, "succeeded", "--version=v1.4.1", "--commit=abc1234"), succeeded)
	// Sent again, it prints the same and changes nothing.
	want(t, in.ok(cmdDeploy, "finish", second, "succeeded"), succeeded)
	contains(t, in.ok(cmdEvent, a.DisplayID), "deployed", "deploy_id="+second)
	contains(t, in.ok(cmdLane, "show", lane), "wave "+wave+" deployed")

	// ls, of the lane and of the wave, newest first, one line each.
	list := in.ok(cmdDeploy, "ls", lane)
	lines := strings.Split(strings.TrimRight(list, "\n"), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], staging+"  rolled_back") || !strings.HasPrefix(lines[1], second+"  succeeded") ||
		!strings.HasPrefix(lines[2], first+"  failed") {
		t.Errorf("deploy ls printed:\n%s", list)
	}
	contains(t, lines[2], wave+" to production (v1.4.0, abc1234def56)", "started 20", "took ", "browser 10 passed 2 failed", "| two checks failed")
	want(t, in.ok(cmdDeploy, "ls", wave), list)
	want(t, in.ok(cmdDeploy, "ls", wave, "--status=failed"), lines[2]+"\n")
	want(t, in.ok(cmdDeploy, "ls", lane, "--status=running"), "No deploys.\n")
	// A UUID is a lane's, and failing that a wave's.
	var detail struct {
		ID    string `json:"id"`
		Waves []struct {
			ID string `json:"id"`
		} `json:"waves"`
	}
	in.get("/lanes/"+lane, &detail)
	want(t, in.ok(cmdDeploy, "ls", detail.ID), list)
	want(t, in.ok(cmdDeploy, "ls", detail.Waves[0].ID), list)
	contains(t, in.refused(cmdDeploy, "ls", lane+"-W9"), "NOT_FOUND")
	contains(t, in.refused(cmdDeploy, "ls", "00000000-0000-4000-8000-000000000000"), "NOT_FOUND", "lane not found")
	contains(t, in.refused(cmdDeploy, "ls", lane, "--status=exploded"), "BAD_REQUEST")

	// show: the one line of the finish, with who started it and the notes.
	shown := in.ok(cmdDeploy, "show", first)
	contains(t, shown, "deploy "+first+" failed: "+wave+" to production (v1.4.0, abc1234def56), browser 10 passed 2 failed, wave deployed, started 20", " by ", "| two checks failed")
	if strings.Count(shown, "\n") != 1 {
		t.Errorf("deploy show printed more than one line: %q", shown)
	}
	contains(t, in.refused(cmdDeploy, "show", wave), "NOT_FOUND")

	// Rolled back afterwards.
	want(t, in.ok(cmdDeploy, "finish", second, "rolled_back", "--notes=error rate doubled"),
		"deploy "+second+" rolled_back: "+wave+" to production (v1.4.1, abc1234), wave deployed, deployed event on 2 tickets ("+a.DisplayID+", "+b.DisplayID+")\n")
	contains(t, in.ok(cmdLane, "log", lane), "rolled back after it succeeded", "(reason: error rate doubled)")
}

// TestDeployUsage holds what the deploy commands refuse before they call the
// API, and the lines they build.
func TestDeployUsage(t *testing.T) {
	c := NewClientWithConfig("http://127.0.0.1:1", "k")
	for args, wants := range map[string]string{
		"":                                    "usage: hadron deploy <command>",
		"launch":                              "unknown deploy command: launch",
		"start":                               "usage: hadron deploy start",
		"start W1 W2 --env=p":                 "usage: hadron deploy start",
		"start W1":                            "--env is required",
		"start W1 --nope=1":                   "unknown flag --nope",
		"finish W1":                           "usage: hadron deploy finish",
		"finish W1 failed --nope":             "unknown flag --nope",
		"finish W1 failed --browser-passed=x": "--browser-passed: expected a whole number",
		"finish W1 failed --browser-failed=x": "--browser-failed: expected a whole number",
		"ls":                                  "usage: hadron deploy ls",
		"ls L1 --nope":                        "unknown flag --nope",
		"show":                                "usage: hadron deploy show",
		// Nothing listens there: the request itself fails.
		"start W1 --env=p":  "request failed",
		"finish W1 failed":  "request failed",
		"ls CAT-L1":         "request failed",
		"show some-deploy":  "request failed",
		"ls CAT-L1-W1":      "request failed",
		"finish W1 --env=p": "usage: hadron deploy finish",
	} {
		err := cmdDeploy(c, "/api/v1/projects/p", strings.Fields(args), new(strings.Builder))
		if err == nil || !strings.Contains(err.Error(), wants) {
			t.Errorf("hadron deploy %s: error %v, want %q", args, err, wants)
		}
	}

	started := time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)
	finished := started.Add(3 * time.Minute)
	d := deployView{ID: "id", WaveDisplayID: "CAT-L1-W1", Environment: "production", Status: "running", StartedAt: started}
	want(t, deployLine(d), "id  running     CAT-L1-W1 to production  started 2026-01-31T09:00:00Z")
	want(t, deployResult(d), "deploy id running: CAT-L1-W1 to production")
	d.Status, d.FinishedAt, d.Version, d.WaveStatus, d.DeployedTickets = "succeeded", &finished, "v1", "deployed", []string{"CAT-7"}
	want(t, deployLine(d), "id  succeeded   CAT-L1-W1 to production (v1)  started 2026-01-31T09:00:00Z  took 3m")
	want(t, deployResult(d), "deploy id succeeded: CAT-L1-W1 to production (v1), wave deployed, deployed event on 1 ticket (CAT-7)")
	want(t, shortCommit("abc"), "abc")
}
