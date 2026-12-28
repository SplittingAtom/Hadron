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
		"GET /elsewhere/{id}":                                                                                    "GET /elsewhere/{id}",
		"closed; only POST /tickets/{id}/reopen with an owner key opens it again":                                "closed; only the owner opens it again",
		"deploy " + id + " of wave HDN-L1-W1 is running":                                                         "deploy of wave HDN-L1-W1 is running",
		`1. "Look at it" (check, id ` + id + `)`:                                                                 `1. "Look at it" (check)`,
	} {
		if got := toolWords(in); got != want {
			t.Errorf("%q\nbecame %q\nwant   %q", in, got, want)
		}
	}
}
