package models

import (
	"errors"
	"testing"
)

func TestParseLogKind(t *testing.T) {
	if k, err := ParseLogKind(""); err != nil || k != LogKindInfo {
		t.Errorf("no kind = %q, %v; want info", k, err)
	}
	for _, want := range LogKinds {
		if k, err := ParseLogKind(string(want)); err != nil || k != want {
			t.Errorf("%s = %q, %v", want, k, err)
		}
	}
	_, err := ParseLogKind("urgent")
	var invalid *InvalidLogKindError
	if !errors.As(err, &invalid) || invalid.Kind != "urgent" {
		t.Fatalf("err = %v", err)
	}
	if got, want := err.Error(), `kind: "urgent" is not a log kind; valid kinds are info, warning, decision, queue_drop, flake`; got != want {
		t.Errorf("message = %s", got)
	}
}

func TestParseLogKindFilter(t *testing.T) {
	if kinds, err := ParseLogKindFilter("  "); err != nil || kinds != nil {
		t.Errorf("empty filter = %v, %v", kinds, err)
	}
	kinds, err := ParseLogKindFilter("warning, flake")
	if err != nil || len(kinds) != 2 || kinds[0] != LogKindWarning || kinds[1] != LogKindFlake {
		t.Errorf("filter = %v, %v", kinds, err)
	}
	for _, bad := range []string{"nope", "warning,nope", "warning,,flake"} {
		if _, err := ParseLogKindFilter(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
