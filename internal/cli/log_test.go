package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseLogArgs(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		kind    string
		message string
	}{
		{"message only", []string{"HDN-1", "it", "works"}, "", "it works"},
		{"kind before the message", []string{"HDN-1", "--kind=warning", "CI is slow"}, "warning", "CI is slow"},
		{"kind after the message", []string{"HDN-1", "retried twice", "--kind=flake"}, "flake", "retried twice"},
		{"kind as two words", []string{"HDN-1", "--kind", "decision", "use pgx"}, "decision", "use pgx"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ticket, body, err := parseLogArgs(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if ticket != "HDN-1" || body["message"] != tc.message || body["event_type"] != "progress" {
				t.Errorf("ticket = %s, body = %v", ticket, body)
			}
			if kind, sent := body["kind"]; kind != tc.kind || sent != (tc.kind != "") {
				t.Errorf("kind = %q (sent %v), want %q", kind, sent, tc.kind)
			}
		})
	}

	for _, args := range [][]string{nil, {"HDN-1"}, {"HDN-1", "--kind=warning"}} {
		if _, _, err := parseLogArgs(args); err == nil || !strings.Contains(err.Error(), "usage: hadron log") {
			t.Errorf("%v: err = %v, want the usage", args, err)
		}
	}
}

// hadron log writes the kind it is given, writes info when given none, and
// passes on the API's refusal of a kind that does not exist.
func TestLogCommandKinds(t *testing.T) {
	in := newInstance(t)
	ticket := in.newTicket("in_progress")

	if err := cmdLog(in.client, in.base, []string{ticket.DisplayID, "--kind=queue_drop", "dropped: conflict"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdLog(in.client, in.base, []string{ticket.DisplayID, "plain note"}); err != nil {
		t.Fatal(err)
	}

	data, err := in.client.Get(in.base + "/tickets/" + ticket.ID + "/log?kind=queue_drop")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []struct {
			Kind    string `json:"kind"`
			Message string `json:"message"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		t.Fatalf("decode log: %v; %s", err, data)
	}
	if len(page.Items) != 1 || page.Items[0].Kind != "queue_drop" || page.Items[0].Message != "dropped: conflict" {
		t.Errorf("queue_drop entries = %+v", page.Items)
	}

	err = cmdLog(in.client, in.base, []string{ticket.DisplayID, "--kind=urgent", "x"})
	if err == nil || !strings.Contains(err.Error(), "info, warning, decision, queue_drop, flake") {
		t.Errorf("err = %v, want the API's list of valid kinds", err)
	}
	if err := cmdLog(in.client, in.base, []string{ticket.DisplayID}); err == nil {
		t.Error("a log with no message was accepted")
	}
}
