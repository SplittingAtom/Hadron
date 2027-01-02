package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/models"
)

// runFile writes a run of the benchmark read and returns the file's name.
func runFile(t *testing.T, day int, key, result string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), key+".json")
	body := fmt.Sprintf(`{"run_key": %q, "environment": "production", "version": "abc%d", "measured_at": "2026-01-%02dT09:00:00Z",
		"results": [{"key": "read", "method": 1, %s}]}`, key, day, day, result)
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func both(first, second float64) string {
	return fmt.Sprintf(`"first": {"value": %v, "samples": 20}, "second": {"value": %v, "samples": 20}`, first, second)
}

func TestBenchCommands(t *testing.T) {
	in := newInstance(t)
	want(t, in.ok(cmdBench, "list"), "No benchmarks.\n")
	want(t, in.ok(cmdBench, "runs"), "No runs.\n")
	define := []string{"define", "read", "--name=Read one ticket", "--area=API", "--unit=ms", "--better=lower", "--kind=timed", "--how=bench.sh"}
	contains(t, in.ok(cmdBench, append(define, "--target=20", "--reason=quick")...), "-B1 [new] API: Read one ticket (read) no result, target 20 (proposed)\n",
		"timed, lower is better, limit 15 %, method 1\n", "how: bench.sh\n")
	contains(t, in.refused(cmdBench, define...), "DUPLICATE_BENCHMARK_KEY")

	// Given in any order, they are sent in the order they were measured.
	three, one, two := runFile(t, 3, "r3", both(24, 24)), runFile(t, 1, "r1", both(30, 28)), runFile(t, 2, "r2", both(20, 40))
	sent := in.ok(cmdBench, "send", three, one, two)
	contains(t, sent, "r1 stored: ", "2026-01-01T09:00:00Z production abc1, 1 results\n")
	if strings.Index(sent, "r1 ") > strings.Index(sent, "r2 ") || strings.Index(sent, "r2 ") > strings.Index(sent, "r3 ") {
		t.Errorf("sent in the order\n%s", sent)
	}
	contains(t, in.ok(cmdBench, "send", one), "r1 was stored before: ")
	contains(t, in.ok(cmdBench, "show", "read"), "[steady]", "24 ms in production, +0.0 % from 24", "environment production (of production), baseline 24 since ",
		"latest: 2026-01-03T09:00:00Z production abc3  24 ms (24, 24), method 1, run ")

	in.ok(cmdBench, "send", runFile(t, 4, "r4", both(30, 31)))
	contains(t, in.ok(cmdBench, "list", "--environment=production"), "[worse] API: Read one ticket (read) 30 ms in production, +25.0 % from 24, target 20 (proposed)\n")
	contains(t, in.refused(cmdBench, "edit", "read", "--limit=30", "--reason=r"), "APPROVAL_REQUIRED")
	contains(t, in.ok(cmdBench, "edit", "read", "--target=20", "--reason=agreed", "--approved-by=Ada", "--name=Read", "--active=true"), "[worse, over target] API: Read (read)", "target 20\n", "target 20 approved by Ada\n")
	contains(t, in.ok(cmdBench, "edit", "read", "--target=18", "--reason=r"), "target 20 approved by Ada, made stricter by ", ": 18\n")
	contains(t, in.ok(cmdBench, "edit", "read", "--active=false", "--method=2", "--reason=r", "--approved-by=Ada"), "[new, switched off]", "no baseline: 0 of the first 3 runs", "earlier method 1: ended at 30 ms, baseline 24, +25.0 %\n")
	contains(t, in.ok(cmdBench, "baseline", "read", "--value=22.5", "--environment=production", "--reason=r", "--approved-by=Ada"), "baseline 22.5 since")

	// The name the other commands use holds the hostname.
	history := in.ok(cmdBench, "history", "read")
	contains(t, history, "Results:\n  2026-01-04T09:00:00Z production abc4  30 ms (30, 31), method 1, run ", "Baselines:\n  22.5 in production, method 2, ", ", in force\n",
		"baseline: none to 24 by ", "target: 20 to 20 by ", "approved by Ada: agreed\n")
	host, _ := os.Hostname()
	if strings.Contains(history, "claude-code-") || host != "" && strings.Contains(history, "by "+host) {
		t.Errorf("the history names the machine:\n%s", history)
	}

	var runs page[models.BenchmarkRun]
	in.get("/benchmark-runs", &runs)
	newest := runs.Items[0].ID.String()
	contains(t, in.ok(cmdBench, "void", newest, "--reason=the wrong server", "--approved-by=Ada"), newest, "voided: the wrong server (approved by Ada, entered by ")
	changed := in.ok(cmdBench, "send", runFile(t, 1, "r1", both(3, 3)))
	contains(t, changed, "r1 was stored before: ", "warning: ", "r1.json: run_key r1 was sent before with other content")
	contains(t, in.ok(cmdBench, "history", "read", "--limit=1"), ", voided: the wrong server, method 1")
	contains(t, in.ok(cmdBench, "runs", "--environment=production"), "abc4, 1 results, voided: the wrong server (approved by Ada", "abc1, 1 results\n")
	contains(t, in.refused(cmdBench, "void", newest), "reason")
}

// A newer run elsewhere leaves a slowdown in the list.
func TestBenchListNamesEveryBadEnvironment(t *testing.T) {
	in := newInstance(t)
	in.ok(cmdBench, "define", "read", "--name=Read", "--area=API", "--unit=ms", "--better=lower", "--kind=timed", "--how=x", "--target=35", "--reason=r", "--approved-by=Ada")
	for day, value := range []float64{20, 20, 20, 40} {
		in.ok(cmdBench, "send", runFile(t, day+1, fmt.Sprint("r", day), both(value, value)))
	}
	in.post("/benchmark-runs", map[string]any{"run_key": "h", "environment": "heavy", "version": "v", "measured_at": "2026-01-09T09:00:00Z",
		"results": []map[string]any{{"key": "read", "method": 1, "error": "no answer"}}})
	contains(t, in.ok(cmdBench, "list"), "[failed] API: Read (read) not measured: no answer in heavy, target 35; worse in production; over target in production\n")
	contains(t, in.ok(cmdBench, "list", "--environment=production"), "40 ms in production, +100.0 % from 20, target 35\n")
}

// What has no value, or is not compared, says why.
func TestBenchResultsThatAreNotCompared(t *testing.T) {
	in := newInstance(t)
	in.ok(cmdBench, "define", "read", "--name=Read", "--area=API", "--unit=ms", "--better=lower", "--kind=timed", "--how=x")
	failed, few := runFile(t, 1, "r1", `"error": "no answer"`), runFile(t, 2, "r2", `"first": {"value": 5, "samples": 1}, "second": {"value": 5, "samples": 1}`)
	contains(t, in.ok(cmdBench, "send", failed, few), "1 results, 1 failed\n")
	contains(t, in.ok(cmdBench, "show", "read"), "[failed]", "not measured: no answer", "5 ms (5, 5), too few samples")
	contains(t, in.ok(cmdBench, "history", "read"), "failed: no answer, method 1")

	old, err := os.Open(runFile(t, 3, "r3", `"first": {"value": 9}`))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	body, _ := io.ReadAll(old)
	body = bytes.Replace(body, []byte(`"run_key"`), []byte(`"history": true, "run_key"`), 1)
	var out bytes.Buffer
	if err := benchSend(in.client, in.base, []string{"-"}, bytes.NewReader(body), &out); err != nil {
		t.Fatal(err)
	}
	contains(t, out.String(), "1 results, history\n")
	contains(t, in.ok(cmdBench, "history", "read"), "9 ms, history, method 1")
}

func TestBenchUsage(t *testing.T) {
	for _, c := range []struct {
		args []string
		say  string
	}{
		{nil, benchUsage}, {[]string{"show"}, benchUsage}, {[]string{"list", "x"}, benchUsage}, {[]string{"send"}, benchUsage},
		{[]string{"lose", "x"}, "unknown bench command: lose"}, {[]string{"show", "x", "--loud"}, benchUsage},
		{[]string{"edit", "x", "--limit=wide"}, "--limit: expected a number"}, {[]string{"edit", "x", "--active=perhaps"}, "--active: expected true or false"},
		{[]string{"baseline", "x", "--value=low"}, "--value"}, {[]string{"send", "/no/such/file"}, "/no/such/file"},
		{[]string{"send", "bench_test.go"}, "bench_test.go: "},
	} {
		if err := cmdBench(nil, "/p", c.args, nil); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("%v: %v, want %q", c.args, err, c.say)
		}
	}
}
