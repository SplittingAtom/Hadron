package handlers

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/reqbody"
	"github.com/splittingatom/hadron/internal/service"
)

// Every handler that takes a JSON body reads it with decodeBody. The body is
// checked against the request struct before it is decoded, so that what is
// wrong is said in terms of the request, not of the decoder:
//
//	acceptance_criteria[0]: expected {id, description, passed?}, got string
//	priority: "urgent" is not a valid priority; valid values are critical, high, medium, low
//	colour: unknown field; accepted fields are title, description, ...
//
// The accepted fields are the struct's JSON tags and the enum values are the
// type's own list (models.Enum), so neither can drift from the code. Two
// struct tags adjust the check for one field: `enum:"-"` leaves an enum to the
// service, which has a narrower rule for it, and `expect:"..."` words what the
// field expects.
//
// TestStrictInputs walks the router and fails for a route that takes a body
// without going through here.

// fieldError is the refusal of one part of a request. Field is the path to
// it, as in "links[1].link_type"; it is empty for the body as a whole.
type fieldError struct {
	Field   string
	Message string
	// EmptyBody is true when the request had no body at all.
	EmptyBody bool
}

func (e *fieldError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return e.Field + ": " + e.Message
}

// writeBadBody answers a request whose body was refused: 413 for one that is
// over a limit of reqbody, 500 for a fault, and 400 with message otherwise.
func writeBadBody(w http.ResponseWriter, r *http.Request, err error, message string) {
	if isOverLimit(err) {
		writeError(w, r, http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", err.Error())
		return
	}
	if service.IsFault(err) {
		writeInternal(w, r, err, "failed to read the request")
		return
	}
	writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", message)
}

func isOverLimit(err error) bool {
	var over *reqbody.LimitError
	return errors.As(err, &over)
}

// decodeBody reads the request's JSON body into dst, a pointer to a struct.
// When the body cannot be accepted it answers 400, or 413, and returns false.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	_, ok := decodeBodyFields(w, r, dst, nil)
	return ok
}

// decodeBodyFields is decodeBody for a handler that has to tell a field that
// was left out from one sent as null: it also returns the top-level fields the
// body carried. refused names fields that are known but cannot be honoured,
// with the reason; one of them is answered with that reason instead of being
// called unknown.
func decodeBodyFields(w http.ResponseWriter, r *http.Request, dst any, refused map[string]string) (map[string]json.RawMessage, bool) {
	sent, err := parseBody(w, r, dst, refused)
	if err != nil {
		var refusal *fieldError
		if !errors.As(err, &refusal) && !isOverLimit(err) {
			writeInternal(w, r, err, "failed to read the request")
			return nil, false
		}
		writeBadBody(w, r, err, err.Error())
		return nil, false
	}
	return sent, true
}

func parseBody(w http.ResponseWriter, r *http.Request, dst any, refused map[string]string) (map[string]json.RawMessage, error) {
	defer r.Body.Close()
	data, err := reqbody.Read(w, r)
	if isOverLimit(err) {
		return nil, err
	}
	if err != nil {
		return nil, &fieldError{Message: "the request body could not be read"}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, &fieldError{EmptyBody: true, Message: "the request body is empty: expected a JSON object " + describeType(reflect.TypeOf(dst).Elem())}
	}
	if err := reqbody.Take(r.Context(), data); err != nil {
		return nil, err
	}
	if data, err = expandShortRefs(r, data, reflect.TypeOf(dst).Elem()); err != nil {
		return nil, err
	}
	return decodeObject(data, dst, refused)
}

// DecodeArguments reads the arguments of an MCP tool call into dst, a pointer
// to a struct, with the check a request body gets: every name must be a field
// of the struct and every value must fit it. A field tagged
// `openapi:"required"` must be there. Arguments left out are an empty object.
func DecodeArguments(data []byte, dst any) error {
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	if err := reqbody.Check(data); err != nil {
		return err
	}
	sent, err := decodeObject(data, dst, nil)
	if err != nil {
		return err
	}
	target := reflect.TypeOf(dst).Elem()
	for i := range target.NumField() {
		f := target.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		value, isSent := sent[name]
		if f.Tag.Get("openapi") == "required" && (!isSent || string(value) == "null" || string(value) == `""`) {
			return &fieldError{Field: name, Message: "is required: " + describeType(f.Type)}
		}
	}
	return nil
}

// decodeObject checks data, one JSON object, against the struct dst points to
// and decodes it. It returns the top-level fields that were sent.
func decodeObject(data []byte, dst any, refused map[string]string) (map[string]json.RawMessage, error) {
	target := reflect.TypeOf(dst).Elem()

	// Numbers are kept as written, so an integer field can refuse 1.5.
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, syntaxError(data, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, &fieldError{Message: fmt.Sprintf(
			"the request body holds more than one JSON value: unexpected data after the first, %s", position(data, dec.InputOffset()))}
	}

	object, isObject := value.(map[string]any)
	if !isObject {
		return nil, &fieldError{Message: fmt.Sprintf("the request body: expected a JSON object %s, got %s", describeType(target), jsonKind(value))}
	}
	for _, name := range sortedKeys(object) {
		if reason, known := refused[name]; known {
			return nil, &fieldError{Field: name, Message: reason}
		}
	}
	if err := checkStruct("", object, target); err != nil {
		return nil, err
	}

	if err := json.Unmarshal(data, dst); err != nil {
		// The check above covers what a request struct can hold, so this is
		// a type it does not know how to describe.
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" {
			return nil, &fieldError{Field: typeErr.Field, Message: fmt.Sprintf("expected %s, got %s", typeErr.Type, typeErr.Value)}
		}
		return nil, &fieldError{Message: "the request body could not be read as " + describeType(target)}
	}
	var sent map[string]json.RawMessage
	_ = json.Unmarshal(data, &sent)
	return sent, nil
}

// syntaxError says where a body stops being JSON.
func syntaxError(data []byte, err error) error {
	var syntax *json.SyntaxError
	switch {
	case errors.As(err, &syntax):
		return &fieldError{Message: fmt.Sprintf("the request body is not valid JSON: %s, %s", syntax.Error(), position(data, syntax.Offset-1))}
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return &fieldError{Message: "the request body is not valid JSON: it ends before the value is complete"}
	}
	return &fieldError{Message: "the request body is not valid JSON"}
}

// position renders the offset of a byte of the body as its line and column,
// both counted from 1.
func position(data []byte, offset int64) string {
	offset = max(0, min(offset, int64(len(data))))
	before := data[:offset]
	line := bytes.Count(before, []byte("\n")) + 1
	column := len(before) - bytes.LastIndexByte(before, '\n')
	return fmt.Sprintf("at line %d, column %d", line, column)
}

var (
	jsonUnmarshaler = reflect.TypeFor[json.Unmarshaler]()
	textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()
	enumType        = reflect.TypeFor[models.Enum]()
	uuidType        = reflect.TypeFor[uuid.UUID]()
	timeType        = reflect.TypeFor[time.Time]()
)

// checkValue checks one decoded JSON value against the Go type it is headed
// for. explicit is true for a pointer field, where sending a value at all
// means "set it": an empty enum is then a wrong value, not an absent one.
func checkValue(path string, value any, t reflect.Type, explicit bool) error {
	// null leaves a field at its zero value, which is what leaving it out does.
	if value == nil {
		return nil
	}
	if t.Kind() == reflect.Pointer {
		return checkValue(path, value, t.Elem(), true)
	}
	mismatch := func() error {
		return &fieldError{Field: path, Message: fmt.Sprintf("expected %s, got %s", describeType(t), jsonKind(value))}
	}

	switch t {
	case uuidType:
		text, isString := value.(string)
		if !isString {
			return mismatch()
		}
		if _, err := uuid.Parse(text); err != nil {
			return &fieldError{Field: path, Message: fmt.Sprintf("expected a UUID, got %q", text)}
		}
		return nil
	case timeType:
		text, isString := value.(string)
		if !isString {
			return mismatch()
		}
		if _, err := time.Parse(time.RFC3339, text); err != nil {
			return &fieldError{Field: path, Message: fmt.Sprintf("expected an RFC 3339 timestamp (2026-01-31T09:00:00Z), got %q", text)}
		}
		return nil
	}
	// Any other type that decodes itself says what is wrong with a value it
	// refuses; the path to the value is added here.
	if ptr := reflect.PointerTo(t); ptr.Implements(jsonUnmarshaler) || ptr.Implements(textUnmarshaler) {
		encoded, _ := json.Marshal(value)
		if err := json.Unmarshal(encoded, reflect.New(t).Interface()); err != nil {
			return &fieldError{Field: path, Message: strings.TrimPrefix(err.Error(), "json: ")}
		}
		return nil
	}

	switch t.Kind() {
	case reflect.Interface:
		return nil
	case reflect.String:
		text, isString := value.(string)
		if !isString {
			return mismatch()
		}
		if t.Implements(enumType) && (text != "" || explicit) {
			enum := reflect.Zero(t).Interface().(models.Enum)
			if !models.ValidEnum(enum, text) {
				return &fieldError{Field: path, Message: models.EnumMessage(enum, text)}
			}
		}
		return nil
	case reflect.Bool:
		if _, isBool := value.(bool); !isBool {
			return mismatch()
		}
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number, isNumber := value.(json.Number)
		if !isNumber {
			return mismatch()
		}
		if _, err := number.Int64(); err != nil {
			return &fieldError{Field: path, Message: fmt.Sprintf("expected an integer, got %s", number)}
		}
		return nil
	case reflect.Float32, reflect.Float64:
		number, isNumber := value.(json.Number)
		if !isNumber {
			return mismatch()
		}
		if _, err := number.Float64(); err != nil {
			return &fieldError{Field: path, Message: fmt.Sprintf("expected a number, got %s", number)}
		}
		return nil
	case reflect.Slice:
		items, isArray := value.([]any)
		if !isArray {
			return mismatch()
		}
		for i, item := range items {
			if err := checkValue(fmt.Sprintf("%s[%d]", path, i), item, t.Elem(), false); err != nil {
				return err
			}
		}
		return nil
	case reflect.Map:
		object, isObject := value.(map[string]any)
		if !isObject {
			return mismatch()
		}
		for _, key := range sortedKeys(object) {
			if err := checkValue(path+"."+key, object[key], t.Elem(), false); err != nil {
				return err
			}
		}
		return nil
	case reflect.Struct:
		object, isObject := value.(map[string]any)
		if !isObject {
			return mismatch()
		}
		return checkStruct(path, object, t)
	}
	return nil
}

// checkStruct checks a JSON object against a struct: every key must be one of
// the struct's fields, spelled as its JSON tag spells it, and every value must
// fit its field.
func checkStruct(path string, object map[string]any, t reflect.Type) error {
	fields := bodyFields(t)
	for _, name := range sortedKeys(object) {
		field, known := fieldNamed(fields, name)
		at := name
		if path != "" {
			at = path + "." + name
		}
		if !known {
			return &fieldError{Field: at, Message: "unknown field; accepted fields are " + strings.Join(fieldNames(fields), ", ")}
		}
		t := field.Type
		if field.SkipEnum {
			t = plainString(t)
		}
		if err := checkValue(at, object[name], t, false); err != nil {
			var refusal *fieldError
			if field.Expect != "" && errors.As(err, &refusal) && refusal.Field == at {
				encoded, _ := json.Marshal(object[name])
				refusal.Message = fmt.Sprintf("expected %s, got %s", field.Expect, encoded)
			}
			return err
		}
	}
	return nil
}

// plainString swaps an enum type, or a pointer to one, for string, so that
// its values are not checked here.
func plainString(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.String {
		return reflect.TypeFor[string]()
	}
	return t
}

// bodyField is one field of a request struct as a client names it.
type bodyField struct {
	Name     string
	Type     reflect.Type
	Optional bool
	// SkipEnum is the tag `enum:"-"`: the service checks the value.
	SkipEnum bool
	// Expect is the tag `expect:"..."`: what to say the field expects when
	// the type alone does not say enough.
	Expect string
}

// bodyFields lists the fields a request struct accepts, in the order the
// struct declares them.
func bodyFields(t reflect.Type) []bodyField {
	var fields []bodyField
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name, options, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		if f.Anonymous && tag == "" && f.Type.Kind() == reflect.Struct {
			fields = append(fields, bodyFields(f.Type)...)
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields = append(fields, bodyField{
			Name:     name,
			Type:     f.Type,
			Optional: strings.Contains(options, "omitempty") || f.Type.Kind() == reflect.Pointer,
			SkipEnum: f.Tag.Get("enum") == "-",
			Expect:   f.Tag.Get("expect"),
		})
	}
	return fields
}

func fieldNamed(fields []bodyField, name string) (bodyField, bool) {
	for _, f := range fields {
		if f.Name == name {
			return f, true
		}
	}
	return bodyField{}, false
}

func fieldNames(fields []bodyField) []string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.Name
	}
	return names
}

// describeType says what a field expects, in JSON's terms. A struct is shown
// as its fields, with a question mark on those that may be left out.
func describeType(t reflect.Type) string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t {
	case uuidType:
		return "a UUID"
	case timeType:
		return "an RFC 3339 timestamp"
	}
	switch t.Kind() {
	case reflect.String:
		if t.Implements(enumType) {
			return "one of " + strings.Join(reflect.Zero(t).Interface().(models.Enum).EnumValues(), ", ")
		}
		return "a string"
	case reflect.Bool:
		return "true or false"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "an integer"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice:
		return "a list, each item " + describeType(t.Elem())
	case reflect.Map:
		return "an object"
	case reflect.Struct:
		fields := bodyFields(t)
		names := make([]string, len(fields))
		for i, f := range fields {
			names[i] = f.Name
			if f.Optional {
				names[i] += "?"
			}
		}
		return "{" + strings.Join(names, ", ") + "}"
	}
	return "any value"
}

// jsonKind names the JSON type of a decoded value.
func jsonKind(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "a string"
	case json.Number:
		return "a number"
	case bool:
		return "a boolean"
	case []any:
		return "a list"
	}
	return "an object"
}

func sortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for k := range object {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
