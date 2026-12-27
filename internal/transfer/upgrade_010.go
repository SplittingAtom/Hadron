package transfer

import "encoding/json"

// backfillClosedAt does for an older export what migration 010 does for a
// database: a ticket that is already done gets a closed_at. The migration
// takes it from updated_at, the closest record there is of when the ticket was
// closed, and falls back to completed_at and then created_at. closed_by stays
// empty, because nothing recorded who closed it.
func backfillClosedAt(doc *Document) error {
	tickets := doc.Table("tickets")
	if tickets == nil {
		return nil
	}
	for _, row := range tickets.Rows {
		if string(row["status"]) != `"done"` || present(row["closed_at"]) {
			continue
		}
		for _, source := range []string{"updated_at", "completed_at", "created_at"} {
			if present(row[source]) {
				row["closed_at"] = row[source]
				break
			}
		}
	}
	return nil
}

// present reports whether a column holds a value: it is in the row and is not
// null.
func present(v json.RawMessage) bool {
	return len(v) > 0 && string(v) != "null"
}
