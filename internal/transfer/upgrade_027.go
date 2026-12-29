package transfer

import "encoding/json"

// numberSubmissions does for an older export what migration 027 does for a
// database: a gate's submission counter starts at its round.
func numberSubmissions(doc *Document) error {
	gates := doc.Table("gates")
	if gates == nil {
		return nil
	}
	for _, row := range gates.Rows {
		round, ok := row["round"]
		if !ok {
			round = json.RawMessage("0")
		}
		row["submission"] = round
	}
	return nil
}
