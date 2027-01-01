package githubsync

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// brokenStore has one project and fails for every ticket.
type brokenStore struct {
	Store
	asked  int
	ticket func()
}

func (s *brokenStore) Projects(context.Context) ([]models.Project, error) {
	project := models.Project{Slug: "one", Code: "ONE", Repository: "acme/widgets"}
	other := project
	other.Slug = "two"
	return []models.Project{project, other}, nil
}

func (s *brokenStore) Ticket(context.Context, uuid.UUID, string) (*models.Ticket, error) {
	s.asked++
	s.ticket()
	return nil, errors.New("no answer")
}

func TestACancelledRunStops(t *testing.T) {
	gh := newFakeGitHub(t)
	for range 3 {
		gh.open("ONE-1 work", "work", "", time.Hour)
	}
	client, err := NewClient(gh.srv.URL, testToken, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for _, cancelled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		store := &brokenStore{ticket: func() {
			if cancelled {
				cancel()
			}
		}}
		syncer := &Syncer{GitHub: client, Store: store, Out: io.Discard, Opts: Options{MaxPages: 1, LookBack: time.Hour}}
		_, err := syncer.Run(ctx)
		cancel()
		want := 6 // three pull requests in each of two projects
		if cancelled {
			want = 1
		}
		if err == nil || store.asked != want || strings.Count(err.Error(), "no answer") != want {
			t.Errorf("cancelled %v: asked %d times, want %d: %v", cancelled, store.asked, want, err)
		}
	}
}

func TestTextsAreCutBetweenCharacters(t *testing.T) {
	for _, lead := range []string{"", "a", "ab", "abc"} {
		title := oneLine(lead + strings.Repeat("\U0001F680", 60))
		message := githubMessage([]byte(`{"message": "` + lead + strings.Repeat("é", 300) + `"}`))
		for text, limit := range map[string]int{title: 120, message: 200} {
			cut := strings.TrimSuffix(text, "...")
			if !utf8.ValidString(text) || cut == text || len(cut) > limit || len(cut) < limit-3 {
				t.Errorf("%d bytes, valid %v: %q", len(cut), utf8.ValidString(text), text)
			}
		}
	}
	if got := oneLine(" a  title\n" + strings.Repeat("x", 112)); got != "a title "+strings.Repeat("x", 112) {
		t.Errorf("120 bytes were cut: %q", got)
	}
}
