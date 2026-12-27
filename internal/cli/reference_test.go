package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// referenceCLI returns the bash block of "The same lane with the CLI" in the
// agent API reference, as the server serves it.
func (in *instance) referenceCLI() string {
	in.t.Helper()
	resp, err := http.Get(in.url + "/api/v1/agent-api")
	if err != nil {
		in.t.Fatalf("GET /api/v1/agent-api: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	_, section, found := strings.Cut(string(raw), "\n### The same lane with the CLI\n")
	_, block, fenced := strings.Cut(section, "```bash\n")
	block, _, closed := strings.Cut(block, "```")
	if !found || !fenced || !closed {
		in.t.Fatal(`the agent API reference has no "The same lane with the CLI" with a bash block`)
	}
	return block
}

// shellWords splits a command line the way a shell would, as far as the
// reference's examples go: quotes group, $NAME expands outside single
// quotes, and an unquoted pipe ends the command.
func shellWords(t *testing.T, line string, vars map[string]string) []string {
	t.Helper()
	expand := func(s string) string {
		return regexp.MustCompile(`\$([A-Z][A-Z0-9_]*)`).ReplaceAllStringFunc(s, func(name string) string {
			value, ok := vars[name[1:]]
			if !ok {
				t.Fatalf("%s is used before anything sets it: %s", name, line)
			}
			return value
		})
	}
	var words []string
	var word strings.Builder
	inWord := false
	for i := 0; i < len(line); {
		switch c := line[i]; {
		case c == '\'' || c == '"':
			end := strings.IndexByte(line[i+1:], c)
			if end < 0 {
				t.Fatalf("unclosed quote: %s", line)
			}
			quoted := line[i+1 : i+1+end]
			if c == '"' {
				quoted = expand(quoted)
			}
			word.WriteString(quoted)
			inWord = true
			i += end + 2
		case c == ' ' || c == '|':
			if inWord {
				words = append(words, expand(word.String()))
				word.Reset()
				inWord = false
			}
			if c == '|' {
				return words
			}
			i++
		default:
			word.WriteByte(c)
			inWord = true
			i++
		}
	}
	if inWord {
		words = append(words, expand(word.String()))
	}
	return words
}

var (
	uuidPattern      = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	timestampPattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z`)
	durationPattern  = regexp.MustCompile(`\) after \S+:`)
	spacesPattern    = regexp.MustCompile(` {2,}`)
	assignPattern    = regexp.MustCompile(`^([A-Z][A-Z0-9_]*)=\$\((hadron .*)\)$`)
)

// shape is a line of output with what differs from one run to the next taken
// out: run ids, times, how long a run took, and the padding of columns, which
// follows the length of the project's code.
func shape(s string) string {
	s = uuidPattern.ReplaceAllString(s, "<run>")
	s = timestampPattern.ReplaceAllString(s, "<time>")
	s = durationPattern.ReplaceAllString(s, ") after <duration>:")
	return strings.TrimSpace(spacesPattern.ReplaceAllString(s, " "))
}

// TestReferenceCLIWalkthroughRuns runs every command of "The same lane with
// the CLI" in the agent API reference, in order, against the real router,
// and compares what each prints with the comment the reference shows under
// it. So the commands, their flags and their output in the reference are the
// CLI's.
func TestReferenceCLIWalkthroughRuns(t *testing.T) {
	in := newInstance(t)
	var project struct {
		Code string `json:"code"`
	}
	in.get("", &project)
	here := func(s string) string { return strings.ReplaceAll(s, "CAT-", project.Code+"-") }
	asWritten := func(s string) string { return strings.ReplaceAll(s, project.Code+"-", "CAT-") }

	// The walkthrough's tickets are CAT-7, CAT-8 and CAT-9. The first two are
	// built and closed by sub-agents, which the CLI block leaves to the work
	// loop.
	titles := map[int]string{7: "Rate-limit the login endpoint", 8: "Rate-limit the password reset", 9: "Expire idle sessions"}
	for i := 1; i <= 9; i++ {
		title := titles[i]
		if title == "" {
			title = fmt.Sprintf("Earlier ticket %d", i)
		}
		in.post("/tickets", map[string]any{"title": title, "description": "A ticket of the lane walkthrough", "status": "ready"})
	}
	for _, id := range []string{here("CAT-7"), here("CAT-8")} {
		in.post("/tickets/"+id+"/claim", map[string]string{"agent_id": "impl", "agent_provider": "claude-code"})
	}
	in.post("/tickets/bulk/close", map[string]any{
		"tickets": []string{here("CAT-7"), here("CAT-8")}, "summary": "Merged",
		"pr_url": "https://github.com/example/app/pull/41", "commit_sha": "abc1234",
	})

	// The walkthrough's owner set the project's default agent cap to 2.
	if _, err := testPool.Exec(context.Background(),
		`UPDATE projects SET settings = '{"default_agent_cap": 2}' WHERE slug = $1`, in.slug); err != nil {
		t.Fatalf("set the default agent cap: %v", err)
	}

	commands := map[string]command{
		"lane": cmdLane, "wave": cmdWave, "run": cmdRun, "event": cmdEvent, "deploy": cmdDeploy, "hb": cmdHeartbeat, "decision": cmdDecision,
	}
	vars := map[string]string{}
	lines := strings.Split(in.referenceCLI(), "\n")
	ran := map[string]bool{}
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		assign := ""
		if m := assignPattern.FindStringSubmatch(line); m != nil {
			assign, line = m[1], m[2]
		}
		if !strings.HasPrefix(line, "hadron ") {
			continue
		}
		// The comment lines under a command are what it prints.
		var shown []string
		for i+1 < len(lines) && strings.HasPrefix(lines[i+1], "# ") {
			i++
			shown = append(shown, shape(strings.TrimPrefix(lines[i], "# ")))
		}

		words := shellWords(t, here(line), vars)[1:]
		cmd := commands[words[0]]
		if cmd == nil {
			t.Fatalf("the walkthrough uses hadron %s, which this test cannot run: %s", words[0], line)
		}
		args := words[1:]
		if words[0] == "hb" {
			ran["hb"] = true
		} else {
			ran[words[0]+" "+args[0]] = true
		}
		var out bytes.Buffer
		if err := cmd(in.client, in.base, args, &out); err != nil {
			t.Fatalf("%s\nfailed: %v", line, err)
		}
		printed := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
		if assign != "" {
			// | awk 'NR==1 {print $2}'
			fields := strings.Fields(printed[0])
			if len(fields) < 2 || !uuidPattern.MatchString(fields[1]) {
				t.Fatalf("%s\nprinted %q, whose second word is not a run id", line, printed[0])
			}
			vars[assign] = fields[1]
		}
		var got []string
		for _, p := range printed {
			got = append(got, shape(asWritten(p)))
		}
		if strings.Join(got, "\n") != strings.Join(shown, "\n") {
			t.Errorf("%s\nprints:\n%s\nand the reference shows:\n%s", line, strings.Join(got, "\n"), strings.Join(shown, "\n"))
		}
	}

	for _, want := range []string{
		"lane new", "lane start", "lane next", "lane log", "lane close", "lane show",
		"wave plan", "wave set", "wave start", "wave merged", "wave close", "wave cancel",
		"run start", "run update", "run end", "event " + here("CAT-7"), "hb",
		"deploy start", "deploy finish",
		"decision ask", "decision answer", "decision ls",
	} {
		if !ran[want] {
			t.Errorf("the walkthrough never runs hadron %s", asWritten(want))
		}
	}
}

func TestShellWords(t *testing.T) {
	vars := map[string]string{"RUN": "r-1"}
	got := shellWords(t, `hadron run end $RUN succeeded --outcome="Merged; it's done" --note='a | b' | awk 'NR==1 {print $2}'`, vars)
	want := []string{"hadron", "run", "end", "r-1", "succeeded", "--outcome=Merged; it's done", "--note=a | b"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("words = %q, want %q", got, want)
	}
}
