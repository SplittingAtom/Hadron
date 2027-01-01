package service

import "testing"

func TestTruncateKeepsCharactersWhole(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"short\nline", 20, "short line"},
		{"abcdef", 3, "abc..."},
		{"abé", 4, "abé"},
		{"abéd", 3, "ab..."},
		{"日本語", 5, "日..."},
	} {
		if got := truncate(tc.in, tc.n); got != tc.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
}
