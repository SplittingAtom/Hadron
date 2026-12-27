package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
)

// telemetryView is the part of a lane's telemetry the CLI prints.
type telemetryView struct {
	Lane struct {
		DisplayID string `json:"display_id"`
		Status    string `json:"status"`
	} `json:"lane"`
	Progress struct {
		Tickets     int     `json:"tickets"`
		Done        int     `json:"done"`
		Cancelled   int     `json:"cancelled"`
		PercentDone float64 `json:"percent_done"`
	} `json:"progress"`
	Stages []struct {
		Stage      string   `json:"stage"`
		Count      int      `json:"count"`
		P50Seconds *float64 `json:"p50_seconds"`
	} `json:"stages"`
	Cost struct {
		Total struct {
			Dollars float64 `json:"dollars"`
			Count   int     `json:"count"`
		} `json:"total"`
	} `json:"cost"`
	Concurrency struct {
		Cap     int `json:"cap"`
		Running int `json:"running"`
	} `json:"concurrency"`
	Health struct {
		StaleLanes  int `json:"stale_lanes"`
		OverdueRuns int `json:"overdue_runs"`
	} `json:"health"`
}

// laneTelemetry prints a lane's telemetry on one line: progress, the median
// lead time, cost, running agents against the cap, and whether the lane is
// stale. The whole of it is GET /lanes/{id}/telemetry.
func laneTelemetry(c *Client, base string, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: hadron lane telemetry <lane>")
	}
	data, err := c.Get(base + "/lanes/" + seg(args[0]) + "/telemetry")
	if err != nil {
		return err
	}
	t, err := decodeAs[telemetryView](data, "the lane's telemetry")
	if err != nil {
		return err
	}
	fmt.Fprintln(out, telemetryLine(t))
	return nil
}

// telemetryLine is a lane's telemetry on one line.
func telemetryLine(t *telemetryView) string {
	open := t.Progress.Tickets - t.Progress.Cancelled
	parts := []string{fmt.Sprintf("%d/%d done (%.0f%%)", t.Progress.Done, open, t.Progress.PercentDone)}

	lead := "lead time p50 -"
	for _, s := range t.Stages {
		if s.Stage == "lead_time" && s.P50Seconds != nil {
			lead = fmt.Sprintf("lead time p50 %s (n=%d)", duration(int64(*s.P50Seconds)), s.Count)
		}
	}
	parts = append(parts, lead,
		fmt.Sprintf("cost $%.2f over %s", t.Cost.Total.Dollars, runCount(t.Cost.Total.Count)),
		fmt.Sprintf("running %d/%d", t.Concurrency.Running, t.Concurrency.Cap))
	if t.Health.OverdueRuns > 0 {
		parts = append(parts, fmt.Sprintf("%d overdue", t.Health.OverdueRuns))
	}
	if t.Health.StaleLanes > 0 {
		parts = append(parts, "STALE")
	} else {
		parts = append(parts, "not stale")
	}
	return fmt.Sprintf("lane %s %s: %s", t.Lane.DisplayID, t.Lane.Status, strings.Join(parts, ", "))
}

func runCount(n int) string {
	if n == 1 {
		return "1 run"
	}
	return fmt.Sprintf("%d runs", n)
}
