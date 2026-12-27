package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestReopen(t *testing.T) {
	in := newInstance(t)
	var created ticketState
	if err := json.Unmarshal(in.post("/tickets", map[string]string{"title": "Dropped", "description": "d"}), &created); err != nil {
		t.Fatal(err)
	}
	in.post("/tickets/"+created.ID+"/transition", map[string]string{"status": "cancelled", "reason": "not needed"})
	status := func() string {
		data, err := in.client.Get(in.base + "/tickets/" + created.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out ticketState
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		return out.Status
	}

	for _, args := range [][]string{{}, {created.DisplayID}, {created.DisplayID, "--reason="}} {
		if err := cmdReopen(in.client, in.base, args); err == nil || !strings.Contains(err.Error(), "usage: hadron reopen") {
			t.Errorf("reopen %v: err = %v, want usage", args, err)
		}
	}

	// The project's first key is an agent key: the server refuses it.
	err := cmdReopen(in.client, in.base, []string{created.DisplayID, "--reason=wanted after all"})
	if err == nil || !strings.Contains(err.Error(), "OWNER_KEY_REQUIRED") {
		t.Fatalf("reopen with an agent key: err = %v, want OWNER_KEY_REQUIRED", err)
	}
	if got := status(); got != "cancelled" {
		t.Fatalf("status = %s after the refused reopen, want cancelled", got)
	}

	// The same key as an owner key.
	if _, err := testPool.Exec(context.Background(),
		`UPDATE project_api_keys SET role = 'owner' WHERE project_id = (SELECT id FROM projects WHERE slug = $1)`, in.slug); err != nil {
		t.Fatalf("make the key an owner key: %v", err)
	}
	if err := cmdReopen(in.client, in.base, []string{created.DisplayID, "--reason=wanted after all"}); err != nil {
		t.Fatalf("reopen with an owner key: %v", err)
	}
	if got := status(); got != "ready" {
		t.Errorf("status = %s after the reopen, want ready", got)
	}
}
