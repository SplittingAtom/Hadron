package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/reqbody"
)

// paddedBody is a JSON body made size bytes long with spaces after it.
func paddedBody(body string, size int) string { return body + strings.Repeat(" ", size-len(body)) }

// A body is read up to the limit and no further, whether or not the request
// says how long it is. TestStrictInputs tries every route one byte over.
func TestRequestBodyLimit(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ticket := ts.newTicket(project, "Body limit")
	tickets := "/api/v1/projects/" + project.Slug + "/tickets"

	for _, route := range []struct {
		name, method, path, body string
		status                   int
	}{
		{"a create", http.MethodPost, tickets, `{"title": "t", "description": "d"}`, http.StatusCreated},
		{"a bulk change", http.MethodPost, tickets + "/bulk/label", `{"tickets": ["` + ticket + `"], "add": ["x"]}`, http.StatusOK},
		{"a dependency", http.MethodPost, tickets + "/" + ticket + "/dependencies", `{"blocked_by": []}`, http.StatusBadRequest},
		{"a dependency taken off", http.MethodDelete, tickets + "/" + ticket + "/dependencies", `{"blocked_by": []}`, http.StatusBadRequest},
	} {
		for _, length := range []struct {
			name    string
			chunked bool
		}{{"with its length", false}, {"chunked", true}} {
			send := func(size int) *apiResponse {
				var body io.Reader = strings.NewReader(paddedBody(route.body, size))
				if length.chunked {
					body = io.MultiReader(body) // net/http cannot tell its length
				}
				req, err := http.NewRequest(route.method, ts.URL+route.path, body)
				if err != nil {
					t.Fatal(err)
				}
				if (req.ContentLength > 0) == length.chunked {
					t.Fatalf("Content-Length is %d", req.ContentLength)
				}
				req.Header.Set("X-API-Key", project.APIKey)
				resp, err := ts.client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				raw, _ := io.ReadAll(resp.Body)
				checkAgainstDocument(t, route.method, route.path, resp.StatusCode, resp.Header.Get("Content-Type"), raw)
				return &apiResponse{Status: resp.StatusCode, Body: raw}
			}
			t.Run(route.name+" "+length.name, func(t *testing.T) {
				if at := send(reqbody.MaxBytes); at.Status != route.status || strings.Contains(string(at.Body), "larger") {
					t.Errorf("at the limit: %d %s", at.Status, at.Body)
				}
				over := send(reqbody.MaxBytes + 1)
				if over.Status != http.StatusRequestEntityTooLarge || over.errorCode(t) != "REQUEST_TOO_LARGE" ||
					over.errorMessage(t) != "the request body is larger than 2 MiB (2097152 bytes); send less in one request" {
					t.Errorf("one byte over: %d %s", over.Status, over.Body)
				}
			})
		}
	}
}

func valuesBody(field string, n int) string {
	return `{"title": "t", "description": "d", "` + field + `": [` + strings.Repeat(`"x",`, n) + `"x"]}`
}

// A body with too many values, or nested too deep, is refused on REST and MCP
// alike; large requests of an ordinary shape work.
func TestRequestBodyShape(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug

	deep := `{"title": ` + strings.Repeat("[", reqbody.MaxDepth) + strings.Repeat("]", reqbody.MaxDepth) + `}`
	for message, body := range map[string]string{
		"the request body holds more than 50000 JSON values; send less in one request":    valuesBody("labels", reqbody.MaxValues),
		"the request body is nested more than 100 levels deep":                            deep,
		"the request body is larger than 2 MiB (2097152 bytes); send less in one request": `{"title": "` + strings.Repeat("x", reqbody.MaxBytes) + `"}`,
	} {
		resp := ts.do(http.MethodPost, base+"/tickets", project.APIKey, json.RawMessage(body))
		if resp.Status != http.StatusRequestEntityTooLarge || resp.errorCode(t) != "REQUEST_TOO_LARGE" || resp.errorMessage(t) != message {
			t.Errorf("REST: %d %.300s, want %q", resp.Status, resp.Body, message)
		}
		over := ts.mcp(project.APIKey).request(t, "tools/call", map[string]any{"name": "hadron_find"}, func(r *http.Request) {
			r.Body, r.ContentLength = io.NopCloser(strings.NewReader(body)), int64(len(body))
		})
		if over.Status != http.StatusRequestEntityTooLarge || over.Error == nil || over.Error.Message != message {
			t.Errorf("MCP: %d %.300s, want %q", over.Status, over.Body, message)
		}
	}

	content := strings.Repeat("A line of a long spec.\n", 1<<20/23)
	spec := ts.do(http.MethodPost, base+"/specs", project.APIKey, map[string]any{"title": "Long", "description": content, "author": "a"})
	if spec.Status != http.StatusCreated || len(spec.Body) < len(content) {
		t.Errorf("a spec of 1 MiB: %d %.300s", spec.Status, spec.Body)
	}
}

// A body that cannot be read is no reason to call the tool.
func TestMCPBodyThatBreaksOff(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	conn, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST /mcp HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{",
		conn.RemoteAddr(), project.APIKey)
	_ = conn.(*net.TCPConn).CloseWrite()
	answer, _ := io.ReadAll(conn)
	if !strings.HasPrefix(string(answer), "HTTP/1.1 400") || !strings.Contains(string(answer), "could not be read") {
		t.Errorf("%s", answer)
	}
}
