package githubsync

import (
	"regexp"
	"strings"
)

// Mention is a ticket a pull request names.
type Mention struct {
	// Key is the ticket's display id in capitals, as in HDN-12.
	Key string
	// Partial says the pull request names the ticket as partial: it does
	// part of the ticket's work, or only refers to it. Such a pull request
	// is noted in the ticket's log and never moves the ticket.
	Partial bool
}

// MaxTicketsPerPullRequest is how many tickets one pull request may name in
// full. A pull request that names more (a release, a changelog, a list) is
// logged on each and moves none: closing a dozen tickets on the word of one
// description is more than a list of ids should do.
const MaxTicketsPerPullRequest = 10

// partialMarker matches the end of the text that comes before a ticket key
// when the key is named as partial. These are the words:
//
//	part of              refs, ref, references     related to, relates to
//	see, see also        towards, toward           follow-up to|for|on (also followup, follow up)
//	prepares, prepares for, preparation for
//	partial, partially, partly, each with up to two words after it
//	    ("partially fixes HDN-12", "partial work for HDN-12")
//
// A colon and a # may stand between the words and the key ("Refs: #HDN-12"
// is not a form GitHub uses, but it costs nothing).
var partialMarker = regexp.MustCompile(`(?i)(?:\b(?:part\s+of|refs?|references|related\s+to|relates\s+to|see(?:\s+also)?|towards?|follow(?:-|\s)?up\s+(?:to|for|on)|prepares(?:\s+for)?|preparation\s+for)|\b(?:partial(?:ly)?|partly)(?:\s+[a-z]+){0,2})\s*:?\s*#?$`)

// closingMarker matches the end of the text that comes before a ticket key
// when the pull request's description says it finishes the ticket. These are
// GitHub's own closing words: close, closes, closed, fix, fixes, fixed,
// resolve, resolves, resolved.
var closingMarker = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s*:?\s*#?$`)

// codeSpan matches a fenced code block or an inline code span of a Markdown
// description. A key inside one is an example ("`hadron close HDN-1`"), not
// a ticket the pull request is about, and is not read.
var codeSpan = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")

// Mentions finds the tickets of the project with the given code that a pull
// request names, in the order they first appear in its title, its branch and
// its body. This is the whole rule:
//
//   - A ticket is named by its key, the project's code, a hyphen and the
//     number, in any case: HDN-12, hdn-12. The key stands alone: a letter or
//     digit directly before it, or a digit, letter after the number, makes it
//     something else (XHDN-12 and HDN-12a are not HDN-12). Another project's
//     keys are not read at all.
//   - In the branch name every key names its ticket in full: a branch
//     hdn-12-fix-login is the work of HDN-12.
//   - In the title and the body a key is partial when a partial word (see
//     partialMarker) comes directly before it on the same line, or before a
//     list it is in: in "Refs HDN-12, HDN-13 and HDN-14" all three are
//     partial.
//   - Any other mention in the title is in full ("HDN-12: fix login",
//     "(HDN-12)").
//   - In the body a key names its ticket in full only after a closing word
//     (see closingMarker), which covers a list as a partial word does:
//     "Closes HDN-12 and HDN-13". A description talks about other tickets
//     all the time ("HDN-98 made the session UTC"), and that is not a claim
//     to be their work: a key the body only mentions is partial, unless the
//     title or the branch names the ticket in full, when the mention says
//     nothing more.
//   - Code in the body, fenced or in backticks, is not read at all.
//   - A ticket named as partial by a partial word anywhere in the title or
//     body is partial for the pull request, whatever the branch is called and
//     however else it is named: the author said the work is not all of the
//     ticket.
//   - More than MaxTicketsPerPullRequest tickets named in full makes every
//     one of them partial.
func Mentions(code, title, body, branch string) []Mention {
	if code == "" {
		return nil
	}
	key := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(code) + `-([0-9]+)`)
	listed := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(code) + `-[0-9]+\s*(?:,\s*and\b|,|\band\b|&|/|\+)\s*#?$`)

	var order []string
	partial := map[string]bool{}
	seen := map[string]bool{}
	whole := map[string]bool{}
	const (
		inTitle = iota
		inBranch
		inBody
	)
	scan := func(text string, where int) {
		for _, line := range strings.Split(text, "\n") {
			for _, at := range key.FindAllStringSubmatchIndex(line, -1) {
				if at[0] > 0 && alphanumeric(line[at[0]-1]) {
					continue
				}
				if at[1] < len(line) && alphanumeric(line[at[1]]) {
					continue
				}
				name := strings.ToUpper(code) + "-" + strings.TrimLeft(line[at[2]:at[3]], "0")
				if strings.HasSuffix(name, "-") {
					continue // the number was zero
				}
				if !seen[name] {
					seen[name] = true
					order = append(order, name)
				}
				if where == inBranch {
					whole[name] = true
					continue
				}
				// Step back over the keys listed before this one.
				before := line[:at[0]]
				for {
					cut := listed.FindStringIndex(before)
					if cut == nil {
						break
					}
					before = before[:cut[0]]
				}
				switch {
				case partialMarker.MatchString(before):
					partial[name] = true
				case where == inTitle || closingMarker.MatchString(before):
					whole[name] = true
				}
			}
		}
	}
	scan(title, inTitle)
	scan(branch, inBranch)
	scan(codeSpan.ReplaceAllString(body, " "), inBody)
	for _, name := range order {
		if !whole[name] {
			partial[name] = true
		}
	}

	full := 0
	for _, name := range order {
		if !partial[name] {
			full++
		}
	}
	mentions := make([]Mention, len(order))
	for i, name := range order {
		mentions[i] = Mention{Key: name, Partial: partial[name] || full > MaxTicketsPerPullRequest}
	}
	return mentions
}

func alphanumeric(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
