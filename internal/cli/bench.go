package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

const benchUsage = `usage: hadron bench <command>
  list [--environment=E] [--page=N]
                           The project's benchmarks and how each stands
  show <benchmark> [--environment=E]
                           One benchmark, its baseline and how it is measured
  history <benchmark> [--environment=E] [--limit=N]
                           Its results, baselines and changes
  define <key> --name=N --area=A --unit=U --better=lower|higher --kind=timed|exact|observed
         --how="command and link" [--limit=PERCENT] [--target=N] [--reason=R] [--approved-by=WHO]
  edit <benchmark> [--name=N] [--area=A] [--how=H] [--limit=PERCENT] [--target=N] [--method=N]
         [--active=true|false] [--reason=R] [--approved-by=WHO]
                           A change to the limit, target, method or active state needs a reason
  baseline <benchmark> --run=ID | --value=N --environment=E  --reason=R [--approved-by=WHO]
  send <file>...           Send runs, the first measured first. Each file is the JSON of one run
                           (POST /benchmark-runs); - is standard input. One sent before is not
                           stored again
  runs [--environment=E] [--page=N]
  void <run> --reason=R [--approved-by=WHO]
                           Take a bad run out of every comparison; it stays to be seen
A benchmark is its reference (CODE-Bn), its key or its UUID, and a run is its UUID.
What makes a benchmark looser, or clears a slowdown or a missed target, needs --approved-by, the
Project Admin or owner who approved it.
Never enter an approval that nobody gave.`

// cmdBench is the commands on benchmarks. It sends no name for the caller: the
// one the other commands use holds the machine's hostname, and a project may
// show its benchmarks to everyone. The server uses the key's name.
func cmdBench(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(benchUsage)
	}
	sub := args[0]
	a, err := parseArgs(args[1:], []string{"environment", "page", "limit", "name", "area", "unit", "better", "kind", "how",
		"target", "method", "active", "reason", "approved-by", "run", "value"}, nil)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, benchUsage)
	}
	named := 1
	if sub == "list" || sub == "runs" {
		named = 0
	}
	if len(a.pos) < named || len(a.pos) > named && sub != "send" {
		return errors.New(benchUsage)
	}

	switch sub {
	case "list":
		return benchList(c, base+"/benchmarks"+a.query("environment", "environment", "page", "page"), out)
	case "show":
		return benchStatus(c, http.MethodGet, base+"/benchmarks/"+seg(a.pos[0])+a.query("environment", "environment"), nil, out)
	case "history":
		return benchHistory(c, base+"/benchmarks/"+seg(a.pos[0])+"/history"+a.query("environment", "environment", "limit", "limit"), out)
	case "define", "edit":
		body, err := benchBody(a)
		if err != nil {
			return err
		}
		if sub == "edit" {
			return benchStatus(c, http.MethodPatch, base+"/benchmarks/"+seg(a.pos[0]), body, out)
		}
		body["key"] = a.pos[0]
		return benchStatus(c, http.MethodPost, base+"/benchmarks", body, out)
	case "baseline":
		body := map[string]any{}
		a.setString(body, "run", "run_id")
		a.setString(body, "environment", "environment")
		a.setApproval(body)
		if err := a.setFloat(body, "value", "value"); err != nil {
			return err
		}
		return benchStatus(c, http.MethodPost, base+"/benchmarks/"+seg(a.pos[0])+"/baseline", body, out)
	case "send":
		return benchSend(c, base, a.pos, os.Stdin, out)
	case "runs":
		return benchRuns(c, base+"/benchmark-runs"+a.query("environment", "environment", "page", "page"), out)
	case "void":
		body := map[string]any{}
		a.setApproval(body)
		data, err := c.Post(base+"/benchmark-runs/"+seg(a.pos[0])+"/void", body)
		if err != nil {
			return err
		}
		run, err := decodeAs[models.BenchmarkRunDetail](data, "the run")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, benchRunLine(&run.BenchmarkRun))
		return nil
	default:
		return fmt.Errorf("unknown bench command: %s\n%s", sub, benchUsage)
	}
}

func (a *cmdArgs) setApproval(body map[string]any) {
	a.setString(body, "reason", "reason")
	a.setString(body, "approved-by", "approved_by")
}

// benchBody is what define and edit send.
func benchBody(a *cmdArgs) (map[string]any, error) {
	body := map[string]any{}
	for _, field := range []string{"name", "area", "unit", "better", "kind", "how"} {
		a.setString(body, field, field)
	}
	a.setApproval(body)
	if v, ok := a.value("active"); ok {
		active, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("--active: expected true or false, got %q", v)
		}
		body["active"] = active
	}
	return body, errors.Join(a.setFloat(body, "limit", "limit_percent"), a.setFloat(body, "target", "target"), a.setInt(body, "method", "method"))
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// change is a change in percent, with its sign.
func change(percent float64) string { return fmt.Sprintf("%+.1f %%", percent) }

// benchLine is a benchmark on one line:
// HDN-B3 [worse, over target] API: Read one ticket (ticket-read) 31 ms in production, +24.0 % from 25, target 20; worse in heavy
func benchLine(b *models.BenchmarkStatus) string {
	state := string(b.State)
	if b.OverTarget {
		state += ", over target"
	}
	if !b.Active {
		state += ", switched off"
	}
	line := fmt.Sprintf("%s [%s] %s: %s (%s)", b.DisplayID, state, oneLine(b.Area), oneLine(b.Name), b.Key)
	judged := b.Latest
	if b.Judged != nil {
		judged = b.Judged
	}
	switch {
	case judged == nil:
		line += " no result"
	case judged.Value == nil:
		line += " not measured: " + oneLine(judged.Error)
	default:
		line += " " + num(*judged.Value) + " " + b.Unit
	}
	if b.Environment != "" {
		line += " in " + b.Environment
	}
	if b.ChangePercent != nil && b.Baseline != nil {
		line += fmt.Sprintf(", %s from %s", change(*b.ChangePercent), num(b.Baseline.Value))
	}
	if b.Target != nil {
		line += ", target " + num(*b.Target)
		if !b.TargetApproved {
			line += " (proposed)"
		}
	}
	// What the state above does not say.
	elsewhere := func(what string, in []string, said bool) {
		in = slices.DeleteFunc(slices.Clone(in), func(e string) bool { return said && e == b.Environment })
		if len(in) > 0 {
			line += "; " + what + " in " + strings.Join(in, ", ")
		}
	}
	elsewhere("worse", b.WorseIn, b.State == models.BenchmarkWorse)
	elsewhere("over target", b.OverTargetIn, b.OverTarget)
	return line
}

func benchList(c *Client, path string, out io.Writer) error {
	data, err := c.Get(path)
	if err != nil {
		return err
	}
	list, err := decodeAs[page[models.BenchmarkStatus]](data, "the benchmarks")
	if err != nil {
		return err
	}
	if len(list.Items) == 0 {
		fmt.Fprintln(out, "No benchmarks.")
	}
	for i := range list.Items {
		fmt.Fprintln(out, benchLine(&list.Items[i]))
	}
	list.more(out)
	return nil
}

// benchStatus sends a request that answers with a benchmark, and prints it.
func benchStatus(c *Client, method, path string, body any, out io.Writer) error {
	data, err := c.do(method, path, body)
	if err != nil {
		return err
	}
	b, err := decodeAs[models.BenchmarkStatus](data, "the benchmark")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s\n%s, %s is better, limit %s %%, method %d\n", benchLine(b), b.Kind, b.Better, num(b.LimitPercent), b.Method)
	if b.TargetApproved && b.ApprovedTarget != nil {
		fmt.Fprintf(out, "target %s approved by %s", num(*b.ApprovedTarget), oneLine(b.TargetApprovedBy))
		if b.TargetTightenedBy != "" {
			fmt.Fprintf(out, ", made stricter by %s: %s", oneLine(b.TargetTightenedBy), num(*b.Target))
		}
		fmt.Fprintln(out)
	}
	if b.Environment != "" {
		fmt.Fprintf(out, "environment %s (of %s), ", b.Environment, strings.Join(b.Environments, ", "))
		if b.Baseline != nil {
			fmt.Fprintf(out, "baseline %s since %s\n", num(b.Baseline.Value), clock(b.Baseline.CreatedAt))
		} else {
			fmt.Fprintf(out, "no baseline: %d of the first %d runs\n", b.ComparedRuns, models.BaselineRuns)
		}
	}
	if b.Latest != nil {
		fmt.Fprintln(out, "latest: "+benchResultLine(b.Latest))
	}
	for _, f := range b.Flags {
		fmt.Fprintf(out, "flag in %s: decision %s", f.Environment, f.DecisionKey)
		if f.TicketDisplayID != "" {
			fmt.Fprintf(out, ", ticket %s", f.TicketDisplayID)
		}
		if f.Accepted {
			fmt.Fprintf(out, ", accepted until %s by %s", f.AcceptedUntil, oneLine(f.AcceptedBy))
		}
		fmt.Fprintln(out)
	}
	for _, m := range b.Earlier {
		fmt.Fprintf(out, "earlier method %d:", m.Method)
		if m.Last != nil {
			fmt.Fprintf(out, " ended at %s %s", num(*m.Last.Value), b.Unit)
		}
		if m.Baseline != nil {
			fmt.Fprintf(out, ", baseline %s", num(m.Baseline.Value))
		}
		if m.ChangePercent != nil {
			fmt.Fprintf(out, ", %s", change(*m.ChangePercent))
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintf(out, "how: %s\n", b.How)
	return nil
}

// benchResultLine is a result with its run on one line.
func benchResultLine(r *models.BenchmarkResult) string {
	line := clock(r.Run.MeasuredAt) + " " + r.Run.Environment + " " + r.Run.Version + "  "
	if r.Value == nil {
		line += "failed: " + oneLine(r.Error)
	} else {
		line += num(*r.Value) + " " + r.Unit
		if r.Second != nil {
			line += fmt.Sprintf(" (%s, %s)", num(r.First.Value), num(r.Second.Value))
		}
	}
	switch {
	case r.Run.VoidedAt != nil:
		line += ", voided: " + oneLine(r.Run.VoidReason)
	case r.Run.History:
		line += ", history"
	case r.Value != nil && !r.Compared:
		line += ", too few samples"
	}
	return fmt.Sprintf("%s, method %d, run %s", line, r.Method, r.Run.ID)
}

func benchHistory(c *Client, path string, out io.Writer) error {
	data, err := c.Get(path)
	if err != nil {
		return err
	}
	h, err := decodeAs[models.BenchmarkHistory](data, "the history")
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Results:")
	for i := range h.Results {
		fmt.Fprintln(out, "  "+benchResultLine(&h.Results[i]))
	}
	fmt.Fprintln(out, "Baselines:")
	for _, b := range h.Baselines {
		until := "in force"
		if b.ReplacedAt != nil {
			until = "until " + clock(*b.ReplacedAt)
		}
		fmt.Fprintf(out, "  %s in %s, method %d, %s, %s\n", num(b.Value), b.Environment, b.Method, clock(b.CreatedAt), until)
	}
	fmt.Fprintln(out, "Changes:")
	for _, ch := range h.Changes {
		approved := ""
		if ch.ApprovedBy != "" {
			approved = ", approved by " + oneLine(ch.ApprovedBy)
		}
		fmt.Fprintf(out, "  %s %s: %v to %v by %s%s: %s\n", clock(ch.CreatedAt), ch.Field, orNone(ch.OldValue), ch.NewValue, oneLine(ch.EnteredBy), approved, oneLine(ch.Reason))
	}
	return nil
}

func orNone(v any) any {
	if v == nil {
		return "none"
	}
	return v
}

func benchRunLine(r *models.BenchmarkRun) string {
	line := fmt.Sprintf("%s  %s %s %s, %d results", r.ID, clock(r.MeasuredAt), r.Environment, r.Version, r.ResultCount)
	if r.FailedCount > 0 {
		line += fmt.Sprintf(", %d failed", r.FailedCount)
	}
	if r.History {
		line += ", history"
	}
	if r.VoidedAt != nil {
		line += ", voided: " + oneLine(r.VoidReason)
		if r.VoidApprovedBy != "" {
			line += fmt.Sprintf(" (approved by %s, entered by %s)", oneLine(r.VoidApprovedBy), oneLine(r.VoidedBy))
		}
	}
	return line
}

func benchRuns(c *Client, path string, out io.Writer) error {
	data, err := c.Get(path)
	if err != nil {
		return err
	}
	runs, err := decodeAs[page[models.BenchmarkRun]](data, "the runs")
	if err != nil {
		return err
	}
	if len(runs.Items) == 0 {
		fmt.Fprintln(out, "No runs.")
	}
	for i := range runs.Items {
		fmt.Fprintln(out, benchRunLine(&runs.Items[i]))
	}
	runs.more(out)
	return nil
}

// benchSend sends the runs in the files. All are read first, and they go in the
// order they were measured: the first three make the baseline.
func benchSend(c *Client, base string, files []string, stdin io.Reader, out io.Writer) error {
	type run struct {
		file     string
		body     json.RawMessage
		measured time.Time
	}
	runs := make([]run, len(files))
	for i, file := range files {
		var body []byte
		var err error
		if file == "-" {
			body, err = io.ReadAll(stdin)
		} else {
			body, err = os.ReadFile(file)
		}
		if err != nil {
			return err
		}
		var head struct {
			MeasuredAt time.Time `json:"measured_at"`
		}
		if err := json.Unmarshal(body, &head); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		runs[i] = run{file, body, head.MeasuredAt}
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].measured.Before(runs[j].measured) })
	for _, r := range runs {
		data, status, err := c.send(http.MethodPost, base+"/benchmark-runs", r.body)
		if err != nil {
			return fmt.Errorf("%s: %w", r.file, err)
		}
		stored, err := decodeAs[models.BenchmarkRunDetail](data, "the run")
		if err != nil {
			return err
		}
		did := "stored"
		if status == http.StatusOK {
			did = "was stored before"
		}
		fmt.Fprintf(out, "%s %s: %s\n", oneLine(stored.RunKey), did, benchRunLine(&stored.BenchmarkRun))
		if stored.Warning != "" {
			fmt.Fprintf(out, "warning: %s: %s\n", r.file, stored.Warning)
		}
	}
	return nil
}
