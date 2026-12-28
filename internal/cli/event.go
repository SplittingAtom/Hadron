package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

const eventUsage = `usage: hadron event <ticket> <type> key=value ... [--at=<RFC 3339 time>] [--source=coordinator|github_sync] [--run=<run>]
       hadron event <ticket> [--type=T] [--page=N]        (no type: list the ticket's events, oldest first)
types and their data (* is required):
  pr_opened      pr_number* pr_url* branch
  ci             result*(pass|fail) minutes attempt pr_number head_sha
  review         verdict*(approved|changes_requested|rejected) run_id fix_now follow_up dropped
  fix_round      round* reason pr_number
  merge_queued   pr_number*
  merge_dropped  reason*(conflict|flaky|failure) pr_number
  merged         pr_number* commit_sha*
  flaky_test     test* ticket
  deployed       deploy_id*
ci and fix_round take the ticket's latest pull request when pr_number is left out; attempt counts a pull request's CI runs.`

// eventView is a milestone event as the CLI prints it.
type eventView struct {
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	Source     string          `json:"source"`
	Data       json.RawMessage `json:"data"`
	// Transition is the move the event made on its ticket, in a project
	// with merged_means_done on.
	Transition *struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"transition"`
}

// cmdEvent records a milestone event on a ticket, or with no type lists the
// ticket's events.
func cmdEvent(c *Client, base string, args []string, out io.Writer) error {
	a, err := parseArgs(args, []string{"at", "source", "run", "type", "page"}, nil)
	if err != nil {
		return err
	}
	if len(a.pos) == 0 {
		return errors.New(eventUsage)
	}
	ticket := a.pos[0]
	path := base + "/tickets/" + seg(ticket) + "/events"

	if len(a.pos) == 1 {
		data, err := c.Get(path + a.query("type", "type", "page", "page"))
		if err != nil {
			return err
		}
		events, err := decodeAs[page[eventView]](data, "the events")
		if err != nil {
			return err
		}
		if len(events.Items) == 0 {
			fmt.Fprintln(out, "No events.")
			return nil
		}
		for _, e := range events.Items {
			fmt.Fprintf(out, "%s  %-13s %-11s %s\n", clock(e.OccurredAt), e.Type, e.Source, eventDataLine(e.Type, e.Data))
		}
		events.more(out)
		return nil
	}

	eventType := a.pos[1]
	eventData, err := parseEventData(eventType, a.pos[2:])
	if err != nil {
		return err
	}
	body := map[string]any{"type": eventType, "data": eventData}
	a.setString(body, "at", "occurred_at")
	a.setString(body, "source", "source")
	a.setString(body, "run", "run_id")

	data, status, err := c.send(http.MethodPost, path, body)
	if err != nil {
		return err
	}
	event, err := decodeAs[eventView](data, "the event")
	if err != nil {
		return err
	}
	// 200, not 201, is the event the ticket already had: nothing was stored.
	verb := "recorded"
	if status == http.StatusOK {
		verb = "already recorded at " + clock(event.OccurredAt) + ", nothing stored"
	}
	line := fmt.Sprintf("%s %s %s", refName(ticket), event.Type, verb)
	if fields := eventDataLine(event.Type, event.Data); fields != "" {
		line += ": " + fields
	}
	if event.Transition != nil {
		line += fmt.Sprintf("; ticket moved %s -> %s (merged_means_done)", event.Transition.From, event.Transition.To)
	}
	fmt.Fprintln(out, line)
	return nil
}

// parseEventData turns key=value arguments into the data of an event.
//
// A value is typed by the event type's own description of its data
// (models.EventDataTypes, which the server checks against), not by how the
// value looks: commit_sha=1234567 stays a string because commit_sha is one,
// and pr_number=41 becomes a number because pr_number is one. Only the first
// = separates key from value, so a URL with a query string is taken whole.
//
// A value that cannot be read as its field's type (pr_number=abc), a key the
// type does not have and a type Hadron does not know are sent as they stand,
// typed by shape, so that the refusal is the API's and names the field.
func parseEventData(eventType string, pairs []string) (map[string]any, error) {
	kinds := eventFieldKinds(eventType)
	data := map[string]any{}
	for _, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("%q is not key=value\n%s", pair, eventUsage)
		}
		if _, twice := data[key]; twice {
			return nil, fmt.Errorf("%s is given twice", key)
		}
		kind, known := kinds[key]
		if !known {
			data[key] = typeByShape(value)
			continue
		}
		data[key] = typeAs(kind, value)
	}
	return data, nil
}

// eventFieldKinds reads the fields of an event type's data and the kind of
// value each holds. It is empty for a type Hadron does not know.
func eventFieldKinds(eventType string) map[string]reflect.Kind {
	kinds := map[string]reflect.Kind{}
	for _, field := range eventFields(eventType) {
		kinds[field.name] = field.kind
	}
	return kinds
}

type eventField struct {
	name string
	kind reflect.Kind
}

// eventFields lists the fields of an event type's data in the order the type
// declares them.
func eventFields(eventType string) []eventField {
	shape := reflect.TypeOf(models.EventDataTypes[models.EventType(eventType)])
	if shape == nil {
		return nil
	}
	fields := make([]eventField, 0, shape.NumField())
	for i := range shape.NumField() {
		field := shape.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		t := field.Type
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		kind := t.Kind()
		// A UUID is an array of bytes in Go and a string in JSON.
		if kind == reflect.Array {
			kind = reflect.String
		}
		fields = append(fields, eventField{name: name, kind: kind})
	}
	return fields
}

// typeAs reads a value as the kind its field holds. One that cannot be read
// that way stays a string, for the API to refuse by name.
func typeAs(kind reflect.Kind, value string) any {
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			return n
		}
	case reflect.Float32, reflect.Float64:
		if f, err := strconv.ParseFloat(value, 64); err == nil {
			return f
		}
	case reflect.Bool:
		if b, err := strconv.ParseBool(value); err == nil {
			return b
		}
	}
	return value
}

// typeByShape types a value of a field the CLI does not know by how it
// looks: true and false, whole numbers and decimals, and otherwise a string.
func typeByShape(value string) any {
	if value == "true" || value == "false" {
		return value == "true"
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(value, 64); err == nil && strings.ContainsAny(value, "0123456789") {
		return f
	}
	return value
}

// eventDataLine prints an event's data as key=value pairs, in the order the
// type declares its fields; fields of a type the CLI does not know follow in
// alphabetical order. An empty optional field is left out.
func eventDataLine(eventType string, raw json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var data map[string]any
	if err := dec.Decode(&data); err != nil {
		return ""
	}
	var parts []string
	add := func(key string) {
		value, ok := data[key]
		delete(data, key)
		if !ok || value == nil || value == "" {
			return
		}
		parts = append(parts, fmt.Sprintf("%s=%v", key, value))
	}
	for _, field := range eventFields(eventType) {
		add(field.name)
	}
	rest := make([]string, 0, len(data))
	for key := range data {
		rest = append(rest, key)
	}
	sort.Strings(rest)
	for _, key := range rest {
		add(key)
	}
	return strings.Join(parts, " ")
}
