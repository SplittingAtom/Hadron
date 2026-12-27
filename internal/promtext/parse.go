package promtext

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	metricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
	labelName  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
)

// Parse reads text in the exposition format and returns its families, or the
// first thing that is wrong with it. It is stricter than a scraper: besides
// the syntax it requires what a well-formed exposition has and a scraper may
// let through.
//
//   - every family has one HELP and one TYPE line, HELP first, before its
//     samples, and its samples are together;
//   - a sample belongs to the family declared last: its name is the family's,
//     or for a summary the family's plus _count or _sum;
//   - metric and label names are valid, no label is named twice, and no label
//     name starts with two underscores;
//   - a quantile label appears only on a summary's quantile lines and holds a
//     number;
//   - a counter is not negative and not NaN;
//   - no two samples have the same name and labels;
//   - the text ends with a newline and has no blank or unknown comment lines.
func Parse(text []byte) ([]Family, error) {
	if len(text) > 0 && text[len(text)-1] != '\n' {
		return nil, fmt.Errorf("the text does not end with a newline")
	}
	var families []Family
	declared := map[string]bool{}
	series := map[string]bool{}
	var current *Family
	typed := false

	lines := strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
	if len(text) == 0 {
		lines = nil
	}
	for i, line := range lines {
		fail := func(format string, args ...any) ([]Family, error) {
			return nil, fmt.Errorf("line %d: %s: %q", i+1, fmt.Sprintf(format, args...), line)
		}
		switch {
		case strings.HasPrefix(line, "# HELP "):
			name, help, _ := strings.Cut(strings.TrimPrefix(line, "# HELP "), " ")
			if !metricName.MatchString(name) {
				return fail("invalid metric name in HELP")
			}
			if declared[name] {
				return fail("a second HELP for %s: a family's lines must be together", name)
			}
			if current != nil && !typed {
				return fail("%s has no TYPE line", current.Name)
			}
			text, err := unescape(help, false)
			if err != nil {
				return fail("%v", err)
			}
			declared[name] = true
			families = append(families, Family{Name: name, Help: text})
			current, typed = &families[len(families)-1], false
		case strings.HasPrefix(line, "# TYPE "):
			name, kind, _ := strings.Cut(strings.TrimPrefix(line, "# TYPE "), " ")
			if current == nil || current.Name != name {
				return fail("TYPE without a HELP line for the same metric before it")
			}
			if typed {
				return fail("a second TYPE for %s", name)
			}
			switch Type(kind) {
			case Gauge, Counter, Summary:
				current.Type, typed = Type(kind), true
			default:
				return fail("unknown type %q", kind)
			}
		case line == "" || strings.HasPrefix(line, "#"):
			return fail("a blank line or a comment that is neither HELP nor TYPE")
		default:
			if current == nil || !typed {
				return fail("a sample before its family's HELP and TYPE lines")
			}
			sample, name, err := parseSample(line)
			if err != nil {
				return fail("%v", err)
			}
			suffix, ok := strings.CutPrefix(name, current.Name)
			if !ok || (suffix != "" && (current.Type != Summary || (suffix != "_count" && suffix != "_sum"))) {
				return fail("the sample is not of the family declared before it, %s", current.Name)
			}
			sample.Suffix = suffix
			if err := checkSample(current, sample); err != nil {
				return fail("%v", err)
			}
			key := seriesKey(name, sample.Labels)
			if series[key] {
				return fail("the same series twice")
			}
			series[key] = true
			current.Samples = append(current.Samples, sample)
		}
	}
	if current != nil && !typed {
		return nil, fmt.Errorf("%s has no TYPE line", current.Name)
	}
	return families, nil
}

// checkSample holds a sample to its family's type.
func checkSample(f *Family, s Sample) error {
	quantile := false
	for _, l := range s.Labels {
		if l.Name != "quantile" {
			continue
		}
		quantile = true
		if f.Type != Summary || s.Suffix != "" {
			return fmt.Errorf("a quantile label outside a summary's quantile lines")
		}
		if q, err := strconv.ParseFloat(l.Value, 64); err != nil || q < 0 || q > 1 {
			return fmt.Errorf("the quantile %q is not a number from 0 to 1", l.Value)
		}
	}
	if f.Type == Summary && s.Suffix == "" && !quantile {
		return fmt.Errorf("a summary's line without a quantile label")
	}
	// NaN fails the comparison too, which is wanted: a counter is a number.
	if (f.Type == Counter || s.Suffix == "_count") && !(s.Value >= 0) {
		return fmt.Errorf("a count that is negative or not a number")
	}
	return nil
}

// seriesKey identifies a series whatever order its labels are written in.
func seriesKey(name string, labels []Label) string {
	parts := make([]string, len(labels))
	for i, l := range labels {
		parts[i] = l.Name + "=" + strconv.Quote(l.Value)
	}
	sort.Strings(parts)
	return name + "{" + strings.Join(parts, ",") + "}"
}

// parseSample reads `name{label="value",...} value`. A timestamp is not
// accepted: Hadron writes none.
func parseSample(line string) (Sample, string, error) {
	var s Sample
	end := strings.IndexAny(line, "{ ")
	if end < 0 {
		return s, "", fmt.Errorf("a sample without a value")
	}
	name, rest := line[:end], line[end:]
	if !metricName.MatchString(name) {
		return s, "", fmt.Errorf("invalid metric name %q", name)
	}
	if rest[0] == '{' {
		rest = rest[1:]
		seen := map[string]bool{}
		for {
			eq := strings.Index(rest, `="`)
			if eq < 0 {
				return s, "", fmt.Errorf("a label without a quoted value")
			}
			label := rest[:eq]
			if !labelName.MatchString(label) || strings.HasPrefix(label, "__") {
				return s, "", fmt.Errorf("invalid label name %q", label)
			}
			if seen[label] {
				return s, "", fmt.Errorf("the label %s twice", label)
			}
			seen[label] = true
			rest = rest[eq+2:]
			closing := closingQuote(rest)
			if closing < 0 {
				return s, "", fmt.Errorf("an unterminated label value")
			}
			value, err := unescape(rest[:closing], true)
			if err != nil {
				return s, "", err
			}
			s.Labels = append(s.Labels, Label{Name: label, Value: value})
			rest = rest[closing+1:]
			if strings.HasPrefix(rest, ",") {
				rest = rest[1:]
				continue
			}
			if strings.HasPrefix(rest, "}") {
				rest = rest[1:]
				break
			}
			return s, "", fmt.Errorf("expected , or } after a label value")
		}
		if len(s.Labels) == 0 {
			return s, "", fmt.Errorf("empty braces")
		}
	}
	number, ok := strings.CutPrefix(rest, " ")
	if !ok || number == "" || strings.ContainsAny(number, " \t") {
		return s, "", fmt.Errorf("expected one space and a value after the name and labels")
	}
	value, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return s, "", fmt.Errorf("the value %q is not a number", number)
	}
	s.Value = value
	return s, name, nil
}

// closingQuote finds the quote that ends a label value: the first one that
// is not escaped.
func closingQuote(s string) int {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// unescape undoes the format's escapes: \\ and \n, and \" in a label value.
// A raw newline cannot occur (the text was split on them); any other escape
// is an error.
func unescape(s string, label bool) (string, error) {
	if !strings.Contains(s, `\`) {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch {
		case i < len(s) && s[i] == '\\':
			b.WriteByte('\\')
		case i < len(s) && s[i] == 'n':
			b.WriteByte('\n')
		case i < len(s) && s[i] == '"' && label:
			b.WriteByte('"')
		default:
			return "", fmt.Errorf("an invalid escape in %q", s)
		}
	}
	return b.String(), nil
}
