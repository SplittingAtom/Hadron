package openapi

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type colour string

func (colour) EnumValues() []string { return []string{"red", "green"} }

type shade string // a named string with no value list

type empty string

func (empty) EnumValues() []string { return nil }

type base struct {
	ID      uuid.UUID `json:"id"`
	Created time.Time `json:"created_at"`
	Name    string    `json:"name"`
}

type widget struct {
	base
	Name     string            `json:"name,omitempty"` // shadows base.Name
	Colour   colour            `json:"colour"`
	Shade    shade             `json:"shade,omitempty"`
	Tags     []string          `json:"tags"`
	Counts   map[string]int    `json:"counts,omitempty"`
	Parent   *widget           `json:"parent,omitempty"`
	Owner    *string           `json:"owner"`
	Extra    any               `json:"extra,omitempty"`
	Raw      json.RawMessage   `json:"raw,omitempty"`
	Blob     []byte            `json:"blob,omitempty"`
	Size     int64             `json:"size"`
	Ratio    float64           `json:"ratio"`
	On       bool              `json:"on"`
	Hidden   string            `json:"-"`
	private  string            //nolint:unused
	Inline   struct{ A int }   `json:"inline"`
	Nested   *part             `json:"nested"`
	ByColour map[colour]string `json:"by_colour,omitempty"`
}

type part struct {
	Label string `json:"label" doc:"What it is called."`
}

type widgetRequest struct {
	Name   string  `json:"name" openapi:"required"`
	Colour *colour `json:"colour,omitempty" openapi:"nullable" doc:"null clears it."`
	Part   part    `json:"part"`
	Size   int     `json:"size"`
}

type untagged struct {
	Loose string
}

type badMap struct {
	ByNumber map[int]string `json:"by_number"`
	Channel  chan int       `json:"channel"`
	Nothing  empty          `json:"nothing"`
}

func TestReflectorResponse(t *testing.T) {
	r := NewReflector()
	ref := r.Response(reflect.TypeOf(&widget{}))
	if ref.Ref != "#/components/schemas/Openapiwidget" {
		t.Fatalf("ref = %q", ref.Ref)
	}
	s := r.Schemas()["Openapiwidget"]
	if s == nil || s.Type != "object" {
		t.Fatalf("schema = %+v", s)
	}

	// Written always: required. Written only when set: not required.
	if got := strings.Join(s.Required, ","); got != "colour,created_at,id,inline,nested,on,owner,ratio,size,tags" {
		t.Errorf("required = %s", got)
	}
	for name, want := range map[string]Schema{
		"id":         {Type: "string", Format: "uuid"},
		"created_at": {Type: "string", Format: "date-time"},
		"name":       {Type: "string"},
		"shade":      {Type: "string"},
		"size":       {Type: "integer", Format: "int64"},
		"ratio":      {Type: "number"},
		"on":         {Type: "boolean"},
		"extra":      {},
		"raw":        {},
		"blob":       {Type: "string", Format: "byte"},
		"owner":      {Type: "string", Nullable: true},
	} {
		got := s.Properties[name]
		if got == nil || !reflect.DeepEqual(*got, want) {
			t.Errorf("%s = %+v, want %+v", name, got, want)
		}
	}
	if _, has := s.Properties["Hidden"]; has || s.Properties["-"] != nil || s.Properties["private"] != nil {
		t.Errorf("a hidden field is in the schema: %v", s.Properties)
	}
	if tags := s.Properties["tags"]; tags.Type != "array" || !tags.Nullable || tags.Items.Type != "string" {
		t.Errorf("tags = %+v", tags)
	}
	if counts := s.Properties["counts"]; counts.Type != "object" || counts.Nullable || counts.AdditionalProperties.Type != "integer" {
		t.Errorf("counts = %+v", counts)
	}
	// A reference takes no siblings: nullable wraps it.
	if nested := s.Properties["nested"]; !nested.Nullable || nested.Ref != "" || len(nested.AllOf) != 1 || nested.AllOf[0].Ref != "#/components/schemas/Openapipart" {
		t.Errorf("nested = %+v", nested)
	}
	// A type that contains itself ends in a reference.
	if parent := s.Properties["parent"]; parent.Ref != "#/components/schemas/Openapiwidget" {
		t.Errorf("parent = %+v", parent)
	}
	if inline := s.Properties["inline"]; inline.Type != "object" || inline.Properties["A"] == nil {
		t.Errorf("inline = %+v", inline)
	}
	if colourRef := s.Properties["colour"]; colourRef.Ref != "#/components/schemas/Openapicolour" {
		t.Errorf("colour = %+v", colourRef)
	}
	if enum := r.Schemas()["Openapicolour"]; enum == nil || enum.Type != "string" || strings.Join(enum.Enum, ",") != "red,green" {
		t.Errorf("the enum component = %+v", enum)
	}
	if label := r.Schemas()["Openapipart"].Properties["label"]; label.Description != "What it is called." {
		t.Errorf("label = %+v", label)
	}

	if len(r.UnlistedStrings) != 1 || r.UnlistedStrings[0] != "openapi.shade" {
		t.Errorf("unlisted strings = %v", r.UnlistedStrings)
	}
	// The anonymous struct's field has no json tag.
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "has no json tag") {
		t.Errorf("problems = %v", r.Problems)
	}
}

func TestReflectorRequest(t *testing.T) {
	r := NewReflector()
	if ref := r.Request(reflect.TypeOf(widgetRequest{})); ref.Ref != "#/components/schemas/OpenapiwidgetRequest" {
		t.Fatalf("ref = %q", ref.Ref)
	}
	s := r.Schemas()["OpenapiwidgetRequest"]
	// Only what the tag marks is required, whatever omitempty says.
	if got := strings.Join(s.Required, ","); got != "name" {
		t.Errorf("required = %s", got)
	}
	colourField := s.Properties["colour"]
	if !colourField.Nullable || colourField.Description != "null clears it." || colourField.AllOf[0].Ref != "#/components/schemas/Openapicolour" {
		t.Errorf("colour = %+v", colourField)
	}
	// The same struct read as a request and as a response is two components.
	if part := s.Properties["part"]; part.Ref != "#/components/schemas/OpenapipartInput" {
		t.Errorf("part = %+v", part)
	}
	r.Response(reflect.TypeOf(part{}))
	input, output := r.Schemas()["OpenapipartInput"], r.Schemas()["Openapipart"]
	if input == nil || output == nil || len(input.Required) != 0 || strings.Join(output.Required, ",") != "label" {
		t.Errorf("part as a request = %+v, as a response = %+v", input, output)
	}
	if len(r.Problems) != 0 {
		t.Errorf("problems = %v", r.Problems)
	}
}

func TestReflectorReportsWhatItCannotRepresent(t *testing.T) {
	r := NewReflector()
	r.Response(reflect.TypeOf(badMap{}))
	r.Response(reflect.TypeOf(untagged{}))
	text := strings.Join(r.Problems, "\n")
	for _, want := range []string{"map key that is not a string", "kind chan has no JSON Schema", "EnumValues is empty", "untagged.Loose has no json tag"} {
		if !strings.Contains(text, want) {
			t.Errorf("no problem about %q in:\n%s", want, text)
		}
	}
	if r.Schemas()["Openapiuntagged"].Properties["Loose"] == nil {
		t.Error("an untagged field is not under its Go name")
	}

	// Two types that would share a component name.
	type base struct{} //nolint:unused
	clash := NewReflector()
	clash.Response(reflect.TypeOf(widget{}.base))
	clash.Response(reflect.TypeOf(base{}))
	if len(clash.Problems) != 1 || !strings.Contains(clash.Problems[0], "component Openapibase is both") {
		t.Errorf("problems = %v", clash.Problems)
	}
}

func TestComponentName(t *testing.T) {
	if got := componentName(reflect.TypeOf(uuid.UUID{}), false); got != "UuidUUID" {
		t.Errorf("name = %s", got)
	}
	if got := componentName(reflect.TypeOf(http.Client{}), true); got != "HttpClientInput" {
		t.Errorf("name = %s", got)
	}
	if got := componentName(TypeOf[Media](), false); got != "OpenapiMedia" {
		t.Errorf("name = %s", got)
	}
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type metaBody struct {
	RequestID string `json:"request_id"`
}

type pageBody struct {
	Total int `json:"total"`
}

func testConfig() Config {
	return Config{
		Title: "Test API", Version: "v1.2.3", Commit: "abc",
		Meta: TypeOf[metaBody](), Error: TypeOf[errorBody](), Pagination: TypeOf[pageBody](),
		ErrorCodes: []ErrorCode{
			{Code: "NOT_FOUND", Status: 404, Meaning: "No such thing."},
			{Code: "BAD_REQUEST", Status: 400, Meaning: "Cannot be used."},
		},
		PathParams: map[string]string{"id": "The widget."},
	}
}

func testOperations() []Operation {
	return []Operation{
		{
			Method: "GET", Path: "/api/v1/widgets", ID: "widgetList", Summary: "List", Tag: "widgets", Access: AccessRead,
			Query: []Param{
				{Name: "colour", Type: TypeOf[colour](), List: true},
				{Name: "order", Enum: []string{"asc", "desc"}},
				{Name: "page", Type: TypeOf[int]()},
				{Name: "q", Required: true, Description: "Text."},
			},
			Success: 200, Data: TypeOf[part](), Paginated: true, Errors: []int{400, 401},
		},
		{
			Method: "POST", Path: "/api/v1/widgets", ID: "widgetCreate", Access: AccessWrite,
			Headers: []Param{{Name: "Idempotency-Key"}, {Name: "X-Labels", List: true}},
			Body:    TypeOf[widgetRequest](), Success: 201, AlsoSuccess: []int{200}, Data: TypeOf[part](), Errors: []int{400},
		},
		{Method: "GET", Path: "/api/v1/widgets/next", ID: "widgetNext", Access: AccessPublic, Success: 200, Data: TypeOf[part]()},
		{Method: "GET", Path: "/api/v1/widgets/{id}", ID: "widgetGet", Access: AccessPublic, Success: 200, Data: TypeOf[part](),
			Media: []Media{{ContentType: "text/markdown", Schema: &Schema{Type: "string"}}}},
		{Method: "DELETE", Path: "/api/v1/widgets/{id}", ID: "widgetDelete", Access: AccessOwner, Success: 204},
		{Method: "GET", Path: "/api/v1/export", ID: "export", Access: AccessPublic, Success: 200,
			Media: []Media{{ContentType: "text/csv", Schema: &Schema{Type: "string"}}}},
	}
}

func TestBuild(t *testing.T) {
	doc, r := Build(testConfig(), testOperations())
	if len(r.Problems) != 0 {
		t.Fatalf("problems = %v", r.Problems)
	}
	if doc.OpenAPI != "3.0.3" || doc.Info.Version != "v1.2.3" || doc.Info.Commit != "abc" || doc.Info.Title != "Test API" {
		t.Errorf("header = %s %+v", doc.OpenAPI, doc.Info)
	}
	if len(doc.Paths) != 4 || len(doc.Paths["/api/v1/widgets"]) != 2 {
		t.Fatalf("paths = %v", doc.Paths)
	}

	list := doc.Paths["/api/v1/widgets"]["get"]
	if list.OperationID != "widgetList" || list.Summary != "List" || list.Tags[0] != "widgets" || list.Access != AccessRead {
		t.Errorf("list = %+v", list)
	}
	// Reads take a key or none; writes and owner actions take a key; a
	// public route takes none.
	if len(list.Security) != 2 || len(list.Security[0]) != 0 || list.Security[1][KeyScheme] == nil {
		t.Errorf("read security = %v", list.Security)
	}
	create := doc.Paths["/api/v1/widgets"]["post"]
	if len(create.Security) != 1 || create.Security[0][KeyScheme] == nil {
		t.Errorf("write security = %v", create.Security)
	}
	if next := doc.Paths["/api/v1/widgets/next"]["get"]; next.Security == nil || len(next.Security) != 0 || len(next.Tags) != 0 {
		t.Errorf("public security = %v, tags = %v", next.Security, next.Tags)
	}

	params := map[string]*Parameter{}
	for _, p := range list.Parameters {
		params[p.In+" "+p.Name] = p
	}
	if c := params["query colour"]; c.Schema.Type != "array" || c.Schema.Items.Ref != "#/components/schemas/Openapicolour" ||
		c.Style != "form" || c.Explode == nil || *c.Explode {
		t.Errorf("colour = %+v", c)
	}
	if o := params["query order"]; strings.Join(o.Schema.Enum, ",") != "asc,desc" || o.Required {
		t.Errorf("order = %+v", o)
	}
	if p := params["query page"]; p.Schema.Type != "integer" {
		t.Errorf("page = %+v", p.Schema)
	}
	if q := params["query q"]; !q.Required || q.Description != "Text." || q.Schema.Type != "string" {
		t.Errorf("q = %+v", q)
	}
	if labels := create.Parameters[1]; labels.In != "header" || labels.Style != "simple" {
		t.Errorf("header list = %+v", labels)
	}

	// The list envelope.
	body := list.Responses["200"].Content["application/json"].Schema
	data := body.Properties["data"]
	if strings.Join(body.Required, ",") != "data,meta" || body.Properties["meta"].Ref != "#/components/schemas/OpenapimetaBody" ||
		data.Properties["items"].Items.Ref != "#/components/schemas/Openapipart" ||
		data.Properties["pagination"].Ref != "#/components/schemas/OpenapipageBody" {
		t.Errorf("list body = %+v", body)
	}
	for _, status := range []string{"400", "401", "default"} {
		if got := list.Responses[status]; got == nil || got.Ref != "#/components/responses/Error" {
			t.Errorf("list response %s = %+v", status, got)
		}
	}

	if create.RequestBody == nil || !create.RequestBody.Required ||
		create.RequestBody.Content["application/json"].Schema.Ref != "#/components/schemas/OpenapiwidgetRequest" {
		t.Errorf("request body = %+v", create.RequestBody)
	}
	if create.Responses["201"].Description != "Created" || create.Responses["200"].Description != "OK" ||
		create.Responses["200"].Content["application/json"].Schema.Properties["data"].Ref != "#/components/schemas/Openapipart" {
		t.Errorf("create responses = %+v", create.Responses)
	}

	get := doc.Paths["/api/v1/widgets/{id}"]["get"]
	if p := get.Parameters[0]; p.Name != "id" || p.In != "path" || !p.Required || p.Description != "The widget." {
		t.Errorf("path parameter = %+v", p)
	}
	if content := get.Responses["200"].Content; content["text/markdown"] == nil || content["application/json"] == nil {
		t.Errorf("get content = %v", content)
	}
	if del := doc.Paths["/api/v1/widgets/{id}"]["delete"]; del.Responses["204"] == nil || len(del.Responses["204"].Content) != 0 || del.Access != AccessOwner {
		t.Errorf("delete = %+v", del)
	}
	if export := doc.Paths["/api/v1/export"]["get"].Responses["200"].Content; len(export) != 1 || export["text/csv"] == nil {
		t.Errorf("export content = %v", export)
	}

	// The error codes are on error.code, in order, each explained.
	code := doc.Components.Schemas["OpenapierrorBody"].Properties["code"]
	if strings.Join(code.Enum, ",") != "BAD_REQUEST,NOT_FOUND" || !strings.Contains(code.Description, "`NOT_FOUND` (404): No such thing.") {
		t.Errorf("code = %+v", code)
	}
	if scheme := doc.Components.SecuritySchemes[KeyScheme]; scheme.Type != "apiKey" || scheme.In != "header" || scheme.Name != "X-API-Key" {
		t.Errorf("scheme = %+v", scheme)
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if problems := Check(raw); len(problems) != 0 {
		t.Errorf("the built document is not valid:\n%s", strings.Join(problems, "\n"))
	}
}

func TestBuildWithAnErrorTypeThatHasNoCode(t *testing.T) {
	cfg := testConfig()
	cfg.Error = TypeOf[metaBody]()
	_, r := Build(cfg, nil)
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "no code field") {
		t.Errorf("problems = %v", r.Problems)
	}
}

func TestFind(t *testing.T) {
	doc, _ := Build(testConfig(), testOperations())
	for _, c := range []struct{ method, path, want string }{
		{"GET", "/api/v1/widgets", "/api/v1/widgets"},
		{"get", "/api/v1/widgets/", "/api/v1/widgets"},
		{"GET", "/api/v1/widgets/next", "/api/v1/widgets/next"},
		{"GET", "/api/v1/widgets/W-1", "/api/v1/widgets/{id}"},
		{"GET", "/api/v1/widgets/{anything}", "/api/v1/widgets/{id}"},
		{"DELETE", "/api/v1/widgets/next", "/api/v1/widgets/{id}"},
		{"PATCH", "/api/v1/widgets/W-1", ""},
		{"GET", "/api/v1/widgets/W-1/parts", ""},
		{"GET", "/elsewhere", ""},
	} {
		template, op := doc.Find(c.method, c.path)
		if template != c.want || (op == nil) != (c.want == "") {
			t.Errorf("Find(%s %s) = %q, want %q", c.method, c.path, template, c.want)
		}
	}
	// Among templates that both match, the literal segment wins whichever
	// order they are met in.
	if !moreSpecific("/a/next", "/a/{id}") || moreSpecific("/a/{id}", "/a/next") || !moreSpecific("/a/{b}", "/a/{c}") {
		t.Error("moreSpecific does not prefer the literal segment")
	}
}

func TestConforms(t *testing.T) {
	doc, r := Build(testConfig(), nil)
	schema := r.Response(TypeOf[widget]())

	valid := map[string]any{
		"id": "11111111-1111-4111-8111-111111111111", "created_at": "2026-01-31T09:00:00Z",
		"colour": "red", "tags": nil, "owner": nil, "size": 3.0, "ratio": 0.5, "on": true,
		"inline": map[string]any{"A": 1.0}, "nested": map[string]any{"label": "x"},
		"counts": map[string]any{"a": 1.0}, "extra": []any{1.0, "two"},
		"parent": map[string]any{
			"id": "22222222-2222-4222-8222-222222222222", "created_at": "2026-01-31T09:00:00+02:00",
			"colour": "green", "tags": []any{"a"}, "owner": "me", "size": 0.0, "ratio": 1.0, "on": false,
			"inline": map[string]any{"A": 0.0}, "nested": nil,
		},
	}
	if problems := doc.Conforms(schema, valid); len(problems) != 0 {
		t.Fatalf("a valid value was refused:\n%s", strings.Join(problems, "\n"))
	}

	change := func(edit func(v map[string]any)) map[string]any {
		raw, _ := json.Marshal(valid)
		var copied map[string]any
		_ = json.Unmarshal(raw, &copied)
		edit(copied)
		return copied
	}
	for want, value := range map[string]any{
		"$: id is required and missing":                    change(func(v map[string]any) { delete(v, "id") }),
		"$: surprise is not in the schema":                 change(func(v map[string]any) { v["surprise"] = 1.0 }),
		`$.id: "nope" is not a UUID`:                       change(func(v map[string]any) { v["id"] = "nope" }),
		`$.created_at: "yesterday" is not an RFC 3339`:     change(func(v map[string]any) { v["created_at"] = "yesterday" }),
		`$.colour: "blue" is not one of red, green`:        change(func(v map[string]any) { v["colour"] = "blue" }),
		"$.colour: null where the schema is not nullable":  change(func(v map[string]any) { v["colour"] = nil }),
		"$.size: 1.5 is not a whole number":                change(func(v map[string]any) { v["size"] = 1.5 }),
		"$.size: string where a number is expected":        change(func(v map[string]any) { v["size"] = "3" }),
		"$.on: string where a boolean is expected":         change(func(v map[string]any) { v["on"] = "yes" }),
		"$.name: float64 where a string is expected":       change(func(v map[string]any) { v["name"] = 1.0 }),
		"$.tags: string where an array is expected":        change(func(v map[string]any) { v["tags"] = "a" }),
		"$.tags[1]: bool where a string is expected":       change(func(v map[string]any) { v["tags"] = []any{"a", true} }),
		"$.counts.a: string where a number is expected":    change(func(v map[string]any) { v["counts"] = map[string]any{"a": "1"} }),
		"$.inline: string where an object is expected":     change(func(v map[string]any) { v["inline"] = "x" }),
		"$.parent.nested.label: float64 where a string is": change(func(v map[string]any) { v["parent"].(map[string]any)["nested"] = map[string]any{"label": 1.0} }),
		"$: string where an object is expected":            "a widget",
	} {
		problems := doc.Conforms(schema, value)
		if len(problems) != 1 || !strings.HasPrefix(problems[0], want) {
			t.Errorf("want the one problem %q, got %v", want, problems)
		}
	}

	if problems := doc.Conforms(&Schema{Ref: "#/components/schemas/Missing"}, 1.0); len(problems) != 1 || !strings.Contains(problems[0], "does not resolve") {
		t.Errorf("a dangling reference: %v", problems)
	}
	if problems := doc.Conforms(&Schema{AllOf: []*Schema{{Ref: "#/elsewhere/Missing"}}}, 1.0); len(problems) != 1 {
		t.Errorf("a dangling reference inside allOf: %v", problems)
	}
	if problems := doc.Conforms(&Schema{Type: "tuple"}, 1.0); len(problems) != 1 || !strings.Contains(problems[0], "unknown type") {
		t.Errorf("an unknown type: %v", problems)
	}
	// The schema that accepts anything accepts null too.
	if problems := doc.Conforms(&Schema{}, nil); len(problems) != 0 {
		t.Errorf("null against the empty schema: %v", problems)
	}
	// A reference that points at itself ends.
	doc.Components.Schemas["Loop"] = &Schema{Ref: "#/components/schemas/Loop"}
	if _, ok := doc.Resolve(&Schema{Ref: "#/components/schemas/Loop"}); ok {
		t.Error("a circular reference resolved")
	}
}

func TestCheck(t *testing.T) {
	if problems := Check([]byte(`not json`)); len(problems) != 1 || !strings.HasPrefix(problems[0], "not JSON") {
		t.Errorf("problems = %v", problems)
	}

	broken := `{
	  "openapi": "2.0",
	  "info": {"title": ""},
	  "paths": {
	    "widgets/{id}": {
	      "get": {
	        "operationId": "same",
	        "parameters": [
	          {"name": "other", "in": "path", "schema": {"type": "string"}},
	          {"name": "q", "in": "query"},
	          {"name": "q", "in": "query", "schema": {"type": "text"}},
	          {"in": "body", "schema": {}}
	        ],
	        "security": [{"Missing": []}],
	        "responses": {"200": {"$ref": "#/components/responses/Nope", "description": "sibling"}}
	      },
	      "post": {"operationId": "same", "responses": {}},
	      "fetch": {}
	    }
	  },
	  "components": {
	    "schemas": {
	      "A": {"type": "object", "required": ["missing"], "properties": {"list": {"type": "array"}, "far": {"$ref": "http://example.com/x"}, "deep": {"$ref": "#/components/schemas/A/properties/nothing/x"}}}
	    },
	    "securitySchemes": {"Key": {"type": "apiKey"}}
	  }
	}`
	problems := strings.Join(Check([]byte(broken)), "\n")
	for _, want := range []string{
		`openapi: is "2.0", want 3.0.x`,
		"info.title: is required",
		"info.version: is required",
		"a path starts with /",
		"operationId same is also that of",
		"a path parameter is required",
		"path parameter other is not in the path",
		"path parameter id is not declared",
		"has no schema",
		"query parameter q is declared twice",
		"needs a name and an in of",
		"security names the scheme Missing",
		".post: has no responses",
		".fetch: is not an HTTP method",
		"a $ref has siblings",
		"$ref #/components/responses/Nope does not resolve",
		"$ref http://example.com/x does not resolve",
		"$ref #/components/schemas/A/properties/nothing/x does not resolve",
		`type "text" is not a JSON Schema type`,
		"required names missing, which is not a property",
		"an array schema needs items",
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("no problem %q in:\n%s", want, problems)
		}
	}
	if strings.Contains(problems, "apiKey") {
		t.Errorf("a security scheme's type was read as a schema's:\n%s", problems)
	}

	if problems := Check([]byte(`{"openapi":"3.0.3"}`)); len(problems) < 3 {
		t.Errorf("a document with nothing in it: %v", problems)
	}
}

// entry reads its own JSON: a name alone, or an object.
type entry struct {
	Name string `json:"name" openapi:"required"`
	evidence
}

func (e *entry) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &e.Name)
}

type evidence struct {
	Summary string `json:"summary" openapi:"required"`
	Commit  string `json:"commit,omitempty"`
}

type batchRequest struct {
	Entries  []entry `json:"entries" openapi:"required"`
	evidence `openapi:"optional"`
}

func TestReflectorCustomAndOptionalEmbed(t *testing.T) {
	// Without a schema of its own, a type with its own JSON is reported.
	plain := NewReflector()
	plain.Request(TypeOf[batchRequest]())
	if len(plain.Problems) != 1 || !strings.Contains(plain.Problems[0], "openapi.entry reads or writes its own JSON") {
		t.Errorf("problems = %v", plain.Problems)
	}

	r := NewReflector()
	r.Custom = map[reflect.Type]func(*Schema) *Schema{
		TypeOf[entry](): func(fields *Schema) *Schema {
			return &Schema{OneOf: []*Schema{{Type: "string"}, fields}}
		},
	}
	r.Request(TypeOf[batchRequest]())
	if len(r.Problems) != 0 {
		t.Fatalf("problems = %v", r.Problems)
	}

	batch := r.Schemas()["OpenapibatchRequest"]
	// summary is required where evidence is defined, and not where it is
	// embedded as optional.
	if strings.Join(batch.Required, ",") != "entries" || batch.Properties["summary"] == nil || batch.Properties["commit"] == nil {
		t.Errorf("batch = %+v", batch)
	}
	custom := r.Schemas()["OpenapientryInput"]
	if len(custom.OneOf) != 2 || custom.OneOf[0].Type != "string" || strings.Join(custom.OneOf[1].Required, ",") != "name,summary" {
		t.Errorf("entry = %+v", custom)
	}

	doc := &Document{Components: Components{Schemas: r.Schemas()}}
	schema := &Schema{Ref: "#/components/schemas/OpenapibatchRequest"}
	for name, c := range map[string]struct {
		entries any
		ok      bool
	}{
		"a name":          {[]any{"one"}, true},
		"an object":       {[]any{map[string]any{"name": "one", "summary": "s"}}, true},
		"both":            {[]any{"one", map[string]any{"name": "two", "summary": "s", "commit": "abc"}}, true},
		"a number":        {[]any{1.0}, false},
		"a partial entry": {[]any{map[string]any{"name": "one"}}, false},
		"null":            {[]any{nil}, false},
	} {
		problems := doc.Conforms(schema, map[string]any{"entries": c.entries})
		if (len(problems) == 0) != c.ok {
			t.Errorf("%s: problems = %v, want ok = %v", name, problems, c.ok)
		}
	}
}

func TestBuildOptionalBodyAndCustom(t *testing.T) {
	cfg := testConfig()
	cfg.Custom = map[reflect.Type]func(*Schema) *Schema{
		TypeOf[entry](): func(fields *Schema) *Schema { return &Schema{OneOf: []*Schema{{Type: "string"}, fields}} },
	}
	doc, r := Build(cfg, []Operation{
		{Method: "DELETE", Path: "/api/v1/batch", Access: AccessWrite, Body: TypeOf[batchRequest](), OptionalBody: true, Success: 200, Data: TypeOf[part]()},
		{Method: "POST", Path: "/api/v1/batch", Access: AccessWrite, Body: TypeOf[batchRequest](), Success: 200, Data: TypeOf[part]()},
	})
	if len(r.Problems) != 0 {
		t.Fatalf("problems = %v", r.Problems)
	}
	if doc.Paths["/api/v1/batch"]["delete"].RequestBody.Required || !doc.Paths["/api/v1/batch"]["post"].RequestBody.Required {
		t.Error("an optional body is required, or a required one optional")
	}
	raw, _ := json.Marshal(doc)
	if problems := Check(raw); len(problems) != 0 {
		t.Errorf("not valid:\n%s", strings.Join(problems, "\n"))
	}
}

func TestParameterWithARange(t *testing.T) {
	doc, _ := Build(testConfig(), []Operation{{
		Method: "GET", Path: "/api/v1/things", ID: "listThings", Summary: "s", Success: 200,
		Query: []Param{{Name: "per_page", Min: 1, Max: 200}},
	}})
	schema := doc.Paths["/api/v1/things"]["get"].Parameters[0].Schema
	if schema.Type != "integer" || *schema.Minimum != 1 || *schema.Maximum != 200 {
		t.Errorf("schema = %+v", schema)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"minimum":1,"maximum":200`) {
		t.Errorf("the range is not in the JSON: %s", raw)
	}
}

// The limit of a text is said where a request sends it, and not of an answer.
func TestTextWithALimit(t *testing.T) {
	type thing = struct {
		Name string  `json:"name" max:"255"`
		Note *string `json:"note" max:"40"`
		Size int     `json:"size"`
	}
	of := reflect.TypeFor[thing]()
	asked, answered := NewReflector().Request(of), NewReflector().Response(of)
	for name, want := range map[string]int{"name": 255, "note": 40, "size": 0} {
		if got := asked.Properties[name].MaxLength; got != want {
			t.Errorf("request %s: maxLength %d, want %d", name, got, want)
		}
		if got := answered.Properties[name].MaxLength; got != 0 {
			t.Errorf("answer %s: maxLength %d, want none", name, got)
		}
	}
}

type payload map[string]any

type circle struct {
	Radius int `json:"radius" openapi:"required"`
}

type square struct {
	Side  int    `json:"side" openapi:"required"`
	Label string `json:"label,omitempty"`
}

type drawing struct {
	Kind  string  `json:"kind"`
	Shape payload `json:"shape" doc:"The fields of the kind."`
}

// A type with variants is anyOf the structs it can be, as a request and as a
// response, and a value conforms when it fits one of them.
func TestReflectorVariants(t *testing.T) {
	cfg := testConfig()
	cfg.Variants = map[reflect.Type][]reflect.Type{TypeOf[payload](): {TypeOf[circle](), TypeOf[square]()}}
	doc, r := Build(cfg, []Operation{
		{Method: "POST", Path: "/api/v1/drawings", Access: AccessWrite, Body: TypeOf[drawing](), Success: 201, Data: TypeOf[drawing]()},
	})
	if len(r.Problems) != 0 {
		t.Fatalf("problems = %v", r.Problems)
	}
	for _, name := range []string{"OpenapidrawingInput", "Openapidrawing"} {
		shape := r.Schemas()[name].Properties["shape"]
		if shape == nil || len(shape.AnyOf) != 2 || shape.Description != "The fields of the kind." || shape.Type != "" {
			t.Fatalf("%s.shape = %+v", name, shape)
		}
		for what, c := range map[string]struct {
			value any
			ok    bool
		}{
			"the first variant":                   {map[string]any{"radius": 2.0}, true},
			"the second variant":                  {map[string]any{"side": 2.0, "label": "a"}, true},
			"neither":                             {map[string]any{"depth": 2.0}, false},
			"a variant's field of the wrong type": {map[string]any{"radius": "wide"}, false},
			"not an object":                       {"round", false},
		} {
			if problems := doc.Conforms(shape, c.value); (len(problems) == 0) != c.ok {
				t.Errorf("%s, %s: problems = %v, want ok = %v", name, what, problems, c.ok)
			}
		}
	}
	// A request field is not nullable unless it says so.
	if problems := doc.Conforms(r.Schemas()["OpenapidrawingInput"].Properties["shape"], nil); len(problems) == 0 {
		t.Error("null fits the request's shape")
	}
	// Without variants the type is the map it is.
	plain := NewReflector()
	if s := plain.Request(TypeOf[payload]()); s.Type != "object" || len(s.AnyOf) != 0 {
		t.Errorf("without variants: %+v", s)
	}
}
