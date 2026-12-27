package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const deployUsage = `usage: hadron deploy <command>
  start <wave> --env=E [--version=V] [--commit=SHA] [--notes=N]
  finish <deploy|wave> <succeeded|failed|rolled_back> [--browser-passed=N] [--browser-failed=N]
         [--notes=N] [--version=V] [--commit=SHA] [--env=E]
  ls <lane|wave> [--status=S]
  show <deploy>
A deploy is named by the UUID that start prints second on its line. finish also
takes the wave, and finishes its running deploy (--env says which, when the
wave is being deployed to more than one environment).`

// deployView is the part of a deploy the CLI prints.
type deployView struct {
	ID              string     `json:"id"`
	WaveDisplayID   string     `json:"wave_display_id"`
	Environment     string     `json:"environment"`
	Version         string     `json:"version"`
	CommitSHA       string     `json:"commit_sha"`
	Status          string     `json:"status"`
	BrowserPassed   int        `json:"browser_passed"`
	BrowserFailed   int        `json:"browser_failed"`
	Notes           string     `json:"notes"`
	StartedBy       string     `json:"started_by"`
	StartedAt       time.Time  `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at"`
	WaveStatus      string     `json:"wave_status"`
	DeployedTickets []string   `json:"deployed_tickets"`
}

func cmdDeploy(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(deployUsage)
	}
	rest := args[1:]
	switch args[0] {
	case "start":
		return deployStart(c, base, rest, out)
	case "finish":
		return deployFinish(c, base, rest, out)
	case "ls":
		return deployList(c, base, rest, out)
	case "show":
		return deployShow(c, base, rest, out)
	default:
		return fmt.Errorf("unknown deploy command: %s\n%s", args[0], deployUsage)
	}
}

// what is the wave, the environment and what was deployed: "CAT-L1-W1 to
// production (v1.4.0, 9f2c1ab)".
func (d deployView) what() string {
	s := d.WaveDisplayID + " to " + oneLine(d.Environment)
	var parts []string
	if d.Version != "" {
		parts = append(parts, oneLine(d.Version))
	}
	if d.CommitSHA != "" {
		parts = append(parts, shortCommit(d.CommitSHA))
	}
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	return s
}

func shortCommit(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// deployStart records that a deploy of a wave has begun. The line it prints
// has the deploy's UUID second, for `deploy finish`.
func deployStart(c *Client, base string, args []string, out io.Writer) error {
	const usage = "usage: hadron deploy start <wave> --env=E [--version=V] [--commit=SHA] [--notes=N]"
	a, err := parseArgs(args, []string{"env", "version", "commit", "notes"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) != 1 {
		return errors.New(usage)
	}
	if _, ok := a.value("env"); !ok {
		return errors.New("--env is required: where the wave is being deployed\n" + usage)
	}
	body := map[string]any{}
	a.setString(body, "env", "environment")
	a.setString(body, "version", "version")
	a.setString(body, "commit", "commit_sha")
	a.setString(body, "notes", "notes")
	data, err := c.Post(base+"/waves/"+seg(a.pos[0])+"/deploys", body)
	if err != nil {
		return err
	}
	d, err := decodeAs[deployView](data, "the deploy")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "deploy %s %s: %s\n", d.ID, d.Status, d.what())
	return nil
}

// deployFinish ends a deploy, named by its UUID or by its wave, and prints
// what that did to the wave and its tickets.
func deployFinish(c *Client, base string, args []string, out io.Writer) error {
	const usage = "usage: hadron deploy finish <deploy|wave> <succeeded|failed|rolled_back> [--browser-passed=N] [--browser-failed=N] [--notes=N] [--version=V] [--commit=SHA] [--env=E]"
	a, err := parseArgs(args, []string{"browser-passed", "browser-failed", "notes", "version", "commit", "env"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) != 2 {
		return errors.New(usage)
	}
	body := map[string]any{"status": a.pos[1]}
	if err := a.setInt(body, "browser-passed", "browser_passed"); err != nil {
		return err
	}
	if err := a.setInt(body, "browser-failed", "browser_failed"); err != nil {
		return err
	}
	a.setString(body, "notes", "notes")
	a.setString(body, "version", "version")
	a.setString(body, "commit", "commit_sha")
	a.setString(body, "env", "environment")
	data, err := c.Post(base+"/deploys/"+seg(a.pos[0])+"/finish", body)
	if err != nil {
		return err
	}
	d, err := decodeAs[deployView](data, "the deploy")
	if err != nil {
		return err
	}
	fmt.Fprintln(out, deployResult(*d))
	return nil
}

// deployResult is a finished deploy on one line: how it ended, the browser
// checks when any were counted, the wave's status and the tickets that hold
// its deployed event.
func deployResult(d deployView) string {
	line := fmt.Sprintf("deploy %s %s: %s", d.ID, d.Status, d.what())
	if d.BrowserPassed+d.BrowserFailed > 0 {
		line += fmt.Sprintf(", browser %d passed %d failed", d.BrowserPassed, d.BrowserFailed)
	}
	if d.WaveStatus != "" {
		line += ", wave " + d.WaveStatus
	}
	if n := len(d.DeployedTickets); n > 0 {
		line += fmt.Sprintf(", deployed event on %s (%s)", ticketCount(n), strings.Join(d.DeployedTickets, ", "))
	}
	return line
}

// waveRef tells a wave's display id from a lane's.
var waveRef = regexp.MustCompile(`(?i)-L\d+-W\d+$`)

// deployList prints the deploys of a lane's waves or of one wave, newest
// first. A UUID is taken for a lane's, and for a wave's when no lane has it.
func deployList(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"status", "page"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) != 1 {
		return errors.New("usage: hadron deploy ls <lane|wave> [--status=S]")
	}
	ref, query := strings.TrimSpace(a.pos[0]), a.query("status", "status", "page", "page")
	lanePath, wavePath := base+"/lanes/"+seg(ref)+"/deploys"+query, base+"/waves/"+seg(ref)+"/deploys"+query
	path := lanePath
	if waveRef.MatchString(ref) {
		path = wavePath
	}
	data, status, err := c.send(http.MethodGet, path, nil)
	if err != nil && status == http.StatusNotFound && path == lanePath {
		if byWave, _, waveErr := c.send(http.MethodGet, wavePath, nil); waveErr == nil {
			data, err = byWave, nil
		}
	}
	if err != nil {
		return err
	}
	deploys, err := decodeAs[page[deployView]](data, "the deploys")
	if err != nil {
		return err
	}
	if len(deploys.Items) == 0 {
		fmt.Fprintln(out, "No deploys.")
		return nil
	}
	for _, d := range deploys.Items {
		fmt.Fprintln(out, deployLine(d))
	}
	deploys.more(out)
	return nil
}

// deployLine is a deploy on one line of `deploy ls`.
func deployLine(d deployView) string {
	line := fmt.Sprintf("%s  %-11s %s  started %s", d.ID, d.Status, d.what(), clock(d.StartedAt))
	if d.FinishedAt != nil {
		line += "  took " + duration(int64(d.FinishedAt.Sub(d.StartedAt).Seconds()))
	}
	if d.BrowserPassed+d.BrowserFailed > 0 {
		line += fmt.Sprintf("  browser %d passed %d failed", d.BrowserPassed, d.BrowserFailed)
	}
	if d.Notes != "" {
		line += "  | " + oneLine(d.Notes)
	}
	return line
}

func deployShow(c *Client, base string, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: hadron deploy show <deploy>")
	}
	data, err := c.Get(base + "/deploys/" + seg(args[0]))
	if err != nil {
		return err
	}
	d, err := decodeAs[deployView](data, "the deploy")
	if err != nil {
		return err
	}
	line := deployResult(*d) + ", started " + clock(d.StartedAt)
	if d.StartedBy != "" {
		line += " by " + oneLine(d.StartedBy)
	}
	if d.Notes != "" {
		line += "  | " + oneLine(d.Notes)
	}
	fmt.Fprintln(out, line)
	return nil
}
