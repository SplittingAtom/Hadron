package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	rememberUsage = `usage: hadron remember "insight worth carrying between sessions" [--title=T] [--type=fact|definition|convention|howto|warning|plan] [--review-on=YYYY-MM-DD]`
	memoriesUsage = `usage: hadron memories [--status=unreviewed|accepted|removed] [--out-of-date] [--page=N]`
	forgetUsage   = `usage: hadron forget <memory> [--reason=wrong|out_of_date|duplicate|other]`
	memoryUsage   = `usage: hadron memory <command>
  show <note>                      A note with its text
  history <note>                   Every version of it, and who made each
  counts                           How many notes there are of each kind
  edit <note> --version=N [--title=T] [--body="text"] [--type=T] [--review-on=YYYY-MM-DD] [--coordinator]
                                   N is the version you read. Without --coordinator only your own
                                   note, while it is unreviewed
  accept|pin|unpin <note> --coordinator
  restore <memory> --coordinator   Bring a deleted memory back
  erase <memory>                   Delete it and its history for good. Needs an owner key
A note is its reference (CODE-Nn) or its UUID. All but restore and erase need the project's
setting coordinator-notes. --coordinator says that you coordinate the project's agents.`
)

// memoryView is the part of a memory the CLI prints. What follows CreatedAt is
// there in a project with coordinator's notes.
type memoryView struct {
	ID        string    `json:"id"`
	Body      string    `json:"body"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
	DisplayID string    `json:"display_id"`
	Title     string    `json:"title"`
	Type      string    `json:"type"`
	Status    string    `json:"status"`
	Pinned    bool      `json:"pinned"`
	ReviewOn  string    `json:"review_on"`
	OutOfDate bool      `json:"out_of_date"`
	Version   int       `json:"version"`
}

// line is a note on one line: HDN-N12 [accepted, pinned] convention: Title - author
func (m *memoryView) line() string {
	state := m.Status
	if m.Pinned {
		state += ", pinned"
	}
	if m.OutOfDate {
		state += ", may be out of date"
	}
	line := fmt.Sprintf("%s [%s] %s: %s", m.DisplayID, state, m.Type, oneLine(m.Title))
	if m.Author != "" {
		line += " — " + m.Author
	}
	return line
}

// agentName is the name the CLI gives the agent that uses it.
func agentName() string {
	hostname, _ := os.Hostname()
	return "claude-code-" + hostname
}

// cmdRemember stores a memory. Every argument is a word of it, but for the
// flags it has, which are written --name=value: a text may hold a dash.
func cmdRemember(c *Client, base string, args []string, out io.Writer) error {
	body := map[string]any{"author": agentName()}
	var words []string
	for _, arg := range args {
		name, value, isFlag := strings.Cut(arg, "=")
		field := map[string]string{"--title": "title", "--type": "type", "--review-on": "review_on"}[name]
		if isFlag && field != "" {
			body[field] = value
			continue
		}
		words = append(words, arg)
	}
	if len(words) == 0 {
		return errors.New(rememberUsage)
	}
	body["body"] = strings.Join(words, " ")
	data, err := c.Post(base+"/memories", body)
	if err != nil {
		return err
	}
	m, err := decodeAs[memoryView](data, "the memory")
	if err != nil {
		return err
	}
	if m.DisplayID != "" {
		fmt.Fprintf(out, "Remembered as %s (%s).\n", m.DisplayID, m.Status)
		return nil
	}
	fmt.Fprintln(out, "Remembered. It will appear in future ignite briefings.")
	return nil
}

func cmdMemories(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"status", "page"}, []string{"out-of-date"})
	if err != nil {
		return fmt.Errorf("%w\n%s", err, memoriesUsage)
	}
	if a.bools["out-of-date"] {
		a.values["out-of-date"] = []string{"true"}
	}
	data, err := c.Get(base + "/memories" + a.query("status", "status", "page", "page", "out-of-date", "out_of_date"))
	if err != nil {
		return err
	}
	memories, err := decodeAs[[]memoryView](data, "the memories")
	if err != nil {
		return err
	}
	if len(*memories) == 0 {
		fmt.Fprintln(out, "No project memories stored.")
		return nil
	}
	fmt.Fprintf(out, "Project memories (%d, newest first):\n", len(*memories))
	for _, m := range *memories {
		if m.DisplayID != "" {
			fmt.Fprintf(out, "  %s\n    %s\n", m.line(), m.Body)
			continue
		}
		author := ""
		if m.Author != "" {
			author = " — " + m.Author
		}
		fmt.Fprintf(out, "  %s%s\n    %s\n", m.ID, author, m.Body)
	}
	return nil
}

func cmdForget(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"reason"}, nil)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, forgetUsage)
	}
	if len(a.pos) < 1 {
		return errors.New(forgetUsage)
	}
	if err := c.Delete(base + "/memories/" + seg(a.pos[0]) + a.query("reason", "reason")); err != nil {
		return err
	}
	fmt.Fprintln(out, "Forgotten.")
	return nil
}

// cmdMemory is the commands on one note.
func cmdMemory(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(memoryUsage)
	}
	sub := args[0]
	a, err := parseArgs(args[1:], []string{"version", "title", "body", "type", "review-on"}, []string{"coordinator"})
	if err != nil {
		return fmt.Errorf("%w\n%s", err, memoryUsage)
	}
	path := ""
	if sub != "counts" {
		if len(a.pos) != 1 {
			return errors.New(memoryUsage)
		}
		path = base + "/memories/" + seg(a.pos[0])
	}
	body := map[string]any{"agent_id": agentName()}
	if a.bools["coordinator"] {
		body["as_coordinator"] = true
	}
	if err := a.setInt(body, "version", "version"); err != nil {
		return err
	}

	switch sub {
	case "show":
		return memoryShow(c, path, out)
	case "history":
		return memoryHistory(c, path, out)
	case "counts":
		return memoryCounts(c, base, out)
	case "edit":
		a.setString(body, "title", "title")
		a.setString(body, "body", "body")
		a.setString(body, "type", "type")
		a.setString(body, "review-on", "review_on")
		return memoryChange(c, http.MethodPatch, path, body, out)
	case "accept", "pin", "unpin", "restore":
		return memoryChange(c, http.MethodPost, path+"/"+sub, body, out)
	case "erase":
		if _, err := c.Post(path+"/erase", nil); err != nil {
			return err
		}
		fmt.Fprintln(out, "Erased, with its history.")
		return nil
	default:
		return fmt.Errorf("unknown memory command: %s\n%s", sub, memoryUsage)
	}
}

// memoryChange sends a change and prints the note as it now is.
func memoryChange(c *Client, method, path string, body map[string]any, out io.Writer) error {
	data, err := c.do(method, path, body)
	if err != nil {
		return err
	}
	m, err := decodeAs[memoryView](data, "the memory")
	if err != nil {
		return err
	}
	if m.DisplayID == "" { // restored in a project without notes
		fmt.Fprintf(out, "memory %s restored: %s\n", m.ID, oneLine(m.Body))
		return nil
	}
	fmt.Fprintf(out, "%s (version %d)\n", m.line(), m.Version)
	return nil
}

func memoryShow(c *Client, path string, out io.Writer) error {
	data, err := c.Get(path)
	if err != nil {
		return err
	}
	m, err := decodeAs[memoryView](data, "the memory")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s\nversion %d, created %s", m.line(), m.Version, clock(m.CreatedAt))
	if m.ReviewOn != "" {
		fmt.Fprintf(out, ", review on %s", m.ReviewOn)
	}
	fmt.Fprintf(out, "\n\n%s\n", m.Body)
	return nil
}

func memoryHistory(c *Client, path string, out io.Writer) error {
	data, err := c.Get(path + "/history")
	if err != nil {
		return err
	}
	versions, err := decodeAs[[]struct {
		Version       int       `json:"version"`
		Change        string    `json:"change"`
		ChangedBy     string    `json:"changed_by"`
		ChangedAt     time.Time `json:"changed_at"`
		AsCoordinator bool      `json:"as_coordinator"`
		Status        string    `json:"status"`
		Title         string    `json:"title"`
		Body          string    `json:"body"`
		RemovalReason string    `json:"removal_reason"`
	}](data, "the history")
	if err != nil {
		return err
	}
	for _, v := range *versions {
		by := orDash(v.ChangedBy)
		if v.AsCoordinator {
			by += " as coordinator"
		}
		if v.RemovalReason != "" {
			by += ", reason " + v.RemovalReason
		}
		fmt.Fprintf(out, "%d  %s by %s, %s [%s] %s\n    %s\n", v.Version, v.Change, by, clock(v.ChangedAt), v.Status, oneLine(v.Title), v.Body)
	}
	return nil
}

func memoryCounts(c *Client, base string, out io.Writer) error {
	data, err := c.Get(base + "/memories/counts")
	if err != nil {
		return err
	}
	n, err := decodeAs[struct {
		Unreviewed int `json:"unreviewed"`
		Accepted   int `json:"accepted"`
		Removed    int `json:"removed"`
		Pinned     int `json:"pinned"`
		OutOfDate  int `json:"out_of_date"`
	}](data, "the counts")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%d unreviewed, %d accepted (%d pinned), %d may be out of date, %d removed\n",
		n.Unreviewed, n.Accepted, n.Pinned, n.OutOfDate, n.Removed)
	return nil
}
