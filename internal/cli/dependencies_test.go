package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBlockAndUnblock(t *testing.T) {
	in := newInstance(t)
	create := func(title string) ticketState {
		var out ticketState
		if err := json.Unmarshal(in.post("/tickets", map[string]string{"title": title, "description": "d"}), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	blockedBy := func(id string) []string {
		data, err := in.client.Get(in.base + "/tickets/" + id)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			BlockedBy []string `json:"blocked_by"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		return out.BlockedBy
	}
	first, second := create("First"), create("Second")

	if err := cmdBlock(in.client, in.base, []string{first.DisplayID, second.DisplayID}); err != nil {
		t.Fatalf("block: %v", err)
	}
	if got := blockedBy(second.ID); len(got) != 1 || got[0] != first.ID {
		t.Fatalf("blocked_by = %v, want [%s]", got, first.ID)
	}

	// The server's refusal reaches the caller.
	if err := cmdBlock(in.client, in.base, []string{second.DisplayID, first.DisplayID}); err == nil || !strings.Contains(err.Error(), "cannot block") {
		t.Errorf("block the other way round: err = %v, want the cycle refused", err)
	}

	if err := cmdUnblock(in.client, in.base, []string{first.DisplayID, second.DisplayID}); err != nil {
		t.Fatalf("unblock: %v", err)
	}
	if got := blockedBy(second.ID); len(got) != 0 {
		t.Errorf("blocked_by = %v after unblock, want none", got)
	}
	if err := cmdUnblock(in.client, in.base, []string{first.DisplayID, "NOPE-1"}); err == nil {
		t.Error("unblock with an unknown ticket: want an error")
	}

	for name, cmd := range map[string]func(*Client, string, []string) error{"block": cmdBlock, "unblock": cmdUnblock} {
		if err := cmd(in.client, in.base, []string{first.DisplayID}); err == nil || !strings.Contains(err.Error(), "usage: hadron "+name) {
			t.Errorf("%s with one argument: err = %v, want usage", name, err)
		}
	}
}
