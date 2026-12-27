package models

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestGateDisplayID(t *testing.T) {
	if got := GateDisplayID("HDN", 2, 1); got != "HDN-L2-G1" {
		t.Errorf("GateDisplayID = %q", got)
	}
	code, lane, seq, ok := ParseGateDisplayID("HDN-L12-G3")
	if !ok || code != "HDN" || lane != 12 || seq != 3 {
		t.Errorf("ParseGateDisplayID = %q %d %d %v", code, lane, seq, ok)
	}
	for _, s := range []string{"", "HDN-L2", "HDN-L2-W1", "HDN-L2-G0", "HDN-L0-G1", "hdn-L2-G1", "HDN-L2-G1x", "HDN-2-G1", "HDN-L2-G"} {
		if _, _, _, ok := ParseGateDisplayID(s); ok {
			t.Errorf("%q was read as a gate display id", s)
		}
	}
	// A gate id is not a wave id or a lane id, and the reverse.
	if _, _, _, ok := ParseWaveDisplayID("HDN-L2-G1"); ok {
		t.Error("a gate display id was read as a wave's")
	}
	if _, _, ok := ParseLaneDisplayID("HDN-L2-G1"); ok {
		t.Error("a gate display id was read as a lane's")
	}
}

func TestGateAndDeployStatuses(t *testing.T) {
	for status, want := range map[GateStatus][2]bool{
		GateStatusOpen: {true, false}, GateStatusRejected: {true, false},
		GateStatusSubmitted: {false, true}, GateStatusApproved: {false, false},
	} {
		if status.Editable() != want[0] || status.AwaitsOwner() != want[1] {
			t.Errorf("%s: editable %v, awaits owner %v", status, status.Editable(), status.AwaitsOwner())
		}
	}
	if _, final := ValidGateTransitions[GateStatusApproved]; final {
		t.Error("an approved gate has somewhere to go")
	}
	for from, tos := range ValidGateTransitions {
		for _, to := range append(tos, from) {
			if !ValidEnum(GateStatus(""), string(to)) {
				t.Errorf("gate transition names an unknown status %q", to)
			}
		}
	}
	for _, status := range DeployStatuses {
		if status.IsFinished() == (status == DeployStatusRunning) {
			t.Errorf("%s: finished %v", status, status.IsFinished())
		}
		// Only a running deploy is finished, and only a succeeded one rolled back.
		if _, moves := ValidDeployTransitions[status]; moves != (status == DeployStatusRunning || status == DeployStatusSucceeded) {
			t.Errorf("%s: has transitions %v", status, moves)
		}
	}
}

// The enums' values are the ones the migration's check constraints hold.
func TestGateEnumsMatchTheMigration(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "migrations", "017_deploys_gates.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for constraint, enum := range map[string]Enum{
		"gates_status_check":     GateStatus(""),
		"gate_items_kind_check":  GateItemKind(""),
		"gate_items_state_check": GateItemState(""),
		"deploys_status_check":   DeployStatus(""),
	} {
		m := regexp.MustCompile(constraint + `\s+CHECK \(\w+ IN \(([^)]*)\)\)`).FindStringSubmatch(sql)
		if m == nil {
			t.Errorf("constraint %s not found in the migration", constraint)
			continue
		}
		if enum.EnumName() == "" {
			t.Errorf("the enum behind %s has no name for a message", constraint)
		}
		if got, want := strings.ReplaceAll(m[1], "'", ""), strings.Join(enum.EnumValues(), ", "); got != want {
			t.Errorf("%s holds %q, the %s enum %q", constraint, got, enum.EnumName(), want)
		}
	}
}
