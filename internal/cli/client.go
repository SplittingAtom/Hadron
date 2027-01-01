package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

func NewClient() (*Client, error) {
	baseURL := os.Getenv("HADRON_API_URL")
	if baseURL == "" {
		baseURL = "http://localhost:18881"
	}
	apiKey := os.Getenv("HADRON_API_KEY")
	if apiKey == "" {
		return nil, fmt.Errorf("HADRON_API_KEY environment variable is required")
	}

	return NewClientWithConfig(baseURL, apiKey), nil
}

// NewClientWithConfig returns a client for the server at baseURL, with or
// without a slash at its end.
func NewClientWithConfig(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// projectSlug extracts the project slug from HADRON_PROJECT env var.
func projectSlug() string {
	return os.Getenv("HADRON_PROJECT")
}

func (c *Client) do(method, path string, body any) (json.RawMessage, error) {
	data, _, err := c.send(method, path, body)
	return data, err
}

// send issues a request and returns the data of the answer with its HTTP
// status. Some endpoints say with the status whether anything was written:
// 201 for a new record and 200 for one already known.
func (c *Client) send(method, path string, body any) (json.RawMessage, int, error) {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("marshal request: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, c.baseURL+path, reqBody)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		var apiResp struct {
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(respBody, &apiResp) == nil && apiResp.Error != nil {
			return nil, resp.StatusCode, fmt.Errorf("%s: %s", apiResp.Error.Code, apiResp.Error.Message)
		}
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	// 204 No Content and similar empty responses have no envelope.
	if len(respBody) == 0 {
		return nil, resp.StatusCode, nil
	}

	var apiResp struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(respBody, &apiResp); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("parse response: %w", err)
	}

	return apiResp.Data, resp.StatusCode, nil
}

func (c *Client) Get(path string) (json.RawMessage, error) {
	return c.do("GET", path, nil)
}

func (c *Client) Post(path string, body any) (json.RawMessage, error) {
	return c.do("POST", path, body)
}

func (c *Client) Patch(path string, body any) (json.RawMessage, error) {
	return c.do("PATCH", path, body)
}

func (c *Client) Put(path string, body any) (json.RawMessage, error) {
	return c.do("PUT", path, body)
}

func (c *Client) Delete(path string) error {
	_, err := c.do("DELETE", path, nil)
	return err
}
