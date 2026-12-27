package transfer

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

// assignCode gives a project that has no code one, and numbers its tickets
// CODE-1, CODE-2, ... in the order they were created. The project's ticket
// counter is set to the number of tickets, so the next ticket created after
// the import continues the sequence.
//
// A project created before a code was required has tickets with no display
// ids, and lane and wave ids are built from the code, so such a project needs
// one before it can use them.
func assignCode(doc *Document, code string) error {
	if !models.ValidProjectCode(code) {
		return fmt.Errorf("code %q is not valid: %s", code, models.ProjectCodeRule)
	}
	project := doc.Table("projects").Rows[0]
	if existing := string(project["code"]); existing != "null" && existing != "" {
		return fmt.Errorf("the project already has code %s; a code can be assigned only to a project that has none", existing)
	}

	type numbered struct {
		row     Row
		created time.Time
		id      string
	}
	var tickets []numbered
	if data := doc.Table("tickets"); data != nil {
		for i, row := range data.Rows {
			var created time.Time
			var id string
			if err := json.Unmarshal(row["created_at"], &created); err != nil {
				return fmt.Errorf("export is damaged: ticket %d created_at: %w", i, err)
			}
			if err := json.Unmarshal(row["id"], &id); err != nil {
				return fmt.Errorf("export is damaged: ticket %d id: %w", i, err)
			}
			tickets = append(tickets, numbered{row: row, created: created, id: id})
		}
	}
	sort.Slice(tickets, func(a, b int) bool {
		if !tickets[a].created.Equal(tickets[b].created) {
			return tickets[a].created.Before(tickets[b].created)
		}
		return tickets[a].id < tickets[b].id
	})
	for i, t := range tickets {
		t.row["display_id"], _ = json.Marshal(fmt.Sprintf("%s-%d", code, i+1))
	}

	project["code"], _ = json.Marshal(code)
	project["ticket_seq"], _ = json.Marshal(len(tickets))
	doc.Project.Code = &code
	return nil
}
