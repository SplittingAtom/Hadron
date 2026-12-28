package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLaneAndWaveEnums(t *testing.T) {
	for name, tc := range map[string]struct {
		enum Enum
		want int
		has  string
	}{
		"lane status":   {LaneStatus(""), 5, "at_gate"},
		"wave status":   {WaveStatus(""), 6, "deployed"},
		"lane log kind": {LaneLogKind(""), 6, "cap_exceeded"},
		"run role":      {RunRole(""), 4, "reviewer"},
		"run status":    {RunStatus(""), 4, "abandoned"},
		"event type":    {EventType(""), 9, "merge_dropped"},
		"event source":  {EventSource(""), 2, "github_sync"},
	} {
		if tc.enum.EnumName() != name {
			t.Errorf("%s: EnumName = %q", name, tc.enum.EnumName())
		}
		if got := tc.enum.EnumValues(); len(got) != tc.want || !ValidEnum(tc.enum, tc.has) {
			t.Errorf("%s: values = %v, want %d of them with %q", name, got, tc.want, tc.has)
		}
	}
}

// Every status is either closed, with no way out, or open, with at least one;
// and a transition only names statuses that are listed.
func TestLaneAndWaveTransitions(t *testing.T) {
	laneListed := map[LaneStatus]bool{}
	for _, s := range LaneStatuses {
		laneListed[s] = true
		if _, moves := ValidLaneTransitions[s]; moves == s.IsClosed() {
			t.Errorf("lane status %q: closed = %v, has transitions = %v", s, s.IsClosed(), moves)
		}
	}
	for from, to := range ValidLaneTransitions {
		for _, s := range append([]LaneStatus{from}, to...) {
			if !laneListed[s] {
				t.Errorf("lane status %q is used by a transition and is not in LaneStatuses", s)
			}
		}
	}
	waveListed := map[WaveStatus]bool{}
	for _, s := range WaveStatuses {
		waveListed[s] = true
		if _, moves := ValidWaveTransitions[s]; moves == s.IsClosed() {
			t.Errorf("wave status %q: closed = %v, has transitions = %v", s, s.IsClosed(), moves)
		}
	}
	for from, to := range ValidWaveTransitions {
		for _, s := range append([]WaveStatus{from}, to...) {
			if !waveListed[s] {
				t.Errorf("wave status %q is used by a transition and is not in WaveStatuses", s)
			}
		}
	}

	// The paths the spec draws.
	lanePath := []LaneStatus{LaneStatusPlanned, LaneStatusActive, LaneStatusAtGate, LaneStatusClosed}
	for i := 0; i < len(lanePath)-1; i++ {
		if !contains(ValidLaneTransitions[lanePath[i]], lanePath[i+1]) {
			t.Errorf("a lane cannot go from %s to %s", lanePath[i], lanePath[i+1])
		}
	}
	wavePath := []WaveStatus{WaveStatusPlanned, WaveStatusActive, WaveStatusMerged, WaveStatusDeployed, WaveStatusClosed}
	for i := 0; i < len(wavePath)-1; i++ {
		if !contains(ValidWaveTransitions[wavePath[i]], wavePath[i+1]) {
			t.Errorf("a wave cannot go from %s to %s", wavePath[i], wavePath[i+1])
		}
	}
	// A rejected gate returns its lane to active.
	if !contains(ValidLaneTransitions[LaneStatusAtGate], LaneStatusActive) {
		t.Error("a lane at its gate cannot return to active")
	}

	if RunStatusRunning.IsEnded() || !RunStatusSucceeded.IsEnded() || !RunStatusFailed.IsEnded() || !RunStatusAbandoned.IsEnded() {
		t.Error("running is the only run status that is not ended")
	}
}

func contains[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func TestLaneAndWaveDisplayIDs(t *testing.T) {
	if got := LaneDisplayID("HDN", 3); got != "HDN-L3" {
		t.Errorf("LaneDisplayID = %q", got)
	}
	if got := WaveDisplayID("HDN", 3, 12); got != "HDN-L3-W12" {
		t.Errorf("WaveDisplayID = %q", got)
	}

	if code, n, ok := ParseLaneDisplayID("HDN-L3"); !ok || code != "HDN" || n != 3 {
		t.Errorf("ParseLaneDisplayID(HDN-L3) = %q, %d, %v", code, n, ok)
	}
	if code, n, ok := ParseLaneDisplayID("K8S2-L140"); !ok || code != "K8S2" || n != 140 {
		t.Errorf("ParseLaneDisplayID(K8S2-L140) = %q, %d, %v", code, n, ok)
	}
	if code, lane, seq, ok := ParseWaveDisplayID("HDN-L3-W12"); !ok || code != "HDN" || lane != 3 || seq != 12 {
		t.Errorf("ParseWaveDisplayID(HDN-L3-W12) = %q, %d, %d, %v", code, lane, seq, ok)
	}
	// A ticket id, a wave id, a lower-case id, a zero and a UUID are not lane ids.
	for _, s := range []string{"", "HDN-3", "HDN-L3-W1", "hdn-L3", "HDN-L0", "HDN-L03", "HDN-L", "HDN-L3 ", "HDN-L12345678901",
		"7f0c1a52-3f0e-4a57-9d55-0e0c6d0f3a11"} {
		if _, _, ok := ParseLaneDisplayID(s); ok {
			t.Errorf("ParseLaneDisplayID(%q) accepted it", s)
		}
	}
	for _, s := range []string{"", "HDN-L3", "HDN-3", "HDN-L3-W0", "HDN-L0-W1", "HDN-L3-W", "HDN-L3-W1-X", "hdn-L3-W1"} {
		if _, _, _, ok := ParseWaveDisplayID(s); ok {
			t.Errorf("ParseWaveDisplayID(%q) accepted it", s)
		}
	}
}

func TestTicketEventDedupeKey(t *testing.T) {
	for _, tc := range []struct {
		name  string
		typ   EventType
		data  map[string]any
		round int
		want  string
	}{
		{"pr_opened by pull request", EventTypePROpened, map[string]any{"pr_number": float64(41)}, 0, "pr:41"},
		{"merge_queued by pull request", EventTypeMergeQueued, map[string]any{"pr_number": 41}, 0, "pr:41"},
		{"merged by pull request", EventTypeMerged, map[string]any{"pr_number": int64(41), "commit_sha": "abc"}, 0, "pr:41"},
		{"a number sent as text", EventTypeMerged, map[string]any{"pr_number": " 41 "}, 0, "pr:41"},
		{"a json.Number", EventTypeMerged, map[string]any{"pr_number": json.Number("41")}, 0, "pr:41"},
		{"ci by attempt", EventTypeCI, map[string]any{"attempt": float64(2), "result": "pass"}, 0, "attempt:2"},
		{"ci without an attempt", EventTypeCI, map[string]any{"result": "pass"}, 0, ""},
		{"ci by pull request and attempt", EventTypeCI, map[string]any{"attempt": float64(2), "pr_number": float64(65)}, 0, "pr:65:attempt:2"},
		{"ci with a pull request and no attempt", EventTypeCI, map[string]any{"pr_number": 41}, 0, ""},
		{"ci with a pull request that is no number", EventTypeCI, map[string]any{"attempt": 1, "pr_number": "x"}, 0, "attempt:1"},
		{"fix_round is never a duplicate", EventTypeFixRound, map[string]any{"round": 1, "pr_number": 65}, 0, ""},
		{"merged without a pull request", EventTypeMerged, nil, 0, ""},
		{"a fraction", EventTypeMerged, map[string]any{"pr_number": 41.5}, 0, ""},
		{"zero", EventTypeMerged, map[string]any{"pr_number": 0}, 0, ""},
		{"negative", EventTypeMerged, map[string]any{"pr_number": -1}, 0, ""},
		{"too large to be exact", EventTypeMerged, map[string]any{"pr_number": 1e18}, 0, ""},
		{"text that is not a number", EventTypeMerged, map[string]any{"pr_number": "forty-one"}, 0, ""},
		{"a json.Number that is not whole", EventTypeMerged, map[string]any{"pr_number": json.Number("4.1")}, 0, ""},
		{"not a number at all", EventTypeMerged, map[string]any{"pr_number": true}, 0, ""},
		{"review", EventTypeReview, map[string]any{"pr_number": 41, "verdict": "approve"}, 0, ""},
		{"fix_round", EventTypeFixRound, map[string]any{"round": 1}, 0, ""},
		{"merge_queued again after a drop", EventTypeMergeQueued, map[string]any{"pr_number": 41}, 2, "pr:41:requeue:2"},
		{"merge_queued without a pull request", EventTypeMergeQueued, nil, 1, ""},
		{"merge_dropped with nothing queued", EventTypeMergeDropped, map[string]any{"reason": "flaky"}, 0, ""},
		{"merge_dropped after the second queueing", EventTypeMergeDropped, map[string]any{"reason": "flaky"}, 2, "queue:2"},
		{"merge_dropped of a pull request", EventTypeMergeDropped, map[string]any{"reason": "flaky", "pr_number": float64(41)}, 2, "pr:41:drop:2"},
		{"merge_dropped of a pull request, nothing queued", EventTypeMergeDropped, map[string]any{"reason": "flaky", "pr_number": 41}, 0, ""},
		{"ci by pull request, commit and result", EventTypeCI, map[string]any{"pr_number": 65, "head_sha": " 0123456789ABCDEF0123 ", "result": "pass"}, 0, "pr:65:sha:0123456789ab:pass"},
		{"ci by a short commit", EventTypeCI, map[string]any{"pr_number": 65, "head_sha": "abc1234", "result": "fail"}, 0, "pr:65:sha:abc1234:fail"},
		{"ci with an attempt and a commit is keyed by the attempt", EventTypeCI, map[string]any{"pr_number": 65, "attempt": 2, "head_sha": "abc1234", "result": "fail"}, 0, "pr:65:attempt:2"},
		{"ci with a commit and no pull request", EventTypeCI, map[string]any{"head_sha": "abc1234", "result": "fail"}, 0, ""},
		{"ci with a commit that is no text", EventTypeCI, map[string]any{"pr_number": 65, "head_sha": 7, "result": "fail"}, 0, ""},
		{"the round is for the merge queue only", EventTypeMerged, map[string]any{"pr_number": 41}, 3, "pr:41"},
		{"flaky_test", EventTypeFlakyTest, map[string]any{"test": "TestX"}, 0, ""},
		{"deployed", EventTypeDeployed, map[string]any{"deploy_id": " d-17 ", "environment": "production"}, 0, "deploy:d-17"},
		{"deployed without a deploy", EventTypeDeployed, map[string]any{"deploy_id": "  "}, 0, ""},
		{"deployed with a deploy that is not text", EventTypeDeployed, map[string]any{"deploy_id": 17}, 0, ""},
		{"deployed with an id too long for the column", EventTypeDeployed, map[string]any{"deploy_id": strings.Repeat("d", 200)}, 0,
			"deploy:sha256:20cf3bf2a752e844ce2db98a159617ccad0583a054d7e5dd771557b3295e3751"},
	} {
		if got := (TicketEvent{Type: tc.typ, Data: tc.data, QueueRound: tc.round}).DedupeKey(); got != tc.want {
			t.Errorf("%s: key = %q, want %q", tc.name, got, tc.want)
		}
	}
}
