package mcpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
)

// schemaOf writes the JSON Schema of a tool's arguments from their struct, as
// small as it can be, because every client puts it in its model's context.
// The properties keep the struct's order. A `doc` tag is the description, and
// `openapi:"required"` makes a field required; an enum's values come from the
// type (models.Enum), where the check of a call reads them too.
//
// The schema does not say that other properties are refused. They are, with
// the accepted names in the answer.
func schemaOf[A any]() json.RawMessage {
	return json.RawMessage(schemaFor(reflect.TypeFor[A](), ""))
}

var enumInterface = reflect.TypeFor[models.Enum]()

func schemaFor(t reflect.Type, doc string) string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	description := ""
	if doc != "" {
		description = `,"description":` + quote(doc)
	}
	switch t.Kind() {
	case reflect.String:
		if t.Implements(enumInterface) {
			values, _ := json.Marshal(reflect.Zero(t).Interface().(models.Enum).EnumValues())
			return `{"enum":` + string(values) + description + `}`
		}
		return `{"type":"string"` + description + `}`
	case reflect.Bool:
		return `{"type":"boolean"` + description + `}`
	case reflect.Int, reflect.Int64:
		return `{"type":"integer"` + description + `}`
	case reflect.Float64:
		return `{"type":"number"` + description + `}`
	case reflect.Slice:
		return `{"type":"array","items":` + schemaFor(t.Elem(), "") + description + `}`
	case reflect.Map:
		return `{"type":"object"` + description + `}`
	case reflect.Struct:
		var properties, required []string
		for i := range t.NumField() {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			properties = append(properties, quote(name)+":"+schemaFor(f.Type, f.Tag.Get("doc")))
			if f.Tag.Get("openapi") == "required" {
				required = append(required, quote(name))
			}
		}
		out := `{"type":"object","properties":{` + strings.Join(properties, ",") + `}`
		if len(required) > 0 {
			out += `,"required":[` + strings.Join(required, ",") + `]`
		}
		return out + description + `}`
	}
	panic(fmt.Sprintf("mcpserver: no schema for an argument of type %s", t))
}

// quote is a JSON string that keeps <, > and & as they are.
func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSpace(b.String())
}
