package transfer

import (
	"encoding/json"
	"fmt"
)

// numberNotes does for an older export what migration 034 does for a database:
// it numbers the project's memories in the order they were created and sets the
// project's counter.
func numberNotes(doc *Document) error {
	projects := doc.Table("projects")
	if projects == nil || len(projects.Rows) == 0 {
		return nil
	}
	n, err := numberRows(doc.Table("project_memories"))
	if err != nil {
		return fmt.Errorf("project_memories: %w", err)
	}
	projects.Rows[0]["note_seq"], _ = json.Marshal(n)
	return nil
}
