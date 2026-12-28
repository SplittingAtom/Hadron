package transfer

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// numberSpecsAndRuns does for an older export what migration 018 does for a
// database: it numbers the project's specs and agent runs in the order they
// were created and sets the project's counters, so that a project gets the
// same references whether it was upgraded in place or moved.
func numberSpecsAndRuns(doc *Document) error {
	projects := doc.Table("projects")
	if projects == nil || len(projects.Rows) == 0 {
		return nil
	}
	for name, counter := range map[string]string{"specs": "spec_seq", "agent_runs": "run_seq"} {
		n, err := numberRows(doc.Table(name))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		projects.Rows[0][counter], _ = json.Marshal(n)
	}
	return nil
}

// numberRows sets number on each row, counting from 1 in the order the rows
// were created, and returns how many there are.
func numberRows(data *TableData) (int, error) {
	if data == nil {
		return 0, nil
	}
	type created struct {
		row Row
		at  time.Time
		id  string
	}
	rows := make([]created, len(data.Rows))
	for i, row := range data.Rows {
		rows[i].row = row
		if err := json.Unmarshal(row["created_at"], &rows[i].at); err != nil {
			return 0, fmt.Errorf("export is damaged: row %d created_at: %w", i, err)
		}
		if err := json.Unmarshal(row["id"], &rows[i].id); err != nil {
			return 0, fmt.Errorf("export is damaged: row %d id: %w", i, err)
		}
	}
	sort.Slice(rows, func(a, b int) bool {
		if !rows[a].at.Equal(rows[b].at) {
			return rows[a].at.Before(rows[b].at)
		}
		return rows[a].id < rows[b].id
	})
	for i, r := range rows {
		r.row["number"], _ = json.Marshal(i + 1)
	}
	return len(rows), nil
}
