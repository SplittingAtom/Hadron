package promtext

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestEncode(t *testing.T) {
	gauge := Family{Name: "things", Help: "Things, by \\ kind.\nSecond line.", Type: Gauge}
	gauge.Add(3, "kind", `a "quoted" \ back`+"\nslash", "project", "p")
	gauge.Add(0.5)
	gauge.Add(math.NaN(), "kind", "nan")
	gauge.Add(math.Inf(1), "kind", "up")
	gauge.Add(math.Inf(-1), "kind", "down")
	gauge.Add(123456789012, "kind", "big")
	gauge.Add(1e300, "kind", "huge")
	gauge.Add(0.000001234, "kind", "small")
	summary := Family{Name: "took_seconds", Help: "How long.", Type: Summary}
	summary.Add(1.5, "quantile", "0.5")
	summary.AddSuffixed("_count", 4)
	empty := Family{Name: "nothing_total", Help: "Nothing yet.", Type: Counter}

	got := string(Encode([]Family{gauge, summary, empty}))
	want := `# HELP things Things, by \\ kind.\nSecond line.
# TYPE things gauge
things{kind="a \"quoted\" \\ back\nslash",project="p"} 3
things 0.5
things{kind="nan"} NaN
things{kind="up"} +Inf
things{kind="down"} -Inf
things{kind="big"} 123456789012
things{kind="huge"} 1e+300
things{kind="small"} 1.234e-06
# HELP took_seconds How long.
# TYPE took_seconds summary
took_seconds{quantile="0.5"} 1.5
took_seconds_count 4
# HELP nothing_total Nothing yet.
# TYPE nothing_total counter
`
	if got != want {
		t.Errorf("Encode:\n%s\nwant:\n%s", got, want)
	}

	// What was written is read back as it was, escapes included.
	parsed, err := Parse([]byte(got))
	if err != nil {
		t.Fatalf("Parse of Encode's output: %v", err)
	}
	if len(parsed) != 3 || parsed[0].Help != gauge.Help || parsed[0].Type != Gauge ||
		!reflect.DeepEqual(parsed[0].Samples[0], gauge.Samples[0]) || !math.IsNaN(parsed[0].Samples[2].Value) ||
		parsed[1].Samples[1].Suffix != "_count" || len(parsed[2].Samples) != 0 {
		t.Errorf("parsed = %+v", parsed)
	}
	if again := string(Encode(parsed)); again != got {
		t.Errorf("Encode of what Parse read:\n%s\nwant:\n%s", again, got)
	}
}

func TestParseAcceptsNothing(t *testing.T) {
	if families, err := Parse(nil); err != nil || len(families) != 0 {
		t.Errorf("Parse(nil) = %v, %v", families, err)
	}
}

// Each text is wrong in one way, and Parse says which.
func TestParseRefuses(t *testing.T) {
	const head = "# HELP a_total A.\n# TYPE a_total counter\n"
	cases := []struct{ name, text, want string }{
		{"no final newline", head + `a_total 1`, "does not end with a newline"},
		{"a sample before any family", "a 1\n", "before its family"},
		{"a sample before TYPE", "# HELP a A.\na 1\n", "before its family"},
		{"TYPE without HELP", "# TYPE a gauge\na 1\n", "TYPE without a HELP"},
		{"TYPE of another metric", "# HELP a A.\n# TYPE b gauge\n", "TYPE without a HELP"},
		{"two TYPE lines", head + "# TYPE a_total counter\n", "a second TYPE"},
		{"an unknown type", "# HELP a A.\n# TYPE a histogramme\n", "unknown type"},
		{"HELP without TYPE, then another family", "# HELP a A.\n# HELP b B.\n# TYPE b gauge\n", "a has no TYPE"},
		{"HELP without TYPE at the end", "# HELP a A.\n", "a has no TYPE"},
		{"a family split in two", head + "a_total 1\n# HELP b B.\n# TYPE b gauge\nb 1\n# HELP a_total A.\n", "a second HELP"},
		{"a sample of another family", head + "b_total 1\n", "not of the family"},
		{"a suffix on a counter", head + "a_total_count 1\n", "not of the family"},
		{"an unknown suffix on a summary", "# HELP s S.\n# TYPE s summary\ns_bucket 1\n", "not of the family"},
		{"a blank line", head + "\na_total 1\n", "blank line or a comment"},
		{"a stray comment", head + "# something\n", "blank line or a comment"},
		{"an invalid metric name in HELP", "# HELP 9a A.\n", "invalid metric name"},
		{"an invalid metric name", head + "a-total 1\n", "invalid metric name"},
		{"a bad escape in HELP", "# HELP a A \\q.\n# TYPE a gauge\n", "invalid escape"},
		{"no value", head + "a_total\n", "without a value"},
		{"two spaces", head + "a_total  1\n", "one space and a value"},
		{"a timestamp", head + "a_total 1 1700000000000\n", "one space and a value"},
		{"a value that is not a number", head + "a_total one\n", "not a number"},
		{"an unquoted label value", head + "a_total{x=1} 1\n", "without a quoted value"},
		{"an invalid label name", head + `a_total{9x="1"} 1` + "\n", "invalid label name"},
		{"a reserved label name", head + `a_total{__name__="1"} 1` + "\n", "invalid label name"},
		{"a label twice", head + `a_total{x="1",x="2"} 1` + "\n", "the label x twice"},
		{"an unterminated label value", head + `a_total{x="1} 1` + "\n", "unterminated"},
		{"a bad escape in a label", head + `a_total{x="\t"} 1` + "\n", "invalid escape"},
		{"a dangling escape in a label", head + `a_total{x="a\"} 1` + "\n", "unterminated"},
		{"junk after a label", head + `a_total{x="1";y="2"} 1` + "\n", "expected , or }"},
		{"empty braces", head + `a_total{} 1` + "\n", "without a quoted value"},
		{"a trailing comma", head + `a_total{x="1",} 1` + "\n", "without a quoted value"},
		{"a negative counter", head + "a_total -1\n", "negative or not a number"},
		{"a counter that is not a number", head + "a_total NaN\n", "negative or not a number"},
		{"the same series twice", head + `a_total{x="1",y="2"} 1` + "\n" + `a_total{y="2",x="1"} 2` + "\n", "same series twice"},
		{"quantile on a gauge", "# HELP g G.\n# TYPE g gauge\n" + `g{quantile="0.5"} 1` + "\n", "quantile label outside"},
		{"quantile on a summary's count", "# HELP s S.\n# TYPE s summary\n" + `s_count{quantile="0.5"} 1` + "\n", "quantile label outside"},
		{"a quantile that is not a number", "# HELP s S.\n# TYPE s summary\n" + `s{quantile="p50"} 1` + "\n", "not a number from 0 to 1"},
		{"a summary line without a quantile", "# HELP s S.\n# TYPE s summary\ns 1\n", "without a quantile"},
		{"a negative summary count", "# HELP s S.\n# TYPE s summary\ns_count -2\n", "negative or not a number"},
	}
	for _, c := range cases {
		_, err := Parse([]byte(c.text))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Parse = %v, want an error containing %q", c.name, err, c.want)
		}
	}
}
