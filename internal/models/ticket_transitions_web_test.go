package models

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// webTransitionsFile is the table the web UI's ticket page takes its status
// buttons from (web/src/lib/ticket-status.ts imports it). It is not written by
// hand: it is ValidTicketTransitions, and the test below fails when the two
// differ.
const webTransitionsFile = "web/src/lib/ticket-transitions.json"

// updateWebEnv, set to 1, makes the tests that hold a file of the web UI to
// the server write that file instead of failing.
const updateWebEnv = "HADRON_UPDATE_WEB"

// webTransitions is ValidTicketTransitions as the web UI reads it: every
// status in the order of TicketStatuses, a closed one with an empty list, and
// each list in the server's order.
func webTransitions() []byte {
	var out bytes.Buffer
	out.WriteString("{\n")
	for i, from := range TicketStatuses {
		targets := ValidTicketTransitions[from]
		if targets == nil {
			targets = []TicketStatus{}
		}
		list, _ := json.Marshal(targets)
		name, _ := json.Marshal(from)
		out.WriteString("  ")
		out.Write(name)
		out.WriteString(": ")
		out.Write(bytes.ReplaceAll(list, []byte(","), []byte(", ")))
		if i < len(TicketStatuses)-1 {
			out.WriteString(",")
		}
		out.WriteString("\n")
	}
	out.WriteString("}\n")
	return out.Bytes()
}

// TestWebTransitionsAreTheServers holds the web UI's transition table to
// ValidTicketTransitions, both ways: a move the server allows and the file
// lacks fails it, and so does a move the file offers and the server refuses.
func TestWebTransitionsAreTheServers(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(thisFile), "..", "..", webTransitionsFile)
	want := webTransitions()

	if os.Getenv(updateWebEnv) == "1" {
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; write it with %s=1 go test ./internal/models", err, updateWebEnv)
	}
	var file map[TicketStatus][]TicketStatus
	if err := json.Unmarshal(got, &file); err != nil {
		t.Fatalf("%s: %v", webTransitionsFile, err)
	}
	for _, from := range TicketStatuses {
		offered, known := file[from]
		if !known {
			t.Errorf("%s has no entry for %s", webTransitionsFile, from)
		}
		for _, to := range ValidTicketTransitions[from] {
			if !containsStatus(offered, to) {
				t.Errorf("the server allows %s to %s and %s does not offer it", from, to, webTransitionsFile)
			}
		}
		for _, to := range offered {
			if !containsStatus(ValidTicketTransitions[from], to) {
				t.Errorf("%s offers %s to %s, which the server refuses", webTransitionsFile, from, to)
			}
		}
	}
	for from := range file {
		if !containsStatus(TicketStatuses, from) {
			t.Errorf("%s has an entry for %s, which is not a ticket status", webTransitionsFile, from)
		}
	}
	// The order of a list is the order of the buttons, so the file is held to
	// the server's order too.
	if !t.Failed() && !bytes.Equal(got, want) {
		t.Errorf("%s holds the server's transitions in another order or layout", webTransitionsFile)
	}
	if t.Failed() {
		t.Logf("%s is generated from ValidTicketTransitions: %s=1 go test ./internal/models writes it", webTransitionsFile, updateWebEnv)
	}
}

func containsStatus(list []TicketStatus, s TicketStatus) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Every status has to be in TicketStatuses for the file to cover it.
func TestEveryTransitionIsBetweenKnownStatuses(t *testing.T) {
	for from, targets := range ValidTicketTransitions {
		if !containsStatus(TicketStatuses, from) {
			t.Errorf("%s has transitions and is not in TicketStatuses", from)
		}
		for _, to := range targets {
			if !containsStatus(TicketStatuses, to) {
				t.Errorf("%s moves to %s, which is not in TicketStatuses", from, to)
			}
		}
	}
}
