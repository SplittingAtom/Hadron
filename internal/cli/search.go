package cli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

func cmdSearch(c *Client, base string, args []string) error {
	params := parseFlags(args)
	var words []string
	for _, a := range args {
		if !strings.HasPrefix(a, "--") {
			words = append(words, a)
		}
	}
	q := strings.TrimSpace(strings.Join(words, " "))
	if q == "" {
		return fmt.Errorf("usage: hadron search \"query text\" [--limit=N]")
	}

	query := "?q=" + url.QueryEscape(q)
	if v, ok := params["limit"]; ok {
		query += "&limit=" + url.QueryEscape(v)
	}

	data, err := c.Get(base + "/tickets/search" + query)
	if err != nil {
		return err
	}

	out, err := FormatSearchResults(data)
	if err != nil {
		return printJSON(data)
	}
	fmt.Println(out)
	return nil
}

// FormatSearchResults renders a ticket search response as a ranked table.
// Shared by the CLI and the MCP server so agents and humans see the same view.
func FormatSearchResults(data json.RawMessage) (string, error) {
	var resp struct {
		Query   string `json:"query"`
		Results []struct {
			ID        string  `json:"id"`
			DisplayID string  `json:"display_id"`
			Status    string  `json:"status"`
			Title     string  `json:"title"`
			Score     float64 `json:"score"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", err
	}

	if len(resp.Results) == 0 {
		return fmt.Sprintf("No similar tickets found for %q. Safe to create a new ticket.", resp.Query), nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Found %d similar ticket(s) for %q:\n", len(resp.Results), resp.Query)
	for _, r := range resp.Results {
		id := r.DisplayID
		if id == "" && len(r.ID) >= 8 {
			id = r.ID[:8]
		}
		fmt.Fprintf(&b, "  %.2f  %-8s  [%s]  %s\n", r.Score, id, r.Status, r.Title)
	}
	b.WriteString("If a high-score match covers this work, do NOT create a duplicate ticket.")
	return b.String(), nil
}
