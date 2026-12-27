package openapi

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Find returns the operation that serves a request path, and the path
// template it is filed under. Where several templates match, the one with the
// earliest literal segment wins, as in the router: /tickets/next is not
// /tickets/{ticketID}.
func (d *Document) Find(method, path string) (template string, op *OperationObject) {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	best := ""
	for candidate, item := range d.Paths {
		if item[strings.ToLower(method)] == nil || !templateMatches(candidate, segments) {
			continue
		}
		if best == "" || moreSpecific(candidate, best) {
			best = candidate
		}
	}
	if best == "" {
		return "", nil
	}
	return best, d.Paths[best][strings.ToLower(method)]
}

func templateMatches(template string, segments []string) bool {
	parts := strings.Split(strings.Trim(template, "/"), "/")
	if len(parts) != len(segments) {
		return false
	}
	for i, part := range parts {
		if !isParam(part) && part != segments[i] {
			return false
		}
		if segments[i] == "" {
			return false
		}
	}
	return true
}

func isParam(segment string) bool {
	return strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}")
}

// moreSpecific reports whether template a is literal at the first segment
// where a and b differ in kind.
func moreSpecific(a, b string) bool {
	as, bs := strings.Split(a, "/"), strings.Split(b, "/")
	for i := range as {
		if isParam(as[i]) != isParam(bs[i]) {
			return !isParam(as[i])
		}
	}
	return a < b
}

// Resolve follows a schema's $ref, and merges an allOf, until it reaches a
// schema that says what a value looks like. The second result is false when a
// reference points at nothing.
func (d *Document) Resolve(s *Schema) (*Schema, bool) {
	for depth := 0; depth < 32; depth++ {
		switch {
		case s.Ref != "":
			target, ok := d.Components.Schemas[strings.TrimPrefix(s.Ref, schemaRefPrefix)]
			if !ok || !strings.HasPrefix(s.Ref, schemaRefPrefix) {
				return nil, false
			}
			s = target
		case len(s.AllOf) == 1:
			inner, ok := d.Resolve(s.AllOf[0])
			if !ok {
				return nil, false
			}
			merged := *inner
			merged.Nullable = merged.Nullable || s.Nullable
			return &merged, true
		default:
			return s, true
		}
	}
	return nil, false
}

// Conforms checks a decoded JSON value (as encoding/json decodes into any)
// against a schema and returns what is wrong, each line starting with the
// path of the value. An object may hold only the properties its schema
// names, so a field the server writes and the document omits is reported.
func (d *Document) Conforms(s *Schema, value any) []string {
	var problems []string
	d.conforms(s, value, "$", &problems)
	return problems
}

func (d *Document) conforms(s *Schema, value any, at string, problems *[]string) {
	report := func(format string, args ...any) {
		*problems = append(*problems, at+": "+fmt.Sprintf(format, args...))
	}
	s, ok := d.Resolve(s)
	if !ok {
		report("the schema has a reference that does not resolve")
		return
	}
	if value == nil {
		if !s.Nullable && (s.Type != "" || len(s.Enum) > 0 || len(s.OneOf) > 0 || len(s.AnyOf) > 0) {
			report("null where the schema is not nullable")
		}
		return
	}

	if alternatives := append(append([]*Schema{}, s.OneOf...), s.AnyOf...); len(alternatives) > 0 {
		for _, alternative := range alternatives {
			if len(d.Conforms(alternative, value)) == 0 {
				return
			}
		}
		report("the value is none of the %d alternatives of the schema", len(alternatives))
		return
	}

	switch s.Type {
	case "":
		return // anything
	case "string":
		text, isString := value.(string)
		if !isString {
			report("%T where a string is expected", value)
			return
		}
		if len(s.Enum) > 0 && !contains(s.Enum, text) {
			report("%q is not one of %s", text, strings.Join(s.Enum, ", "))
		}
		switch s.Format {
		case "uuid":
			if _, err := uuid.Parse(text); err != nil {
				report("%q is not a UUID", text)
			}
		case "date-time":
			if _, err := time.Parse(time.RFC3339, text); err != nil {
				report("%q is not an RFC 3339 time", text)
			}
		}
	case "boolean":
		if _, isBool := value.(bool); !isBool {
			report("%T where a boolean is expected", value)
		}
	case "integer", "number":
		number, isNumber := value.(float64)
		if !isNumber {
			report("%T where a number is expected", value)
		} else if s.Type == "integer" && number != float64(int64(number)) {
			report("%v is not a whole number", number)
		}
	case "array":
		items, isArray := value.([]any)
		if !isArray {
			report("%T where an array is expected", value)
			return
		}
		for i, item := range items {
			d.conforms(s.Items, item, fmt.Sprintf("%s[%d]", at, i), problems)
		}
	case "object":
		object, isObject := value.(map[string]any)
		if !isObject {
			report("%T where an object is expected", value)
			return
		}
		for _, name := range s.Required {
			if _, present := object[name]; !present {
				report("%s is required and missing", name)
			}
		}
		names := make([]string, 0, len(object))
		for name := range object {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			switch property, known := s.Properties[name]; {
			case known:
				d.conforms(property, object[name], at+"."+name, problems)
			case s.AdditionalProperties != nil:
				d.conforms(s.AdditionalProperties, object[name], at+"."+name, problems)
			default:
				report("%s is not in the schema", name)
			}
		}
	default:
		report("the schema has the unknown type %q", s.Type)
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

var (
	httpMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}
	schemaTypes = []string{"string", "number", "integer", "boolean", "array", "object"}
)

// Check reads a document as plain JSON, the way a client would, and returns
// what makes it invalid OpenAPI 3.0: missing required fields, a path
// parameter that is not declared (or declared and not in the path), an
// operation without responses, a duplicate operationId, a schema type that
// does not exist, a required property that is not a property, a security
// requirement naming no scheme, a $ref with siblings, and any $ref that does
// not resolve. It is not a full validator; it covers the constructs this
// package writes.
func Check(raw []byte) []string {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return []string{"not JSON: " + err.Error()}
	}
	c := &checker{doc: doc}

	if version, _ := doc["openapi"].(string); !strings.HasPrefix(version, "3.0.") {
		c.report("openapi", "is %q, want 3.0.x", doc["openapi"])
	}
	info := c.object(doc, "info", "")
	for _, field := range []string{"title", "version"} {
		if text, _ := info[field].(string); text == "" {
			c.report("info."+field, "is required")
		}
	}

	components := c.object(doc, "components", "")
	schemes, _ := components["securitySchemes"].(map[string]any)

	paths := c.object(doc, "paths", "")
	operationIDs := map[string]string{}
	for path, rawItem := range paths {
		at := "paths." + path
		if !strings.HasPrefix(path, "/") {
			c.report(at, "a path starts with /")
		}
		item, _ := rawItem.(map[string]any)
		inPath := map[string]bool{}
		for _, match := range pathParam.FindAllStringSubmatch(path, -1) {
			inPath[match[1]] = true
		}
		for method, rawOp := range item {
			opAt := at + "." + method
			if !contains(httpMethods, method) {
				c.report(opAt, "is not an HTTP method")
				continue
			}
			op, _ := rawOp.(map[string]any)
			if id, _ := op["operationId"].(string); id != "" {
				if other, taken := operationIDs[id]; taken {
					c.report(opAt, "operationId %s is also that of %s", id, other)
				}
				operationIDs[id] = opAt
			}
			if responses, _ := op["responses"].(map[string]any); len(responses) == 0 {
				c.report(opAt, "has no responses")
			}

			declared := map[string]bool{}
			seen := map[string]bool{}
			parameters, _ := op["parameters"].([]any)
			for i, rawParam := range parameters {
				paramAt := fmt.Sprintf("%s.parameters[%d]", opAt, i)
				param, _ := rawParam.(map[string]any)
				name, _ := param["name"].(string)
				in, _ := param["in"].(string)
				if name == "" || !contains([]string{"path", "query", "header", "cookie"}, in) {
					c.report(paramAt, "needs a name and an in of path, query, header or cookie")
				}
				if seen[in+" "+name] {
					c.report(paramAt, "%s parameter %s is declared twice", in, name)
				}
				seen[in+" "+name] = true
				if _, hasSchema := param["schema"].(map[string]any); !hasSchema {
					c.report(paramAt, "has no schema")
				}
				if in == "path" {
					declared[name] = true
					if required, _ := param["required"].(bool); !required {
						c.report(paramAt, "a path parameter is required")
					}
					if !inPath[name] {
						c.report(paramAt, "path parameter %s is not in the path", name)
					}
				}
			}
			for name := range inPath {
				if !declared[name] {
					c.report(opAt, "path parameter %s is not declared", name)
				}
			}

			requirements, _ := op["security"].([]any)
			for _, rawRequirement := range requirements {
				requirement, _ := rawRequirement.(map[string]any)
				for scheme := range requirement {
					if _, known := schemes[scheme]; !known {
						c.report(opAt, "security names the scheme %s, which is not defined", scheme)
					}
				}
			}
		}
	}

	c.walk(doc, "")
	sort.Strings(c.problems)
	return c.problems
}

type checker struct {
	doc      map[string]any
	problems []string
}

func (c *checker) report(at, format string, args ...any) {
	c.problems = append(c.problems, at+": "+fmt.Sprintf(format, args...))
}

func (c *checker) object(parent map[string]any, name, at string) map[string]any {
	object, ok := parent[name].(map[string]any)
	if !ok {
		c.report(at+name, "is required and must be an object")
	}
	return object
}

// walk visits every value of the document. It resolves each $ref and checks
// each schema-shaped object it passes.
func (c *checker) walk(value any, at string) {
	switch v := value.(type) {
	case []any:
		for i, item := range v {
			c.walk(item, fmt.Sprintf("%s[%d]", at, i))
		}
	case map[string]any:
		if ref, isRef := v["$ref"].(string); isRef {
			if len(v) > 1 {
				c.report(at, "a $ref has siblings, which OpenAPI 3.0 ignores")
			}
			if !c.resolves(ref) {
				c.report(at, "$ref %s does not resolve", ref)
			}
		}
		if kind, hasType := v["type"].(string); hasType && isSchemaPosition(at) && !contains(schemaTypes, kind) {
			c.report(at, "type %q is not a JSON Schema type", kind)
		}
		if required, hasRequired := v["required"].([]any); hasRequired {
			properties, _ := v["properties"].(map[string]any)
			for _, name := range required {
				if _, known := properties[fmt.Sprint(name)]; !known {
					c.report(at, "required names %v, which is not a property", name)
				}
			}
		}
		if kind, _ := v["type"].(string); kind == "array" && isSchemaPosition(at) {
			if _, hasItems := v["items"].(map[string]any); !hasItems {
				c.report(at, "an array schema needs items")
			}
		}
		for key, child := range v {
			c.walk(child, at+"."+key)
		}
	}
}

// isSchemaPosition reports whether the object at this path is a schema. A
// security scheme also has a "type", and it is not a schema's.
func isSchemaPosition(at string) bool {
	return !strings.Contains(at, ".securitySchemes.")
}

// resolves follows a local JSON pointer such as #/components/schemas/Ticket.
func (c *checker) resolves(ref string) bool {
	pointer, local := strings.CutPrefix(ref, "#/")
	if !local {
		return false
	}
	var current any = c.doc
	for _, token := range strings.Split(pointer, "/") {
		token = strings.NewReplacer("~1", "/", "~0", "~").Replace(token)
		object, isObject := current.(map[string]any)
		if !isObject {
			return false
		}
		next, found := object[token]
		if !found {
			return false
		}
		current = next
	}
	return true
}
