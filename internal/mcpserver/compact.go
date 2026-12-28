package mcpserver

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Every result is compact text for a model to read. The rules are in
// Specs/Hadron-MCP-server.md, "Rules that keep it cheap": references and not
// UUIDs, one line a row, no field an agent does not use, and a cap on every
// result with a cursor to get the rest.

// maxTokens is the most a result holds: 2,000 tokens, less some room because
// countTokens is an estimate. CI measures results with a real tokenizer.
const maxTokens = 1800

// pageRows is how many rows a list returns before it gives a cursor.
const pageRows = 20

// countTokens estimates how many tokens a model reads in a text, on the high
// side for prose. It counts a word as one token for every six letters it has,
// a number as one for every three digits, and any other character that is not
// a space as one.
func countTokens(s string) int {
	n, letters, digits := 0, 0, 0
	flush := func() {
		n += (letters+5)/6 + (digits+2)/3
		letters, digits = 0, 0
	}
	for _, r := range s {
		switch {
		case r < utf8.RuneSelf && unicode.IsLetter(r):
			if digits > 0 {
				flush()
			}
			letters++
		case r >= '0' && r <= '9':
			if letters > 0 {
				flush()
			}
			digits++
		case r == ' ':
			flush()
		default:
			flush()
			n++
		}
	}
	flush()
	return n
}

// fit returns how many bytes of s, from its start, hold at most budget
// tokens. It ends at a line or a word when there is one in the second half.
func fit(s string, budget int) int {
	if countTokens(s) <= budget {
		return len(s)
	}
	low, high := 0, len(s)
	for low < high {
		mid := (low + high + 1) / 2
		if countTokens(s[:mid]) <= budget {
			low = mid
		} else {
			high = mid - 1
		}
	}
	for low > 0 && !utf8.RuneStart(s[low]) {
		low--
	}
	if i := strings.LastIndexByte(s[:low], '\n'); i > low/2 {
		return i + 1
	}
	if i := strings.LastIndexByte(s[:low], ' '); i > low/2 {
		return i + 1
	}
	return low
}

// excerpt cuts a text to a budget and says how much is missing and how to
// read it.
func excerpt(s string, budget int, rest string) string {
	s = strings.TrimSpace(s)
	n := fit(s, budget)
	if n == len(s) {
		return s
	}
	return strings.TrimRight(s[:n], " \n") + fmt.Sprintf("\n[%d more characters: %s]", len(s)-n, rest)
}

// line puts a text on one line of at most max characters.
func line(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:max-1])) + "…"
}

// A cursor is where in a list or a text to go on, as a number. It is good
// for the same call with the same arguments. There is nothing in it to
// expire: the server keeps nothing between calls.

// parseCursor reads a cursor; an empty one is the start.
func parseCursor(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("cursor: %q is not a cursor; send the one the last result ended with, or none to start over", clip(cursor, 40))
	}
	return n, nil
}

// more is the last line of a result that has more to it.
func more(what string, cursor int) string {
	return fmt.Sprintf("(%s: same call with cursor \"%d\")", what, cursor)
}

// list writes a page of a list, one row a line, as many as the cap allows.
// rows start at offset in a list of total. A list that goes on ends with a
// cursor.
func list(head string, rows []string, offset, total int) string {
	var b strings.Builder
	b.WriteString(head)
	used, shown := countTokens(head)+20, 0
	for _, row := range rows {
		cost := countTokens(row) + 1
		if shown > 0 && used+cost > maxTokens {
			break
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(row)
		used += cost
		shown++
	}
	if next := offset + shown; next < total {
		b.WriteString("\n" + more(fmt.Sprintf("%d more", total-next), next))
	}
	return b.String()
}

// pages writes a long text from cursor on, as much as the cap allows, under
// a head that is repeated on every page.
func pages(head, text string, cursor int) (string, error) {
	text = strings.TrimSpace(text)
	if cursor > len(text) || (cursor < len(text) && !utf8.RuneStart(text[cursor])) {
		return "", fmt.Errorf("cursor: \"%d\" is not in this text; leave it out to start over", cursor)
	}
	rest := text[cursor:]
	n := fit(rest, maxTokens-countTokens(head)-20)
	out := head
	if out != "" {
		out += "\n"
	}
	out += strings.TrimRight(rest[:n], " \n")
	if n < len(rest) {
		out += "\n" + more(fmt.Sprintf("%d more characters", len(rest)-n), cursor+n)
	}
	return out, nil
}

// age is how long ago something happened, in one unit.
func age(now, then time.Time) string {
	switch d := now.Sub(then); {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// joined puts the parts that are not empty side by side.
func joined(separator string, parts ...string) string {
	kept := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, separator)
}

// labelled is "name value", or nothing without a value.
func labelled(name, value string) string {
	if value == "" {
		return ""
	}
	return name + " " + value
}
