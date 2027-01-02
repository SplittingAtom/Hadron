package service

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/splittingatom/hadron/internal/models"
)

// How long a text may be is said once, on the field of the request that
// carries it: `max:"500"` is at most 500 characters. Where the text is kept in
// a column with a width of its own the tag is that width, and a test compares
// the two (TestTextLimitsAreTheColumns). Every service method that stores such
// a request calls checkLengths, whichever way the request came in.

// maxActor is the width of the columns that hold who did something, and
// maxLabel the longest label of a ticket.
const (
	maxActor = 255
	maxLabel = 255
)

// CheckLength refuses a text of more than max characters, with an
// InvalidFieldError that names the field and the limit. It counts as Postgres
// does for a varchar(n): characters and not bytes, and no space at the end
// that is over the limit, since the database cuts those off. It refuses a NUL
// character too.
func CheckLength(field, value string, max int) error {
	if err := checkNUL(field, value); err != nil {
		return err
	}
	if n := utf8.RuneCountInString(value); n > max && utf8.RuneCountInString(strings.TrimRight(value, " ")) > max {
		return &InvalidFieldError{Field: field, Message: fmt.Sprintf("must be %d characters or fewer, got %d", max, n)}
	}
	return nil
}

// checkNUL refuses a text with a NUL character, which Postgres cannot store.
func checkNUL(field, value string) error {
	if strings.ContainsRune(value, 0) {
		return &InvalidFieldError{Field: field, Message: "must not contain a NUL character"}
	}
	return nil
}

// CheckActor is CheckLength for the name of who makes a change.
func CheckActor(actor string) error { return CheckLength("agent_id", actor, maxActor) }

// checkLengths is CheckLength for every field of a request that has a max tag.
func checkLengths(request any) error {
	v := reflect.Indirect(reflect.ValueOf(request))
	for i := range v.NumField() {
		field := v.Type().Field(i)
		if field.Anonymous {
			if err := checkLengths(v.Field(i).Interface()); err != nil {
				return err
			}
			continue
		}
		name, max := textLimit(field)
		value := reflect.Indirect(v.Field(i))
		if max == 0 || !value.IsValid() {
			continue
		}
		if err := CheckLength(name, value.String(), max); err != nil {
			return err
		}
	}
	return nil
}

// checkEventLengths is checkLengths for the data of a milestone event.
func checkEventLengths(event *models.TicketEvent) error {
	shape, known := models.EventDataTypes[event.Type]
	if !known {
		return nil
	}
	t := reflect.TypeOf(shape)
	for i := range t.NumField() {
		name, max := textLimit(t.Field(i))
		if text, sent := event.Data[name].(string); sent && max > 0 {
			if err := CheckLength("data."+name, text, max); err != nil {
				return err
			}
		}
	}
	return nil
}

// textLimit is a field's name in JSON and its limit, 0 for none.
func textLimit(field reflect.StructField) (name string, max int) {
	name, _, _ = strings.Cut(field.Tag.Get("json"), ",")
	max, _ = strconv.Atoi(field.Tag.Get("max"))
	return name, max
}
