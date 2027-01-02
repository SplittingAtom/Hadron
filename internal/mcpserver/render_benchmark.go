package mcpserver

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
)

// benchmarkRows is how many results and changes a benchmark is read with.
const benchmarkRows = 10

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// benchmarkText is a benchmark in full: what it is held to, how it stands in the
// environment of its newest run, its open flags, and its newest results and
// changes in every environment.
func benchmarkText(b *models.BenchmarkStatus, h *models.BenchmarkHistory) string {
	var t strings.Builder
	state := string(b.State)
	switch {
	case !b.Active:
		state = "switched off"
	case b.OverTarget:
		state += ", over target"
	}
	if b.Environment != "" {
		state += " in " + line(b.Environment, 100)
	}
	fmt.Fprintf(&t, "%s [%s] %s (%s)\n%s, %s, %s is better, limit %s %%, method %d", b.DisplayID, state, b.Name, b.Key,
		b.Area, b.Kind, b.Better, number(b.LimitPercent), b.Method)
	if b.Target != nil {
		fmt.Fprintf(&t, "\ntarget %s %s", number(*b.Target), b.Unit)
		if !b.TargetApproved {
			t.WriteString(", proposed and not approved")
		}
	}
	if b.Baseline != nil {
		fmt.Fprintf(&t, "\nbaseline %s %s", number(b.Baseline.Value), b.Unit)
		if b.ChangePercent != nil {
			fmt.Fprintf(&t, ", newest compared result %+.1f %%", *b.ChangePercent)
		}
	} else {
		fmt.Fprintf(&t, "\nno baseline yet: %d of %d results", b.ComparedRuns, models.BaselineRuns)
	}
	for _, place := range []struct {
		how string
		in  []string
	}{{"worse in", b.WorseIn}, {"over target in", b.OverTargetIn}} {
		if len(place.in) > 0 {
			fmt.Fprintf(&t, "\n%s %s", place.how, line(strings.Join(place.in, ", "), 200))
		}
	}
	for _, f := range b.Flags {
		fmt.Fprintf(&t, "\nflag in %s: decision %s", line(f.Environment, 100), f.DecisionKey)
		if f.TicketDisplayID != "" {
			t.WriteString(", ticket " + f.TicketDisplayID)
		}
		if f.Accepted {
			fmt.Fprintf(&t, ", accepted until %s by %s", f.AcceptedUntil, line(f.AcceptedBy, 40))
		}
	}
	if len(h.Results) > 0 {
		t.WriteString("\n\nNewest results")
	}
	for i := range h.Results {
		t.WriteString("\n- " + benchmarkResult(&h.Results[i], b.Method))
	}
	if len(h.Changes) > 0 {
		t.WriteString("\n\nNewest changes")
	}
	for _, c := range h.Changes[:min(len(h.Changes), benchmarkRows)] {
		old := ""
		if c.OldValue != nil {
			old = fmt.Sprintf("%v to ", c.OldValue)
		}
		fmt.Fprintf(&t, "\n- %s %s: %s%v, %s: %s", c.CreatedAt.UTC().Format(models.NoteDate), c.Field, old, orNone(c.NewValue),
			joined(", ", labelled("approved by", line(c.ApprovedBy, 40)), "entered by "+line(c.EnteredBy, 40)), line(c.Reason, 120))
	}
	t.WriteString("\n\nMeasured with: " + b.How)
	return t.String()
}

func orNone(v any) any {
	if v == nil {
		return "none"
	}
	return v
}

// benchmarkResult is one result in a row, with why it is not compared.
func benchmarkResult(r *models.BenchmarkResult, method int) string {
	what := "failed: " + line(r.Error, 120)
	if r.Value != nil {
		what = number(*r.Value) + " " + r.Unit
	}
	why := ""
	switch {
	case r.Run.VoidedAt != nil:
		why = "voided: " + line(r.Run.VoidReason, 80)
	case r.Run.History:
		why = "history, measured differently"
	case r.Method != method:
		why = fmt.Sprintf("method %d", r.Method)
	case r.Value != nil && !r.Compared:
		why = "too few samples"
	}
	size := ""
	if r.DataSize != nil {
		size = fmt.Sprintf("%d %s", r.DataSize.Count, line(r.DataSize.Of, 40))
	}
	return joined(", ", r.Run.MeasuredAt.UTC().Format(models.NoteDate)+" "+what, line(r.Run.Environment, 40), "version "+line(r.Run.Version, 12), size, why)
}
