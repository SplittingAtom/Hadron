package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Directory answers about people and groups who are not at a browser. It reads
// and never changes anything.
type Directory interface {
	// Lookup finds a person, deactivated ones included. The error is
	// ErrUnknown when there is nobody with the id.
	Lookup(ctx context.Context, id uuid.UUID) (Entry, error)
	// SearchPeople and SearchGroups find by a part of a name or an email. more
	// says there are others.
	SearchPeople(ctx context.Context, text string, limit int) (found []Entry, more bool, err error)
	SearchGroups(ctx context.Context, text string, limit int) (found []Entry, more bool, err error)
	// Groups returns those of the groups that exist.
	Groups(ctx context.Context, ids []uuid.UUID) ([]Entry, error)
}

// Entry is a person or a group in the directory. Active and GroupIDs are a
// person's.
type Entry struct {
	ID          uuid.UUID
	Name, Email string
	Active      bool
	GroupIDs    []string
}

var (
	// ErrUnknown means the directory has nobody with that id.
	ErrUnknown = errors.New("Catalyst does not know them")
	// ErrNoDirectory means Hadron has no credential for the directory.
	ErrNoDirectory = errors.New("Hadron cannot look people up in Catalyst: " + EnvDirectoryKey + " is not set")
)

// maxGroupsAsked is how many ids one request for groups may name.
const maxGroupsAsked = 50

type directoryEntry struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	Active      bool      `json:"active"`
	Groups      []struct {
		ID string `json:"id"`
	} `json:"groups"`
}

type directoryAnswer struct {
	Version string           `json:"ver"`
	Person  *directoryEntry  `json:"person"`
	People  []directoryEntry `json:"people"`
	Groups  []directoryEntry `json:"groups"`
	Next    *string          `json:"next_cursor"`
}

func (e directoryEntry) entry() Entry {
	out := Entry{ID: e.ID, Name: e.Name, Email: e.Email, Active: e.Active, GroupIDs: []string{}}
	if out.Name == "" {
		out.Name = e.DisplayName
	}
	for _, g := range e.Groups {
		out.GroupIDs = append(out.GroupIDs, strings.ToLower(g.ID))
	}
	return out
}

func entries(from []directoryEntry) []Entry {
	out := make([]Entry, len(from))
	for i, e := range from {
		out[i] = e.entry()
	}
	return out
}

func (c *Catalyst) Lookup(ctx context.Context, id uuid.UUID) (Entry, error) {
	answer, err := c.directory(ctx, "/people/"+id.String(), nil)
	if err != nil {
		return Entry{}, err
	}
	if answer.Person == nil || answer.Person.ID != id {
		return Entry{}, fmt.Errorf("%w: its directory answered about somebody else", ErrUnavailable)
	}
	return answer.Person.entry(), nil
}

func (c *Catalyst) SearchPeople(ctx context.Context, text string, limit int) ([]Entry, bool, error) {
	answer, err := c.directory(ctx, "/people", url.Values{"q": {text}, "limit": {strconv.Itoa(limit)}})
	return entries(answer.People), answer.Next != nil, err
}

func (c *Catalyst) SearchGroups(ctx context.Context, text string, limit int) ([]Entry, bool, error) {
	answer, err := c.directory(ctx, "/groups", url.Values{"q": {text}, "limit": {strconv.Itoa(limit)}})
	return entries(answer.Groups), answer.Next != nil, err
}

func (c *Catalyst) Groups(ctx context.Context, ids []uuid.UUID) ([]Entry, error) {
	var found []Entry
	for len(ids) > 0 {
		n := min(len(ids), maxGroupsAsked)
		query := url.Values{"limit": {strconv.Itoa(maxGroupsAsked)}}
		for _, id := range ids[:n] {
			query.Add("id", id.String())
		}
		answer, err := c.directory(ctx, "/groups", query)
		if err != nil {
			return nil, err
		}
		found, ids = append(found, entries(answer.Groups)...), ids[n:]
	}
	return found, nil
}

func (c *Catalyst) directory(ctx context.Context, path string, query url.Values) (directoryAnswer, error) {
	if c.cfg.DirectoryKey == "" {
		return directoryAnswer{}, ErrNoDirectory
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.CatalystURL+"/auth/directory"+path+"?"+query.Encode(), nil)
	if err != nil {
		return directoryAnswer{}, err
	}
	req.Header.Set("X-API-Key", c.cfg.DirectoryKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		// The cause of a url.Error, without the address: that holds the text
		// somebody searched for.
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err
		}
		return directoryAnswer{}, fmt.Errorf("%w: its directory: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && query == nil {
		return directoryAnswer{}, ErrUnknown
	}
	var answer directoryAnswer
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, maxAnswerBytes)).Decode(&answer) != nil {
		return directoryAnswer{}, fmt.Errorf("%w: its directory answered %d", ErrUnavailable, resp.StatusCode)
	}
	if answer.Version != contractVersion {
		return directoryAnswer{}, fmt.Errorf("%w: its directory speaks version %q and Hadron version %s", ErrUnavailable, answer.Version, contractVersion)
	}
	return answer, nil
}
