package signin

import (
	"bytes"
	"testing"
)

func TestSealedValues(t *testing.T) {
	s, err := newSealer(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	sealed := s.seal("cmcp_at_value", "session 1 access")
	if bytes.Contains(sealed, []byte("cmcp_at")) || bytes.Equal(sealed, s.seal("cmcp_at_value", "session 1 access")) {
		t.Error("a sealed value shows what it holds, or that two are the same")
	}
	if got, err := s.open(sealed, "session 1 access"); err != nil || got != "cmcp_at_value" {
		t.Errorf("open = %q, %v", got, err)
	}
	other, _ := newSealer(bytes.Repeat([]byte{1}, 32))
	if _, err := other.open(sealed, "session 1 access"); err == nil {
		t.Error("opened with another key")
	}
	if _, err := s.open(sealed, "session 2 access"); err == nil {
		t.Error("opened in another record's place")
	}
	if _, err := s.open([]byte("x"), ""); err == nil {
		t.Error("opened a value that is too short")
	}
	if _, err := newSealer([]byte("short")); err == nil {
		t.Error("a short key was accepted")
	}
	if a, b := newSecret(), newSecret(); a == b || len(a) != 43 {
		t.Errorf("secrets %q and %q", a, b)
	}
}
