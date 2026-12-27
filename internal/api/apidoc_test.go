package api_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/openapi"
	"github.com/splittingatom/hadron/internal/version"
)

// The tests in this file hold the OpenAPI document to the code. None of them
// compares the document with a stored copy: each asserts a property that
// stays true when routes and fields are added, and fails when the document
// and the server part ways.

var (
	documentOnce     sync.Once
	documentValue    *openapi.Document
	documentProblems []string
)

// apiDocument is the document for the real router. Building it needs no
// database: nothing is asked of the handlers.
func apiDocument() *openapi.Document {
	documentOnce.Do(func() {
		documentValue, documentProblems = api.Document(api.BuildRouter(nil, nil))
	})
	return documentValue
}

const refPrefix = "#/components/schemas/"

// operation returns an operation of the document by method and path template.
func operation(t *testing.T, method, template string) *openapi.OperationObject {
	t.Helper()
	op := apiDocument().Paths[template][strings.ToLower(method)]
	if op == nil {
		t.Fatalf("the document has no %s %s", method, template)
	}
	return op
}

// requestSchema returns the schema of an operation's request body, resolved,
// or nil when it takes none.
func requestSchema(t *testing.T, op *openapi.OperationObject) *openapi.Schema {
	t.Helper()
	if op.RequestBody == nil {
		return nil
	}
	schema, ok := apiDocument().Resolve(op.RequestBody.Content["application/json"].Schema)
	if !ok {
		t.Fatalf("%s: the request schema does not resolve", op.OperationID)
	}
	return schema
}

func queryParams(op *openapi.OperationObject) map[string]bool {
	names := map[string]bool{}
	for _, p := range op.Parameters {
		if p.In == "query" {
			names[p.Name] = true
		}
	}
	return names
}

// TestOpenAPIDocumentCoversTheRouter: every route the router serves under
// /api/v1 is an operation of the document, the document has no other, and
// each one is described.
func TestOpenAPIDocumentCoversTheRouter(t *testing.T) {
	doc := apiDocument()
	for _, problem := range documentProblems {
		t.Error(problem)
	}

	routes := api.Routes(api.BuildRouter(nil, nil))
	if len(routes) < 50 {
		t.Fatalf("the route walk found only %d routes", len(routes))
	}
	served := map[string]bool{}
	ids := map[string]string{}
	for _, rt := range routes {
		served[rt.Key()] = true
		op := operation(t, rt.Method, rt.Pattern)
		if op.Summary == "" {
			t.Errorf("%s has no summary", rt.Key())
		}
		if op.OperationID == "" || rt.Handler == "" {
			t.Errorf("%s has no operationId (handler %q)", rt.Key(), rt.Handler)
		}
		if other, taken := ids[op.OperationID]; taken {
			t.Errorf("%s and %s share the operationId %s", rt.Key(), other, op.OperationID)
		}
		ids[op.OperationID] = rt.Key()
		if op.Access != rt.Access {
			t.Errorf("%s: access = %s, the router says %s", rt.Key(), op.Access, rt.Access)
		}
		if len(op.Tags) != 1 {
			t.Errorf("%s: tags = %v", rt.Key(), op.Tags)
		}
	}

	operations := 0
	for path, item := range doc.Paths {
		if !strings.HasPrefix(path, "/api/v1/") {
			t.Errorf("the document has %s, which is not under /api/v1", path)
		}
		for method := range item {
			operations++
			if key := strings.ToUpper(method) + " " + path; !served[key] {
				t.Errorf("the document has %s, which the router does not serve", key)
			}
		}
	}
	if operations != len(routes) {
		t.Errorf("the document has %d operations for %d routes", operations, len(routes))
	}
	t.Logf("%d paths, %d operations, %d schemas", len(doc.Paths), operations, len(doc.Components.Schemas))
}

// TestOpenAPIDocumentReportsARouteWithoutAnEntry: a route added to the router
// and not to the registry is in the document all the same, and is reported;
// so is a registry entry whose route is gone.
func TestOpenAPIDocumentReportsARouteWithoutAnEntry(t *testing.T) {
	router := chi.NewRouter()
	router.Route("/api/v1", func(r chi.Router) {
		r.Get("/version", func(http.ResponseWriter, *http.Request) {})
		r.Post("/projects/{slug}/brand-new", func(http.ResponseWriter, *http.Request) {})
	})
	router.Get("/health", func(http.ResponseWriter, *http.Request) {})

	doc, problems := api.Document(router)
	if doc.Paths["/api/v1/projects/{slug}/brand-new"]["post"] == nil {
		t.Error("the route without an entry is not in the document")
	}
	if doc.Paths["/health"] != nil {
		t.Error("a route outside /api/v1 is in the document")
	}
	text := strings.Join(problems, "\n")
	if !strings.Contains(text, "POST /api/v1/projects/{slug}/brand-new is served and has no entry") {
		t.Errorf("the missing entry was not reported:\n%s", text)
	}
	if !strings.Contains(text, "entry for POST /api/v1/projects/{slug}/tickets, which the router does not serve") {
		t.Errorf("the stale entry was not reported:\n%s", text)
	}
	if strings.Contains(text, "GET /api/v1/version") {
		t.Errorf("a route that is served and has an entry was reported:\n%s", text)
	}
}

// TestOpenAPIDocumentIsServed: GET /api/v1/openapi.json needs no key, returns
// the document as plain JSON, and the document is valid OpenAPI 3.0 that
// carries the build's version.
func TestOpenAPIDocumentIsServed(t *testing.T) {
	previous := version.Version
	previousCommit := version.Commit
	version.Version, version.Commit = "v9.8.7", "0123456789abcdef"
	t.Cleanup(func() { version.Version, version.Commit = previous, previousCommit })

	srv := httptest.NewServer(api.BuildRouter(nil, nil))
	t.Cleanup(srv.Close)

	get := func() []byte {
		t.Helper()
		resp, err := srv.Client().Get(srv.URL + "/api/v1/openapi.json")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("status = %d, content type = %q; body: %.200s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
		}
		return body
	}
	raw := get()

	for _, problem := range openapi.Check(raw) {
		t.Error(problem)
	}

	var doc struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Version string `json:"version"`
			Commit  string `json:"x-commit"`
		} `json:"info"`
		Data       any                        `json:"data"`
		Paths      map[string]json.RawMessage `json:"paths"`
		Components struct {
			SecuritySchemes map[string]struct {
				Type, In, Name string
			} `json:"securitySchemes"`
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if doc.OpenAPI != "3.0.3" {
		t.Errorf("openapi = %q", doc.OpenAPI)
	}
	if doc.Info.Version != "v9.8.7" || doc.Info.Commit != "0123456789abcdef" {
		t.Errorf("info = %+v, want the build's version and commit", doc.Info)
	}
	if doc.Data != nil {
		t.Error("the document is wrapped in the envelope")
	}
	if len(doc.Paths) != len(apiDocument().Paths) {
		t.Errorf("served %d paths, the router has %d", len(doc.Paths), len(apiDocument().Paths))
	}
	if key := doc.Components.SecuritySchemes[openapi.KeyScheme]; key.Type != "apiKey" || key.In != "header" || key.Name != "X-API-Key" {
		t.Errorf("security scheme = %+v", key)
	}
	for _, name := range []string{"Ticket", "CreateTicketRequest", "APIError", "ResponseMeta", "PaginationMeta", "TicketStatus"} {
		if _, ok := doc.Components.Schemas[name]; !ok {
			t.Errorf("the document has no schema %s", name)
		}
	}

	// It is built once: a later build with another version serves the same.
	version.Version = "v0.0.0-changed"
	if string(get()) != string(raw) {
		t.Error("the document was built again for the second request")
	}
}

// TestOpenAPIEnvelope: successes, lists and errors have the one shape the
// handlers write, and the error codes are listed.
func TestOpenAPIEnvelope(t *testing.T) {
	doc := apiDocument()

	errorContent := doc.Components.Responses["Error"].Content["application/json"].Schema
	if strings.Join(errorContent.Required, ",") != "error,meta" || errorContent.Properties["error"].Ref != refPrefix+"APIError" ||
		errorContent.Properties["meta"].Ref != refPrefix+"ResponseMeta" {
		t.Errorf("the error response is %+v", errorContent)
	}

	for path, item := range doc.Paths {
		for method, op := range item {
			at := strings.ToUpper(method) + " " + path
			if def := op.Responses["default"]; def == nil || def.Ref != "#/components/responses/Error" {
				t.Errorf("%s: the default response is not the error envelope", at)
			}
			if op.Responses["401"] == nil {
				t.Errorf("%s: 401 is not documented", at)
			}
			successes := 0
			for status, response := range op.Responses {
				code, err := strconv.Atoi(status)
				if err != nil {
					continue
				}
				if code >= 400 {
					if response.Ref != "#/components/responses/Error" {
						t.Errorf("%s: %s is not the error envelope", at, status)
					}
					continue
				}
				successes++
				body := response.Content["application/json"]
				if code == http.StatusNoContent {
					if len(response.Content) != 0 {
						t.Errorf("%s: 204 has content", at)
					}
					continue
				}
				if body == nil {
					if len(response.Content) == 0 {
						t.Errorf("%s: %s has no content", at, status)
					}
					continue
				}
				if path == "/api/v1/openapi.json" {
					continue // the document itself, not an envelope
				}
				schema := body.Schema
				if strings.Join(schema.Required, ",") != "data,meta" || schema.Properties["meta"].Ref != refPrefix+"ResponseMeta" {
					t.Errorf("%s: %s is not the {data, meta} envelope", at, status)
					continue
				}
				// A list carries items and pagination, and takes page and per_page.
				data := schema.Properties["data"]
				paginated := data.Properties["pagination"] != nil
				if paginated && (data.Properties["items"] == nil || data.Properties["items"].Type != "array" ||
					data.Properties["pagination"].Ref != refPrefix+"PaginationMeta") {
					t.Errorf("%s: the list is %+v", at, data)
				}
				if params := queryParams(op); paginated && !(params["page"] && params["per_page"]) {
					t.Errorf("%s: a paginated list without page and per_page parameters: %v", at, params)
				}
			}
			if successes == 0 {
				t.Errorf("%s has no success response", at)
			}
		}
	}

	// The three ticket queries take the same filters.
	list := queryParams(operation(t, "GET", "/api/v1/projects/{slug}/tickets"))
	delete(list, "page")
	delete(list, "per_page")
	for _, path := range []string{"/tickets/count", "/tickets/summary"} {
		// The counts take the list's paging too, and ignore it.
		other := queryParams(operation(t, "GET", "/api/v1/projects/{slug}"+path))
		delete(other, "page")
		delete(other, "per_page")
		if len(list) < 15 || len(other) != len(list) {
			t.Errorf("%s takes %d filters, the list takes %d", path, len(other), len(list))
		}
		for name := range list {
			if !other[name] {
				t.Errorf("%s does not take the filter %s", path, name)
			}
		}
	}
}

// handlerSource parses the non-test Go files of a directory beside this one.
func handlerSource(t *testing.T, dir string) []*ast.File {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	paths, err := filepath.Glob(filepath.Join(filepath.Dir(thisFile), dir, "*.go"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no source in %s: %v", dir, err)
	}
	var files []*ast.File
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		files = append(files, file)
	}
	return files
}

// decodedInto returns the models structs a handler method decodes a request
// body into: the type of every variable whose address it passes to a decode
// call, in the method itself or in what it calls of the handlers package: a
// package function, or another method of its own receiver (funcs has both,
// keyed "name" and "Receiver.name"). Raw JSON and maps, which a handler reads to look at
// field names, are not request structs and are left out.
func decodedInto(fn *ast.FuncDecl, funcs map[string]*ast.FuncDecl) []string {
	var found []string
	visited := map[*ast.FuncDecl]bool{}
	var visit func(fn *ast.FuncDecl)
	visit = func(fn *ast.FuncDecl) {
		if fn == nil || visited[fn] {
			return
		}
		visited[fn] = true
		found = append(found, decodedDirectly(fn, func(callee string) { visit(funcs[callee]) })...)
	}
	visit(fn)
	sort.Strings(found)
	return dedupe(found)
}

// decodedDirectly is decodedInto for one function body. It reports the name
// of every function or method the body calls to called.
func decodedDirectly(fn *ast.FuncDecl, called func(name string)) []string {
	declared := map[string]string{}
	var found []string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.ValueSpec:
			if sel, ok := node.Type.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "models" {
					for _, name := range node.Names {
						declared[name.Name] = sel.Sel.Name
					}
				}
			}
		case *ast.CallExpr:
			name := ""
			switch fun := node.Fun.(type) {
			case *ast.Ident:
				name = fun.Name
			case *ast.SelectorExpr:
				name = fun.Sel.Name
			case *ast.IndexExpr: // a generic helper: decodeBody[models.X](...)
				if ident, ok := fun.X.(*ast.Ident); ok {
					name = ident.Name
				}
				if sel, ok := fun.Index.(*ast.SelectorExpr); ok && strings.HasPrefix(strings.ToLower(name), "decode") {
					found = append(found, sel.Sel.Name)
				}
			}
			switch fun := node.Fun.(type) {
			case *ast.Ident:
				called(fun.Name)
			case *ast.SelectorExpr:
				if x, ok := fun.X.(*ast.Ident); ok && x.Name == receiverName(fn) {
					called(receiverType(fn) + "." + fun.Sel.Name)
				}
			}
			if !strings.HasPrefix(strings.ToLower(name), "decode") && name != "parseBody" && name != "Unmarshal" {
				return true
			}
			for _, arg := range node.Args {
				unary, ok := arg.(*ast.UnaryExpr)
				if !ok || unary.Op != token.AND {
					continue
				}
				if ident, ok := unary.X.(*ast.Ident); ok && declared[ident.Name] != "" {
					found = append(found, declared[ident.Name])
				}
			}
		}
		return true
	})
	return found
}

// receiverName and receiverType are the "h" and the "TicketHandler" of
// func (h *TicketHandler); both are empty for a function.
func receiverName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) != 1 || len(fn.Recv.List[0].Names) != 1 {
		return ""
	}
	return fn.Recv.List[0].Names[0].Name
}

func receiverType(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return ""
	}
	receiver := fn.Recv.List[0].Type
	if star, ok := receiver.(*ast.StarExpr); ok {
		receiver = star.X
	}
	if ident, ok := receiver.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

func dedupe(sorted []string) []string {
	var out []string
	for i, v := range sorted {
		if i == 0 || v != sorted[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// TestOpenAPIRequestBodyIsTheStructTheHandlerDecodes reads the handlers'
// source: where a handler decodes the request body into a struct, the
// document's request schema for its route is that struct, and a handler that
// decodes nothing has no request body in the document.
func TestOpenAPIRequestBodyIsTheStructTheHandlerDecodes(t *testing.T) {
	funcs := map[string]*ast.FuncDecl{}
	for _, file := range handlerSource(t, "handlers") {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if receiver := receiverType(fn); receiver != "" {
				funcs[receiver+"."+fn.Name.Name] = fn
			} else if fn.Recv == nil {
				funcs[fn.Name.Name] = fn
			}
		}
	}

	withBody := 0
	for _, rt := range api.Routes(api.BuildRouter(nil, nil)) {
		fn := funcs[rt.Handler]
		if fn == nil {
			t.Errorf("%s: handler %q was not found in the handlers' source", rt.Key(), rt.Handler)
			continue
		}
		decoded := decodedInto(fn, funcs)
		if len(decoded) > 1 {
			t.Errorf("%s: %s decodes into %v; the document can name one request struct", rt.Key(), rt.Handler, decoded)
			continue
		}
		op := operation(t, rt.Method, rt.Pattern)
		documented := ""
		if op.RequestBody != nil {
			documented = strings.TrimPrefix(op.RequestBody.Content["application/json"].Schema.Ref, refPrefix)
			withBody++
		}
		handled := ""
		if len(decoded) == 1 {
			handled = decoded[0]
		}
		if documented != handled {
			t.Errorf("%s: the document's request body is %q and %s decodes into %q", rt.Key(), documented, rt.Handler, handled)
		}
	}
	if withBody < 20 {
		t.Errorf("only %d operations have a request body; the source was not read as expected", withBody)
	}
}

// TestOpenAPIErrorCodesAreTheOnesTheCodeWrites reads the handlers and the
// middleware: every code they pass to writeError is listed in the document,
// and every listed code is written somewhere.
func TestOpenAPIErrorCodesAreTheOnesTheCodeWrites(t *testing.T) {
	files := append(handlerSource(t, "handlers"), handlerSource(t, "middleware")...)

	constants := map[string]string{}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok || len(spec.Names) != len(spec.Values) {
				return true
			}
			for i, value := range spec.Values {
				if lit, ok := value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					constants[spec.Names[i].Name], _ = strconv.Unquote(lit.Value)
				}
			}
			return true
		})
	}

	written := map[string]bool{}  // whole codes
	prefixes := map[string]bool{} // codes completed at run time: "DUPLICATE_PROJECT_" + field
	var read func(expr ast.Expr) (text string, whole, ok bool)
	read = func(expr ast.Expr) (string, bool, bool) {
		switch e := expr.(type) {
		case *ast.BasicLit:
			text, err := strconv.Unquote(e.Value)
			return text, true, err == nil && e.Kind == token.STRING
		case *ast.Ident:
			text, ok := constants[e.Name]
			return text, true, ok
		case *ast.SelectorExpr:
			text, ok := constants[e.Sel.Name]
			return text, true, ok
		case *ast.BinaryExpr:
			text, _, ok := read(e.X)
			return text, false, ok
		}
		return "", false, false
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if fun, ok := call.Fun.(*ast.Ident); !ok || fun.Name != "writeError" || len(call.Args) < 3 {
				return true
			}
			// writeError(..., status, code, message)
			text, whole, ok := read(call.Args[len(call.Args)-2])
			switch {
			case !ok:
				t.Errorf("a writeError call has a code this test cannot read; give it a literal or a constant")
			case whole:
				written[text] = true
			default:
				prefixes[text] = true
			}
			return true
		})
	}
	if len(written) < 10 {
		t.Fatalf("found only %d error codes in the source: %v", len(written), written)
	}

	listed := apiDocument().Components.Schemas["APIError"].Properties["code"].Enum
	isListed := map[string]bool{}
	for _, code := range listed {
		isListed[code] = true
		fromPrefix := false
		for prefix := range prefixes {
			fromPrefix = fromPrefix || strings.HasPrefix(code, prefix)
		}
		if !written[code] && !fromPrefix {
			t.Errorf("the document lists the error code %s, which no handler or middleware writes", code)
		}
	}
	for code := range written {
		if !isListed[code] {
			t.Errorf("the code writes the error code %s, which the document does not list", code)
		}
	}
	for prefix := range prefixes {
		found := false
		for _, code := range listed {
			found = found || strings.HasPrefix(code, prefix)
		}
		if !found {
			t.Errorf("the code writes error codes starting %s, and the document lists none", prefix)
		}
	}
	description := apiDocument().Components.Schemas["APIError"].Properties["code"].Description
	for _, code := range listed {
		if !strings.Contains(description, "`"+code+"` (") {
			t.Errorf("the description of error.code does not explain %s", code)
		}
	}
}

// The agent API reference (GET /api/v1/agent-api) is written by hand. The
// tests below hold it to the generated document.

func agentAPIReference(t *testing.T) string {
	t.Helper()
	rec := httptest.NewRecorder()
	api.BuildRouter(nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agent-api", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/agent-api = %d", rec.Code)
	}
	return rec.Body.String()
}

// absolute turns a path as the reference writes it into a path of the API:
// the reference leaves the project prefix off.
func absolute(path string) string {
	path = strings.TrimRight(path, "./")
	if strings.HasPrefix(path, "/api/v1") {
		return path
	}
	return "/api/v1/projects/{slug}" + path
}

var (
	// "POST /tickets/{id}/claim" anywhere in the text.
	mentionPattern = regexp.MustCompile(`\b(GET|POST|PATCH|PUT|DELETE) (/[A-Za-z0-9_{}/.<>-]*)`)
	// A curl command up to the next one, and the parts of it.
	curlPattern       = regexp.MustCompile(`(?s)curl .*?(?:\z|\ncurl |\n\n|\n#)`)
	curlMethodPattern = regexp.MustCompile(`-X (\w+)`)
	curlURLPattern    = regexp.MustCompile(`\$(BASE|HADRON_API_URL)(/[^\s"'?]*)`)
)

type mention struct {
	method, path, as string
}

// referenceMentions returns every endpoint the reference names: "METHOD
// /path" in its tables and prose, and the request of each curl example.
func referenceMentions(reference string) []mention {
	var out []mention
	for _, m := range mentionPattern.FindAllStringSubmatch(reference, -1) {
		out = append(out, mention{m[1], absolute(m[2]), m[0]})
	}
	for _, command := range curlPattern.FindAllString(reference, -1) {
		url := curlURLPattern.FindStringSubmatch(command)
		if url == nil {
			continue
		}
		method := http.MethodGet
		if m := curlMethodPattern.FindStringSubmatch(command); m != nil {
			method = m[1]
		}
		path := url[2]
		if url[1] == "BASE" {
			path = absolute(path)
		}
		out = append(out, mention{method, path, "curl " + method + " " + url[0]})
	}
	return out
}

// undocumentedInReference are the operations the agent API reference leaves
// out on purpose. Every other operation of the document must be named in it.
var undocumentedInReference = map[string]string{
	// Nothing: the reference names every operation, the ones outside the
	// agent's work loop in its "Everything else" table. Add an entry here,
	// keyed "METHOD /api/v1/path" with the reason as its value, only for a
	// route an agent must not be pointed at.
}

// TestAgentAPIReferenceMatchesTheDocument: every endpoint the reference
// names exists in the document, and every operation of the document is named
// in the reference.
func TestAgentAPIReferenceMatchesTheDocument(t *testing.T) {
	doc := apiDocument()
	mentions := referenceMentions(agentAPIReference(t))
	if len(mentions) < 40 {
		t.Fatalf("found only %d endpoints in the reference", len(mentions))
	}

	named := map[string]bool{}
	for _, m := range mentions {
		template, op := doc.Find(m.method, m.path)
		if op == nil {
			t.Errorf("the reference names %q, and the API has no %s %s", m.as, m.method, m.path)
			continue
		}
		named[m.method+" "+template] = true
	}

	for path, item := range doc.Paths {
		for method := range item {
			key := strings.ToUpper(method) + " " + path
			_, allowed := undocumentedInReference[key]
			switch {
			case !named[key] && !allowed:
				t.Errorf("%s is in the API and the agent API reference does not name it", key)
			case named[key] && allowed:
				t.Errorf("%s is named in the reference; take it off undocumentedInReference", key)
			}
		}
	}
	for key := range undocumentedInReference {
		method, path, _ := strings.Cut(key, " ")
		if doc.Paths[path][strings.ToLower(method)] == nil {
			t.Errorf("undocumentedInReference lists %s, which the API does not have", key)
		}
	}
}

var (
	// {title*, description}: bare field names. A JSON example in a table has
	// quotes and is not a field list, and neither is a parameter in a path.
	fieldListPattern  = regexp.MustCompile(`(?:^|[^/\w])\{(\s*[a-z_]+\*?(?:\s*,\s*[a-z_]+\*?)*\s*)\}`)
	queryParamPattern = regexp.MustCompile(`\?([a-z_]+)=`)
)

// TestAgentAPIReferenceFieldsMatchTheSchemas: in the reference's endpoint
// tables, the fields listed for a request body are exactly the fields of the
// operation's request schema, the ones marked * are exactly the required
// ones, each query parameter listed is one the operation takes, and no
// operation that takes a body is left without its fields.
func TestAgentAPIReferenceFieldsMatchTheSchemas(t *testing.T) {
	doc := apiDocument()
	bodies, queries := 0, 0
	listed := map[string]bool{}
	for _, line := range strings.Split(agentAPIReference(t), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 4 {
			continue
		}
		m := mentionPattern.FindStringSubmatch(strings.TrimSpace(cells[1]))
		if m == nil || !strings.HasPrefix(strings.TrimSpace(cells[1]), m[0]) {
			continue
		}
		method, row := m[1], strings.TrimSpace(cells[1])
		template, op := doc.Find(method, absolute(m[2]))
		if op == nil {
			continue // reported by TestAgentAPIReferenceMatchesTheDocument
		}
		input := cells[1] + " " + cells[2]

		params := queryParams(op)
		for _, q := range queryParamPattern.FindAllStringSubmatch(input, -1) {
			queries++
			if !params[q[1]] {
				t.Errorf("%s: the reference lists the query parameter %s, which the operation does not take", row, q[1])
			}
		}

		list := fieldListPattern.FindStringSubmatch(cells[2])
		schema := requestSchema(t, op)
		if list == nil {
			continue
		}
		if schema == nil {
			t.Errorf("%s: the reference lists body fields %s and the operation takes no body", row, list[0])
			continue
		}
		bodies++
		listed[method+" "+template] = true
		shown := map[string]bool{}
		for _, field := range strings.Split(list[1], ",") {
			field = strings.TrimSpace(field)
			name := strings.TrimSuffix(field, "*")
			shown[name] = true
			property, known := schema.Properties[name]
			if !known || property == nil {
				t.Errorf("%s: the reference lists the field %s, which the request schema does not have", row, name)
				continue
			}
			required := false
			for _, r := range schema.Required {
				required = required || r == name
			}
			if required != strings.HasSuffix(field, "*") {
				t.Errorf("%s: %s is marked required = %v in the reference and required = %v in the schema",
					row, name, strings.HasSuffix(field, "*"), required)
			}
		}
		for name := range schema.Properties {
			if !shown[name] {
				t.Errorf("%s: the request schema has the field %s, which the reference does not list", row, name)
			}
		}
	}
	// Every operation that takes a body has its fields in a table. The one
	// exception is the create, whose fields are the JSON example that
	// TestAgentAPIShowsACompleteCreate checks.
	for path, item := range doc.Paths {
		for method, op := range item {
			key := strings.ToUpper(method) + " " + path
			if op.RequestBody != nil && !listed[key] && key != "POST /api/v1/projects/{slug}/tickets" {
				t.Errorf("%s takes a body and the reference's tables do not list its fields", key)
			}
		}
	}
	if bodies < 10 || queries < 15 {
		t.Errorf("checked %d bodies and %d query parameters; the tables were not read as expected", bodies, queries)
	}
}
