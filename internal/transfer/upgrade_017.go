package transfer

import "encoding/json"

// clearRequiredGates does for an older export what migration 017 does for a
// database: before it there were no gates, so a lane's requires_gate_id named
// nothing, and the migration clears it before adding the foreign key. An
// export that kept such a value could not be imported.
func clearRequiredGates(doc *Document) error {
	lanes := doc.Table("lanes")
	if lanes == nil {
		return nil
	}
	for _, row := range lanes.Rows {
		if _, ok := row["requires_gate_id"]; ok {
			row["requires_gate_id"] = json.RawMessage("null")
		}
	}
	return nil
}
