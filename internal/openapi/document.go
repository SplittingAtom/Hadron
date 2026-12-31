package openapi

import (
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Version is the OpenAPI version the document declares.
const Version = "3.0.3"

// KeyScheme is the name of the API key scheme in the document.
const KeyScheme = "ApiKey"

// SessionScheme is the name of the web UI's session in the document.
const SessionScheme = "Session"

// AccessExtension is the operation field that says who may call it. The
// security requirement beside it can only say "a key" or "no key"; this says
// which of these rules applies.
const AccessExtension = "x-hadron-access"

// Access is who may call an operation.
type Access string

const (
	// AccessPublic is served to anyone, whatever the server's settings.
	AccessPublic Access = "public"
	// AccessOpen is served without a key unless the server requires sign-in,
	// which demands a session or any key.
	AccessOpen Access = "open"
	// AccessRead is that, and also demands a key of the project of a server
	// that runs with REQUIRE_API_KEY=true.
	AccessRead Access = "read"
	// AccessWrite needs a valid key, or a same-origin request from the
	// bundled web UI, in which somebody must be signed in where the server
	// requires it.
	AccessWrite Access = "write"
	// AccessOwner needs an owner key of the project. An agent key and the
	// web UI are refused with 403 OWNER_KEY_REQUIRED.
	AccessOwner Access = "owner"
	// AccessPerson needs somebody signed in to the web UI. No key does.
	AccessPerson Access = "person"
	// AccessProvisioning needs a provisioning key. Nothing else does.
	AccessProvisioning Access = "provisioning"
)

// Document is an OpenAPI 3.0 document.
type Document struct {
	OpenAPI    string              `json:"openapi"`
	Info       Info                `json:"info"`
	Servers    []Server            `json:"servers"`
	Paths      map[string]PathItem `json:"paths"`
	Components Components          `json:"components"`
}

type Info struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
	Commit      string `json:"x-commit,omitempty"`
}

type Server struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

// PathItem holds the operations of one path by lower-case method.
type PathItem map[string]*OperationObject

type OperationObject struct {
	OperationID string                `json:"operationId,omitempty"`
	Summary     string                `json:"summary,omitempty"`
	Description string                `json:"description,omitempty"`
	Tags        []string              `json:"tags,omitempty"`
	Parameters  []*Parameter          `json:"parameters,omitempty"`
	RequestBody *RequestBody          `json:"requestBody,omitempty"`
	Responses   map[string]*Response  `json:"responses"`
	Security    []map[string][]string `json:"security"`
	Access      Access                `json:"x-hadron-access"`
}

type Parameter struct {
	Name        string  `json:"name"`
	In          string  `json:"in"`
	Description string  `json:"description,omitempty"`
	Required    bool    `json:"required,omitempty"`
	Style       string  `json:"style,omitempty"`
	Explode     *bool   `json:"explode,omitempty"`
	Schema      *Schema `json:"schema"`
}

type RequestBody struct {
	Required bool                  `json:"required"`
	Content  map[string]*MediaType `json:"content"`
}

type MediaType struct {
	Schema *Schema `json:"schema"`
}

type Response struct {
	Ref         string                `json:"$ref,omitempty"`
	Description string                `json:"description,omitempty"`
	Content     map[string]*MediaType `json:"content,omitempty"`
}

type Components struct {
	Schemas         map[string]*Schema         `json:"schemas"`
	Responses       map[string]*Response       `json:"responses"`
	SecuritySchemes map[string]*SecurityScheme `json:"securitySchemes"`
}

// SecurityScheme is a security scheme object.
type SecurityScheme struct {
	Type        string `json:"type"`
	In          string `json:"in"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Param describes a query or header parameter by the Go type of its value.
type Param struct {
	Name        string
	Description string
	Required    bool
	// Type is the type of one value; nil means a string.
	Type reflect.Type
	// List says the parameter takes several values separated by commas.
	List bool
	// Enum lists the values of a parameter whose type is a plain string.
	Enum []string
	// Min and Max bound an integer parameter. Max is 0 for no bounds.
	Min, Max int
}

// Media is a response body that is not the JSON envelope.
type Media struct {
	ContentType string
	Schema      *Schema
}

// Operation is one route and what it takes and returns. Types are the Go
// types the handler decodes and encodes.
type Operation struct {
	Method string
	// Path is the route with parameters in braces: /api/v1/projects/{slug}.
	Path        string
	ID          string
	Summary     string
	Description string
	Tag         string
	Access      Access
	Query       []Param
	Headers     []Param
	// Body is the struct the request body is decoded into, or nil.
	// OptionalBody says the request may come without one.
	Body         reflect.Type
	OptionalBody bool
	// Success is the status of a successful call. AlsoSuccess are further
	// success statuses with the same body.
	Success     int
	AlsoSuccess []int
	// Data is the type under "data" in the response envelope. With Paginated
	// it is the type of one item of the list.
	Data      reflect.Type
	Paginated bool
	// Media are the bodies a success can have besides the envelope.
	Media []Media
	// Errors are the error statuses the operation answers with.
	Errors []int
}

// ErrorCode is one value of error.code.
type ErrorCode struct {
	Code    string
	Status  int
	Meaning string
}

// Config is what the document says that no single operation does.
type Config struct {
	Title       string
	Description string
	Version     string
	Commit      string
	// Meta, Error and Pagination are the structs written as the envelope's
	// meta, its error, and the pagination of a list.
	Meta, Error, Pagination reflect.Type
	// ErrorCodes are the values error.code takes.
	ErrorCodes []ErrorCode
	// PathParams describes path parameters by name.
	PathParams map[string]string
	// Custom is handed to the reflector: see Reflector.Custom.
	Custom map[reflect.Type]func(fields *Schema) *Schema
	// Variants is handed to the reflector: see Reflector.Variants.
	Variants map[reflect.Type][]reflect.Type
}

const errorResponse = "Error"

var pathParam = regexp.MustCompile(`\{([^}]+)\}`)

// TypeOf returns the reflect.Type of T, for naming a type in an Operation.
func TypeOf[T any]() reflect.Type {
	return reflect.TypeOf((*T)(nil)).Elem()
}

// Build assembles the document. The reflector is returned so the caller can
// ask what it could not represent.
func Build(cfg Config, operations []Operation) (*Document, *Reflector) {
	r := NewReflector()
	r.Custom = cfg.Custom
	r.Variants = cfg.Variants
	doc := &Document{
		OpenAPI: Version,
		Info:    Info{Title: cfg.Title, Description: cfg.Description, Version: cfg.Version, Commit: cfg.Commit},
		Servers: []Server{{URL: "/", Description: "The Hadron server that served this document"}},
		Paths:   map[string]PathItem{},
	}

	meta := r.Response(cfg.Meta)
	errorSchema := r.Response(cfg.Error)
	pagination := r.Response(cfg.Pagination)
	describeErrorCodes(r, errorSchema, cfg.ErrorCodes)

	doc.Components = Components{
		Schemas: r.Schemas(),
		Responses: map[string]*Response{
			errorResponse: {
				Description: "The request was refused or failed. error.code says which way; error.message says what to fix.",
				Content: map[string]*MediaType{"application/json": {Schema: &Schema{
					Type:       "object",
					Required:   []string{"error", "meta"},
					Properties: map[string]*Schema{"error": errorSchema, "meta": meta},
				}}},
			},
		},
		SecuritySchemes: map[string]*SecurityScheme{
			KeyScheme: {
				Type: "apiKey", In: "header", Name: "X-API-Key",
				Description: "A project API key. It is the only credential the server reads: one sent in any other header, such as Authorization, is refused with 401.",
			},
			SessionScheme: {
				Type: "apiKey", In: "cookie", Name: "hadron_session",
				Description: "Somebody signed in to the web UI. Over https the cookie's name starts with __Host-. A change also needs the header X-Hadron-Session and must come from Hadron's own pages.",
			},
		},
	}

	for _, op := range operations {
		object := &OperationObject{
			OperationID: op.ID,
			Summary:     op.Summary,
			Description: op.Description,
			Access:      op.Access,
			Security:    security(op.Access),
			Responses:   map[string]*Response{},
		}
		if op.Tag != "" {
			object.Tags = []string{op.Tag}
		}

		for _, match := range pathParam.FindAllStringSubmatch(op.Path, -1) {
			object.Parameters = append(object.Parameters, &Parameter{
				Name: match[1], In: "path", Required: true,
				Description: cfg.PathParams[match[1]],
				Schema:      &Schema{Type: "string"},
			})
		}
		for _, p := range op.Query {
			object.Parameters = append(object.Parameters, parameter(r, p, "query"))
		}
		for _, p := range op.Headers {
			object.Parameters = append(object.Parameters, parameter(r, p, "header"))
		}

		if op.Body != nil {
			object.RequestBody = &RequestBody{
				Required: !op.OptionalBody,
				Content:  map[string]*MediaType{"application/json": {Schema: r.Request(op.Body)}},
			}
		}

		success := &Response{Description: http.StatusText(op.Success)}
		if op.Data != nil {
			data := r.Response(op.Data)
			if op.Paginated {
				data = &Schema{
					Type:       "object",
					Required:   []string{"items", "pagination"},
					Properties: map[string]*Schema{"items": {Type: "array", Items: data}, "pagination": pagination},
				}
			}
			success.Content = map[string]*MediaType{"application/json": {Schema: &Schema{
				Type:       "object",
				Required:   []string{"data", "meta"},
				Properties: map[string]*Schema{"data": data, "meta": meta},
			}}}
		}
		for _, media := range op.Media {
			if success.Content == nil {
				success.Content = map[string]*MediaType{}
			}
			success.Content[media.ContentType] = &MediaType{Schema: media.Schema}
		}
		for _, status := range append([]int{op.Success}, op.AlsoSuccess...) {
			answer := *success
			answer.Description = http.StatusText(status)
			object.Responses[strconv.Itoa(status)] = &answer
		}
		for _, status := range op.Errors {
			object.Responses[strconv.Itoa(status)] = &Response{Ref: "#/components/responses/" + errorResponse}
		}
		object.Responses["default"] = &Response{Ref: "#/components/responses/" + errorResponse}

		if doc.Paths[op.Path] == nil {
			doc.Paths[op.Path] = PathItem{}
		}
		doc.Paths[op.Path][strings.ToLower(op.Method)] = object
	}
	return doc, r
}

// describeErrorCodes puts the list of codes on the error's "code" property.
func describeErrorCodes(r *Reflector, errorSchema *Schema, codes []ErrorCode) {
	object := r.Schemas()[strings.TrimPrefix(errorSchema.Ref, schemaRefPrefix)]
	if object == nil || object.Properties["code"] == nil {
		r.problem("the error type has no code field to list the error codes on")
		return
	}
	sorted := append([]ErrorCode(nil), codes...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Code < sorted[j].Code })
	var text strings.Builder
	text.WriteString("What went wrong, as a stable name:")
	code := &Schema{Type: "string"}
	for _, c := range sorted {
		code.Enum = append(code.Enum, c.Code)
		text.WriteString("\n- `" + c.Code + "` (" + strconv.Itoa(c.Status) + "): " + c.Meaning)
	}
	code.Description = text.String()
	object.Properties["code"] = code
}

func security(access Access) []map[string][]string {
	key := map[string][]string{KeyScheme: {}}
	switch access {
	case AccessPublic:
		return []map[string][]string{}
	case AccessOpen, AccessRead:
		return []map[string][]string{{}, key}
	case AccessPerson:
		return []map[string][]string{{SessionScheme: {}}}
	}
	return []map[string][]string{key}
}

func parameter(r *Reflector, p Param, in string) *Parameter {
	schema := &Schema{Type: "string"}
	if p.Type != nil {
		schema = r.Value(p.Type)
	}
	if len(p.Enum) > 0 {
		schema = &Schema{Type: "string", Enum: p.Enum}
	}
	if p.Max > 0 {
		lowest, highest := p.Min, p.Max
		schema = &Schema{Type: "integer", Minimum: &lowest, Maximum: &highest}
	}
	out := &Parameter{Name: p.Name, In: in, Description: p.Description, Required: p.Required, Schema: schema}
	if p.List {
		// Comma-separated values: status=done,cancelled.
		explode := false
		out.Schema = &Schema{Type: "array", Items: schema}
		out.Style = "form"
		if in == "header" {
			out.Style = "simple"
		}
		out.Explode = &explode
	}
	return out
}
