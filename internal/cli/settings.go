package cli

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const settingsUsage = `usage: hadron settings set <setting> <value>
  default-agent-cap <N>            The agent cap a lane gets when it is created, 1 to 100.
                                   Needs an owner key in HADRON_API_KEY. It changes the lanes
                                   created afterwards only: the cap of a lane that exists is
                                   changed with 'hadron lane edit <lane> --cap=N'
  merged-means-done <on|off>       Events move tickets: pr_opened to in_review, merged to done
  github-sync <on|off>             The GitHub sync job records this project's pull requests
                                   as events. Needs an owner key in HADRON_API_KEY, and a
                                   deployment that runs the job
  coordinator-notes <on|off>       The project's memories are coordinator's notes, which are
                                   reviewed, edited and pinned (see: hadron memory)
  benchmark-environment <name>     The environment whose benchmarks a gate looks at, production
                                   by default. Needs an owner key in HADRON_API_KEY
  benchmarks-not-needed <on|off>   Mark the project as not needing benchmarks
  lane-stale-minutes <N>           Minutes after its last heartbeat at which a lane is stale
  run-overdue-minutes <role> <N>   Minutes a run of the role (implementer, reviewer, chore,
                                   other) may be running before it is overdue`

// settingsBody reads `<setting> <value>` into the settings of a project
// update. It returns the setting as the answer names it, and what to print
// after its new value.
func settingsBody(args []string) (settings map[string]any, name, note string, err error) {
	number := func(text string) (int, error) {
		n, err := strconv.Atoi(text)
		if err != nil {
			return 0, fmt.Errorf("%s: expected a whole number, got %q\n%s", args[0], text, settingsUsage)
		}
		return n, nil
	}
	switch {
	case len(args) == 2 && args[0] == "default-agent-cap":
		n, err := number(args[1])
		if err != nil {
			return nil, "", "", err
		}
		return map[string]any{"default_agent_cap": n}, "default agent cap", " for lanes created from now on", nil
	case len(args) == 2 && args[0] == "lane-stale-minutes":
		n, err := number(args[1])
		if err != nil {
			return nil, "", "", err
		}
		return map[string]any{"lane_stale_minutes": n}, "lane stale minutes", "", nil
	case len(args) == 2 && (args[0] == "merged-means-done" || args[0] == "github-sync" || args[0] == "coordinator-notes" || args[0] == "benchmarks-not-needed"):
		on, known := map[string]bool{"on": true, "true": true, "off": false, "false": false}[strings.ToLower(args[1])]
		if !known {
			return nil, "", "", fmt.Errorf("%s: expected on or off, got %q\n%s", args[0], args[1], settingsUsage)
		}
		switch args[0] {
		case "github-sync":
			return map[string]any{"github_sync": on}, "GitHub sync", "", nil
		case "benchmarks-not-needed":
			return map[string]any{"benchmarks_not_needed": on}, "benchmarks not needed", "", nil
		case "coordinator-notes":
			return map[string]any{"coordinator_notes": on}, "coordinator's notes", "", nil
		}
		return map[string]any{"merged_means_done": on}, "merged means done", "", nil
	case len(args) == 2 && args[0] == "benchmark-environment":
		return map[string]any{"benchmark_environment": args[1]}, "benchmark environment", "", nil
	case len(args) == 3 && args[0] == "run-overdue-minutes":
		n, err := number(args[2])
		if err != nil {
			return nil, "", "", err
		}
		// The server says which roles there are.
		return map[string]any{"run_overdue_minutes": map[string]any{args[1]: n}}, "run overdue minutes for " + args[1], "", nil
	}
	return nil, "", "", errors.New(settingsUsage)
}

// cmdSettings changes one setting of the project. default-agent-cap,
// github-sync and benchmark-environment are the owner's: the server accepts them only from an owner
// key, so HADRON_API_KEY must be one, and its refusal says so.
func cmdSettings(c *Client, base string, args []string, out io.Writer) error {
	if len(args) < 1 || args[0] != "set" {
		return errors.New(settingsUsage)
	}
	settings, name, note, err := settingsBody(args[1:])
	if err != nil {
		return err
	}
	data, err := c.Patch(base, map[string]any{"settings": settings})
	if err != nil {
		return err
	}
	project, err := decodeAs[struct {
		Slug string `json:"slug"`
	}](data, "the project")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "project %s: %s %s%s\n", project.Slug, name, args[len(args)-1], note)
	return nil
}
