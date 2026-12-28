package repository

import "strings"

// hasWords is the condition that every one of a list of patterns, held as a
// text array in the given placeholder, is found in at least one of columns.
// An empty list matches everything.
func hasWords(placeholder string, columns ...string) string {
	return `NOT EXISTS (SELECT 1 FROM unnest(` + placeholder + `::text[]) AS word
		WHERE concat_ws(' ', ` + strings.Join(columns, ", ") + `) NOT ILIKE word)`
}

// wordPatterns turns words into patterns that match them anywhere, as they
// are written: % and _ are not wildcards.
func wordPatterns(words []string) []string {
	escape := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = "%" + escape.Replace(w) + "%"
	}
	return out
}
