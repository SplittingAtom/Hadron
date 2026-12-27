package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// cmdArgs are a command's arguments once its flags are taken out.
type cmdArgs struct {
	pos    []string
	values map[string][]string
	bools  map[string]bool
}

// parseArgs separates positional arguments from flags. valueFlags take a
// value, as --name=value or --name value; boolFlags take none. Flags may
// stand anywhere, and everything after a bare -- is positional, for a
// message that begins with a dash. A flag the command does not have is an
// error, so that a mistyped one is not silently dropped.
func parseArgs(args []string, valueFlags, boolFlags []string) (*cmdArgs, error) {
	takesValue := map[string]bool{}
	for _, name := range valueFlags {
		takesValue[name] = true
	}
	isBool := map[string]bool{}
	for _, name := range boolFlags {
		isBool[name] = true
	}

	out := &cmdArgs{values: map[string][]string{}, bools: map[string]bool{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out.pos = append(out.pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "--") {
			out.pos = append(out.pos, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg[2:], "=")
		switch {
		case isBool[name] && !hasValue:
			out.bools[name] = true
		case isBool[name]:
			on, err := strconv.ParseBool(value)
			if err != nil {
				return nil, fmt.Errorf("--%s takes no value, or true or false", name)
			}
			out.bools[name] = on
		case takesValue[name] && hasValue:
			out.values[name] = append(out.values[name], value)
		case takesValue[name]:
			i++
			if i >= len(args) {
				return nil, fmt.Errorf("--%s needs a value", name)
			}
			out.values[name] = append(out.values[name], args[i])
		default:
			return nil, fmt.Errorf("unknown flag --%s", name)
		}
	}
	return out, nil
}

// value is the last value given for a flag, and whether it was given.
func (a *cmdArgs) value(name string) (string, bool) {
	values := a.values[name]
	if len(values) == 0 {
		return "", false
	}
	return values[len(values)-1], true
}

// setString copies a string flag into a request body, when it was given.
func (a *cmdArgs) setString(body map[string]any, flag, field string) {
	if v, ok := a.value(flag); ok {
		body[field] = v
	}
}

// setInt copies a whole-number flag into a request body.
func (a *cmdArgs) setInt(body map[string]any, flag, field string) error {
	v, ok := a.value(flag)
	if !ok {
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fmt.Errorf("--%s: expected a whole number, got %q", flag, v)
	}
	body[field] = n
	return nil
}

// setFloat copies a number flag into a request body.
func (a *cmdArgs) setFloat(body map[string]any, flag, field string) error {
	v, ok := a.value(flag)
	if !ok {
		return nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fmt.Errorf("--%s: expected a number, got %q", flag, v)
	}
	body[field] = f
	return nil
}

// query builds a query string from the flags that were given: each pair is a
// flag and the parameter it becomes.
func (a *cmdArgs) query(pairs ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if v, ok := a.value(pairs[i]); ok {
			q.Set(pairs[i+1], v)
		}
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// refName is a display id as Hadron writes it: upper case. A UUID is left as
// it is.
func refName(ref string) string {
	if _, err := uuid.Parse(ref); err == nil {
		return ref
	}
	return strings.ToUpper(ref)
}

// seg makes a reference safe to put in a path.
func seg(ref string) string {
	return url.PathEscape(ref)
}

// page is a paginated answer.
type page[T any] struct {
	Items      []T `json:"items"`
	Pagination struct {
		Total   int `json:"total"`
		Page    int `json:"page"`
		PerPage int `json:"per_page"`
		Pages   int `json:"pages"`
	} `json:"pagination"`
}

// more prints, after a list, that there are further pages.
func (p *page[T]) more(out io.Writer) {
	if p.Pagination.Pages > p.Pagination.Page {
		fmt.Fprintf(out, "(page %d of %d; --page=%d for more)\n", p.Pagination.Page, p.Pagination.Pages, p.Pagination.Page+1)
	}
}

// decodeAs reads the data of an answer.
func decodeAs[T any](data json.RawMessage, what string) (*T, error) {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	return &v, nil
}

// orDash is a table cell: a dash when there is nothing to show.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// oneLine keeps a text on one line of output.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// clock is a time as the lists print it: UTC, to the second.
func clock(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// duration prints seconds the short way: 45s, 12m, 1h30m.
func duration(seconds int64) string {
	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%dm", seconds/60)
	case seconds%3600 < 60:
		return fmt.Sprintf("%dh", seconds/3600)
	default:
		return fmt.Sprintf("%dh%02dm", seconds/3600, seconds%3600/60)
	}
}
