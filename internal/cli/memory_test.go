package cli

import (
	"io"
	"strings"
	"testing"
)

// Without coordinator's notes the three commands print what they always did.
func TestMemoriesWithoutNotes(t *testing.T) {
	in := newInstance(t)
	want(t, in.ok(cmdMemories), "No project memories stored.\n")
	want(t, in.ok(cmdRemember, "Deploys go", "through Helm; use", "--wait and a=b"), "Remembered. It will appear in future ignite briefings.\n")
	var stored []memoryView
	in.get("/memories", &stored)
	if len(stored) != 1 || stored[0].Body != "Deploys go through Helm; use --wait and a=b" || !strings.HasPrefix(stored[0].Author, "claude-code-") {
		t.Fatalf("stored %+v", stored)
	}
	id := stored[0].ID
	want(t, in.ok(cmdMemories), "Project memories (1, newest first):\n  "+id+" — "+stored[0].Author+"\n    "+stored[0].Body+"\n")
	contains(t, in.refused(cmdMemory, "show", id), "NOTES_OFF")
	contains(t, in.refused(cmdRemember, "b", "--type=plan"), "type: unknown field")

	want(t, in.ok(cmdForget, id), "Forgotten.\n")
	want(t, in.ok(cmdMemories), "No project memories stored.\n")
	contains(t, in.ok(cmdMemories, "--status=removed"), id)
	contains(t, in.refused(cmdMemory, "restore", id), "--coordinator")
	want(t, in.ok(cmdMemory, "restore", id, "--coordinator"), "memory "+id+" restored: "+stored[0].Body+"\n")
}

func TestMemoryCommands(t *testing.T) {
	in := newInstance(t)
	want(t, in.ok(cmdSettings, "set", "coordinator-notes", "on"), "project "+in.slug+": coordinator's notes on\n")
	contains(t, in.ok(cmdRemember, "Lanes this week", "--title=The plan", "--type=plan", "--review-on=2001-02-03"), "Remembered as ", "-N1 (unreviewed).")
	var stored []memoryView
	in.get("/memories", &stored)
	ref, author := stored[0].DisplayID, stored[0].Author

	// Its own suggestion needs no claim, accepting does.
	want(t, in.ok(cmdMemory, "edit", ref, "--version=1", "--body=Lanes next week"), ref+" [unreviewed, may be out of date] plan: The plan — "+author+" (version 2)\n")
	contains(t, in.refused(cmdMemory, "edit", ref, "--version=1", "--title=Lost"), "NOTE_CHANGED")
	contains(t, in.refused(cmdMemory, "accept", ref), "COORDINATOR_REQUIRED", "--coordinator")
	contains(t, in.ok(cmdMemory, "accept", ref, "--coordinator"), "[accepted, may be out of date]")
	contains(t, in.ok(cmdMemory, "pin", ref, "--coordinator", "--version=3"), "[accepted, pinned, may be out of date]")
	contains(t, in.ok(cmdMemories, "--status=accepted", "--out-of-date"), ref+" [accepted, pinned, may be out of date] plan: The plan", "\n    Lanes next week\n")
	contains(t, in.ok(cmdMemory, "show", ref), "version 4, created ", "review on 2001-02-03", "\n\nLanes next week\n")
	contains(t, in.ok(cmdMemory, "unpin", ref, "--coordinator"), "(version 5)")
	want(t, in.ok(cmdMemory, "counts"), "0 unreviewed, 1 accepted (0 pinned), 1 may be out of date, 0 removed\n")
	want(t, in.ok(cmdForget, ref, "--reason=wrong"), "Forgotten.\n")
	contains(t, in.ok(cmdMemory, "history", ref), "6  removed by ", "reason wrong", "3  accepted by "+author+" as coordinator", "1  created by ")

	contains(t, in.refused(cmdMemory, "erase", ref), "OWNER_KEY_REQUIRED")
	in.asOwner()
	want(t, in.ok(cmdMemory, "erase", ref), "Erased, with its history.\n")
	contains(t, in.refused(cmdMemory, "show", ref), "NOT_FOUND")
	contains(t, in.refused(cmdMemory, "history", ref), "NOT_FOUND")
}

func TestMemoryUsage(t *testing.T) {
	for _, c := range []struct {
		cmd  func(*Client, string, []string, io.Writer) error
		args []string
		say  string
	}{
		{cmdMemory, nil, memoryUsage}, {cmdMemory, []string{"show"}, memoryUsage}, {cmdMemory, []string{"lose", "x"}, "unknown memory command: lose"},
		{cmdMemory, []string{"show", "x", "--loud"}, memoryUsage}, {cmdMemory, []string{"edit", "x", "--version=two"}, "version"},
		{cmdRemember, nil, rememberUsage}, {cmdRemember, []string{"--type=plan"}, rememberUsage},
		{cmdForget, nil, forgetUsage}, {cmdForget, []string{"x", "--why=y"}, forgetUsage}, {cmdMemories, []string{"--all"}, memoriesUsage},
	} {
		if err := c.cmd(nil, "/p", c.args, nil); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("%v: %v, want %q", c.args, err, c.say)
		}
	}
}
