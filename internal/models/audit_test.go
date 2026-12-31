package models

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// An action that is not in the list could not be filtered by.
func TestAuditActionsListsEveryAction(t *testing.T) {
	source, err := os.ReadFile("sign_in.go")
	if err != nil {
		t.Fatal(err)
	}
	declared := regexp.MustCompile(`(?m)^\s*Audit\w+\s+AuditAction = "(\w+)"`).FindAllSubmatch(source, -1)
	if len(declared) < 22 || len(declared) != len(AuditActions) {
		t.Errorf("%d actions are declared and %d listed", len(declared), len(AuditActions))
	}
	for _, d := range declared {
		if !slices.Contains(AuditAction("").EnumValues(), string(d[1])) {
			t.Errorf("%s is not listed", d[1])
		}
	}
}

func TestWithoutKeys(t *testing.T) {
	for text, want := range map[string]string{
		"Ada":                                   "Ada",
		`{"name": "hdn_proj_aB3-x_9", "id": 1}`: `{"name": "hdn_proj_(removed)", "id": 1}`,
		"was hdn_prov_abc123, then hdn_proj_def456": "was hdn_prov_(removed), then hdn_proj_(removed)",
		"hdn_proj_ is how a key begins":             "hdn_proj_ is how a key begins",
	} {
		if got := WithoutKeys(text); got != want {
			t.Errorf("%q became %q, want %q", text, got, want)
		}
	}
}
