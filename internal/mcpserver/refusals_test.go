package mcpserver

import "testing"

func TestToolWords(t *testing.T) {
	const id = "0f8fad5b-d9cb-469f-a165-70867728950e"
	for in, want := range map[string]string{
		"start the lane first with POST /lanes/HDN-L1/transition":                                                "start the lane first with hadron_lane",
		"out of it with PUT /waves/HDN-L1-W2/tickets and a reason":                                               "out of it with hadron_lane and a reason",
		"finish it first with POST /deploys/HDN-L1-W1/finish":                                                    "finish it first with hadron_wave",
		"(PATCH /gate-items/{id}) before submitting":                                                             "(hadron_gate) before submitting",
		"Take it back with POST /gates/HDN-L1-G1/withdraw, or start":                                             "Take it back with hadron_gate, or start",
		"POST /waves/{id}/transition, or POST /waves/{id}/deploys":                                               "hadron_wave",
		"POST /gates/{id}/withdraw, or POST /lanes/{id}/transition":                                              "hadron_gate, or hadron_lane",
		"its merged event (POST /tickets/{id}/events)":                                                           "its merged event (hadron_report)",
		`start the lane first with POST /lanes/HDN-L1/transition {"status":"active"} (hadron lane start HDN-L1)`: "start the lane first with hadron_lane, status active",
		"Lift it with PATCH /lanes/{id}":                                                                         "Lift it with PATCH /lanes/{id}",
		"use POST /tickets/{id}/transition instead":                                                              "use hadron_update instead",
		"send PATCH /tickets/HDN-1 or POST /tickets/bulk/close":                                                  "send hadron_update or hadron_update",
		"with POST /tickets/{id}/links":                                                                          "with hadron_update",
		"with POST /tickets.":                                                                                    "with hadron_file.",
		"POST /tickets/{id}/claim":                                                                               "hadron_take",
		"POST /tickets/{id}/complete":                                                                            "hadron_complete",
		"POST /tickets/{id}/cost":                                                                                "hadron_report",
		"POST /tickets/{id}/reopen":                                                                              "POST /tickets/{id}/reopen",
		"GET /tickets/{id}":                                                                                      "GET /tickets/{id}",
		"with POST /specs":                                                                                       "with hadron_spec",
		"PATCH /specs/{id}":                                                                                      "hadron_spec",
		`POST /specs/HDN-S3/transition {"status":"review"}`:                                                      "hadron_spec, status review",
		"GET /specs/{id}":                                                                                        "GET /specs/{id}",
		"DELETE /specs/{id}":                                                                                     "DELETE /specs/{id}",
		"links[1].ticket_id: no ticket HDN-9":                                                                    "related[1]: no task HDN-9",
		"GET /elsewhere/{id}":                                                                                    "GET /elsewhere/{id}",
		"closed; only POST /tickets/{id}/reopen with an owner key opens it again":                                "closed; only the owner opens it again; ask with hadron_decision",
		`no ticket HDN-9; the ticket "Ticket page" is another; ticket_id`:                                        `no task HDN-9; the task "Ticket page" is another; ticket_id`,
		"deploy " + id + " of wave HDN-L1-W1 is running":                                                         "deploy of wave HDN-L1-W1 is running",
		`1. "Look at it" (check, id ` + id + `)`:                                                                 `1. "Look at it" (check)`,
	} {
		if got := toolWords(in); got != want {
			t.Errorf("%q\nbecame %q\nwant   %q", in, got, want)
		}
	}
}
