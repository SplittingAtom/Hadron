package transfer

import "encoding/json"

// markCostsEstimated does for an older export what migration 014 does for a
// database: every ticket cost recorded before measured and estimated figures
// were told apart is marked estimated in full. The totals are not changed.
func markCostsEstimated(doc *Document) error {
	tickets := doc.Table("tickets")
	if tickets == nil {
		return nil
	}
	for _, row := range tickets.Rows {
		if !present(row["cost"]) {
			continue
		}
		var cost map[string]json.RawMessage
		if err := json.Unmarshal(row["cost"], &cost); err != nil || cost == nil {
			continue // not an object: the migration leaves such a value alone too
		}
		part := map[string]json.RawMessage{}
		for _, field := range []string{"tokens_in", "tokens_out", "dollars"} {
			part[field] = json.RawMessage("0")
			if present(cost[field]) {
				part[field] = cost[field]
			}
		}
		estimated, err := json.Marshal(part)
		if err != nil {
			return err
		}
		cost["estimated"] = estimated
		cost["measured"] = json.RawMessage(`{"dollars":0,"tokens_in":0,"tokens_out":0}`)
		updated, err := json.Marshal(cost)
		if err != nil {
			return err
		}
		row["cost"] = updated
	}
	return nil
}
