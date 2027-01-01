// Package openapi builds Hadron's OpenAPI document from the code: schemas by
// reflection over the Go structs the handlers decode and encode, and
// operations from a list the API package derives from its router. Nothing
// here is written by hand per endpoint, so the document cannot say something
// the structs do not.
//
// The document is OpenAPI 3.0.3 rather than 3.1: client generators and
// validators that read 3.0 are still the larger group, and nothing in the API
// needs what 3.1 adds.
package openapi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/splittingatom/hadron/internal/models"
)

// Schema is the subset of the OpenAPI 3.0 schema object the document uses.
// The zero value is the schema that accepts anything.
type Schema struct {
	Ref                  string             `json:"$ref,omitempty"`
	Description          string             `json:"description,omitempty"`
	Type                 string             `json:"type,omitempty"`
	Format               string             `json:"format,omitempty"`
	Minimum              *int               `json:"minimum,omitempty"`
	Maximum              *int               `json:"maximum,omitempty"`
	MaxLength            int                `json:"maxLength,omitempty"`
	Enum                 []string           `json:"enum,omitempty"`
	Nullable             bool               `json:"nullable,omitempty"`
	AllOf                []*Schema          `json:"allOf,omitempty"`
	OneOf                []*Schema          `json:"oneOf,omitempty"`
	AnyOf                []*Schema          `json:"anyOf,omitempty"`
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	Items                *Schema            `json:"items,omitempty"`
	AdditionalProperties *Schema            `json:"additionalProperties,omitempty"`
}

// Enumerated is implemented by a string type whose values are a closed list.
// The schema of such a type carries the list as its enum.
type Enumerated interface {
	EnumValues() []string
}

const schemaRefPrefix = "#/components/schemas/"

var (
	timeType        = reflect.TypeOf(time.Time{})
	uuidType        = reflect.TypeOf(uuid.UUID{})
	rawMessageType  = reflect.TypeOf(json.RawMessage{})
	enumeratedType  = reflect.TypeOf((*Enumerated)(nil)).Elem()
	marshalerType   = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	unmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
)

// Reflector turns Go types into schemas. Every named struct and every enum
// becomes a component, referred to by $ref wherever it is used.
//
// A struct is read in one of two ways. As a response, a field is required
// when it is always written (no omitempty) and nullable when Go writes null
// for its empty value. As a request, a field is required or nullable only
// when its `openapi` tag says so, because whether a decoder's field must be
// sent is a rule of the code, not of the struct:
//
//	Title string `json:"title" openapi:"required"`
//
// On an embedded struct, `openapi:"optional"` says that none of the fields it
// brings is required here, whatever their own tags say. A `doc` tag becomes
// the field's description. A UUID field tagged `ref:"spec"` or `ref:"run"`
// also takes the record's short reference in a request, so there it is a
// string. A `max` tag is the longest text a request's field takes, in characters.
type Reflector struct {
	schemas map[string]*Schema
	owners  map[string]reflect.Type
	// Custom gives the schema of a struct that reads or writes its own JSON
	// (it has an UnmarshalJSON or a MarshalJSON), which reflection cannot
	// see into. The function is handed the schema of the struct's fields and
	// returns the schema of what the type really accepts.
	Custom map[reflect.Type]func(fields *Schema) *Schema
	// Variants gives the schema of a type whose value is one of several
	// structs, such as an object whose fields depend on a field beside it:
	// the type's schema is anyOf the schemas of the structs listed.
	Variants map[reflect.Type][]reflect.Type
	// Problems are things the reflector could not represent faithfully. The
	// document is still built; a test fails when there are any.
	Problems []string
	// UnlistedStrings are the named string types met that do not implement
	// Enumerated, so their values are not in the document.
	UnlistedStrings []string
}

// NewReflector returns an empty reflector.
func NewReflector() *Reflector {
	return &Reflector{schemas: map[string]*Schema{}, owners: map[string]reflect.Type{}}
}

// Schemas returns the components collected so far, by name.
func (r *Reflector) Schemas() map[string]*Schema {
	return r.schemas
}

// Request returns the schema of t as a request body.
func (r *Reflector) Request(t reflect.Type) *Schema {
	return r.schema(t, true)
}

// Response returns the schema of t as it is written in a response.
func (r *Reflector) Response(t reflect.Type) *Schema {
	return r.schema(t, false)
}

// Value returns the schema of one value of t outside a struct, such as a
// query parameter.
func (r *Reflector) Value(t reflect.Type) *Schema {
	return r.schema(t, false)
}

func (r *Reflector) schema(t reflect.Type, input bool) *Schema {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t {
	case timeType:
		return &Schema{Type: "string", Format: "date-time"}
	case uuidType:
		return &Schema{Type: "string", Format: "uuid"}
	case rawMessageType:
		return &Schema{}
	}
	if t.Implements(enumeratedType) && t.Kind() == reflect.String {
		return r.enum(t)
	}
	if variants := r.Variants[t]; len(variants) > 0 {
		anyOf := &Schema{}
		for _, variant := range variants {
			anyOf.AnyOf = append(anyOf.AnyOf, r.schema(variant, input))
		}
		return anyOf
	}

	switch t.Kind() {
	case reflect.Bool:
		return &Schema{Type: "boolean"}
	case reflect.Int64, reflect.Uint64:
		return &Schema{Type: "integer", Format: "int64"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return &Schema{Type: "integer"}
	case reflect.Float32, reflect.Float64:
		return &Schema{Type: "number"}
	case reflect.String:
		if t.Name() != "string" && t.PkgPath() != "" {
			r.noteUnlisted(t)
		}
		return &Schema{Type: "string"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return &Schema{Type: "string", Format: "byte"}
		}
		return &Schema{Type: "array", Items: r.schema(t.Elem(), input)}
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			r.problem("%s: a map key that is not a string has no JSON Schema", t)
		}
		return &Schema{Type: "object", AdditionalProperties: r.schema(t.Elem(), input)}
	case reflect.Interface:
		return &Schema{}
	case reflect.Struct:
		return r.structSchema(t, input)
	}
	r.problem("%s: kind %s has no JSON Schema", t, t.Kind())
	return &Schema{}
}

func (r *Reflector) enum(t reflect.Type) *Schema {
	name := componentName(t, false)
	if r.claim(name, t) {
		values := reflect.Zero(t).Interface().(Enumerated).EnumValues()
		if len(values) == 0 {
			r.problem("%s: EnumValues is empty", t)
		}
		r.schemas[name] = &Schema{Type: "string", Enum: values}
	}
	return &Schema{Ref: schemaRefPrefix + name}
}

func (r *Reflector) structSchema(t reflect.Type, input bool) *Schema {
	object := &Schema{Type: "object"}
	if t.Name() == "" {
		// An anonymous struct has no name to refer to it by.
		r.fill(object, t, input)
		return object
	}
	name := componentName(t, input)
	if r.claim(name, t) {
		// Registered before its fields are read, so a type that contains
		// itself ends in a reference.
		r.schemas[name] = object
		r.fill(object, t, input)
		ownJSON := t.Implements(marshalerType) || reflect.PointerTo(t).Implements(marshalerType) ||
			reflect.PointerTo(t).Implements(unmarshalerType)
		switch custom := r.Custom[t]; {
		case custom != nil:
			r.schemas[name] = custom(object)
		case ownJSON:
			r.problem("%s reads or writes its own JSON, so its fields are not its schema; give it one in Custom", t)
		}
	}
	return &Schema{Ref: schemaRefPrefix + name}
}

// claim reserves a component name for t and reports whether it was free.
func (r *Reflector) claim(name string, t reflect.Type) bool {
	owner, taken := r.owners[name]
	if !taken {
		r.owners[name] = t
		return true
	}
	if owner != t {
		r.problem("component %s is both %s and %s", name, owner, t)
	}
	return false
}

// fill adds the JSON fields of struct t to object, the way encoding/json
// sees them: tagged names, "-" left out, and the fields of an embedded struct
// promoted into the struct that embeds it.
func (r *Reflector) fill(object *Schema, t reflect.Type, input bool) {
	object.Properties = map[string]*Schema{}
	required := map[string]bool{}
	r.collect(object.Properties, required, t, input, false)
	for name := range required {
		object.Required = append(object.Required, name)
	}
	sort.Strings(object.Required)
}

// collect reads the fields of t. With optional set, t is embedded in a struct
// that says its fields are not required there.
func (r *Reflector) collect(properties map[string]*Schema, required map[string]bool, t reflect.Type, input, optional bool) {
	// Embedded structs first, so that a field of the embedding struct with
	// the same name wins, as it does in encoding/json.
	for pass := 0; pass < 2; pass++ {
		for i := 0; i < t.NumField(); i++ {
			field := t.Field(i)
			tag, tagged := field.Tag.Lookup("json")
			name, options, _ := strings.Cut(tag, ",")
			embedded := field.Anonymous && name == "" && indirect(field.Type).Kind() == reflect.Struct
			if embedded != (pass == 0) {
				continue
			}
			if embedded {
				r.collect(properties, required, indirect(field.Type), input,
					optional || hasOption(field.Tag.Get("openapi"), "optional"))
				continue
			}
			if !field.IsExported() || name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
				if !tagged {
					r.problem("%s.%s has no json tag", t, field.Name)
				}
			}
			omitEmpty := hasOption(options, "omitempty") || hasOption(options, "omitzero")
			marks := field.Tag.Get("openapi")

			schema := r.schema(field.Type, input)
			nullable := hasOption(marks, "nullable")
			isRequired := hasOption(marks, "required")
			if !input {
				isRequired = isRequired || !omitEmpty
				nullable = nullable || (!omitEmpty && writesNull(field.Type))
			}
			doc := field.Tag.Get("doc")
			if kind := field.Tag.Get("ref"); kind != "" && input {
				schema = &Schema{Type: "string"}
				doc = strings.TrimSpace(doc + " Its display id (" + models.ShortRefKind(kind).Example() + ") or its UUID.")
			}
			if input && schema.Type == "string" {
				schema.MaxLength, _ = strconv.Atoi(field.Tag.Get("max"))
			}
			properties[name] = decorate(schema, nullable, doc)
			delete(required, name)
			if isRequired && !optional {
				required[name] = true
			}
		}
	}
}

// decorate adds nullable and a description to a schema. A $ref takes no
// siblings in OpenAPI 3.0, so a reference is wrapped in allOf first.
func decorate(schema *Schema, nullable bool, description string) *Schema {
	if !nullable && description == "" {
		return schema
	}
	if schema.Ref != "" {
		schema = &Schema{AllOf: []*Schema{schema}}
	}
	schema.Nullable = nullable
	schema.Description = description
	return schema
}

// writesNull reports whether encoding/json writes null for the empty value
// of t.
func writesNull(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		return true
	}
	return false
}

func indirect(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

func hasOption(options, want string) bool {
	for _, option := range strings.Split(options, ",") {
		if strings.TrimSpace(option) == want {
			return true
		}
	}
	return false
}

// componentName names the component of a type. A type outside a package
// called models carries its package name, so version.Info is VersionInfo. A
// struct read as a request is kept apart from the same struct read as a
// response, because the two differ in what is required: its name ends in
// Input unless it already ends in Request.
func componentName(t reflect.Type, input bool) string {
	name := t.Name()
	if i := strings.IndexByte(name, '['); i >= 0 {
		name = name[:i] // a generic type's arguments are not part of a name
	}
	pkg := t.PkgPath()
	if i := strings.LastIndexByte(pkg, '/'); i >= 0 {
		pkg = pkg[i+1:]
	}
	if pkg != "" && pkg != "models" {
		runes := []rune(pkg)
		runes[0] = unicode.ToUpper(runes[0])
		name = string(runes) + name
	}
	if input && !strings.HasSuffix(name, "Request") {
		name += "Input"
	}
	return name
}

func (r *Reflector) noteUnlisted(t reflect.Type) {
	name := t.String()
	for _, seen := range r.UnlistedStrings {
		if seen == name {
			return
		}
	}
	r.UnlistedStrings = append(r.UnlistedStrings, name)
}

func (r *Reflector) problem(format string, args ...any) {
	r.Problems = append(r.Problems, fmt.Sprintf(format, args...))
}
