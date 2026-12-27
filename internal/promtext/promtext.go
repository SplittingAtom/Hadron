// Package promtext writes metrics in the Prometheus text exposition format,
// version 0.0.4, and reads them back strictly.
//
// Hadron computes a handful of metric families from the database on each
// scrape. That needs an encoder and nothing else of a metrics library (no
// registry, no collectors, no process metrics), so the encoder is written
// here rather than taken from a dependency. Parse is the other half: the
// tests hold every scrape to the format with it.
package promtext

import (
	"bytes"
	"math"
	"strconv"
	"strings"
)

// ContentType is the media type of the text format.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// Type is a metric family's type.
type Type string

const (
	Gauge   Type = "gauge"
	Counter Type = "counter"
	Summary Type = "summary"
)

// Label is one label of a sample.
type Label struct {
	Name, Value string
}

// Sample is one line of a family. Suffix is empty except for the lines a
// summary has beside its quantiles: "_count" and "_sum".
type Sample struct {
	Suffix string
	Labels []Label
	Value  float64
}

// Family is one metric with its HELP and TYPE lines and its samples, which
// the format wants together.
type Family struct {
	Name    string
	Help    string
	Type    Type
	Samples []Sample
}

// Add appends a sample. labels are name and value pairs, in the order they
// are written.
func (f *Family) Add(value float64, labels ...string) {
	f.AddSuffixed("", value, labels...)
}

// AddSuffixed appends a sample of the series name plus suffix.
func (f *Family) AddSuffixed(suffix string, value float64, labels ...string) {
	s := Sample{Suffix: suffix, Value: value, Labels: make([]Label, 0, len(labels)/2)}
	for i := 0; i+1 < len(labels); i += 2 {
		s.Labels = append(s.Labels, Label{Name: labels[i], Value: labels[i+1]})
	}
	f.Samples = append(f.Samples, s)
}

var (
	helpEscaper  = strings.NewReplacer(`\`, `\\`, "\n", `\n`)
	labelEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`)
)

// Encode writes the families in the order given. A family with no sample
// still gets its HELP and TYPE lines, so a reader of the output sees that
// the metric exists.
func Encode(families []Family) []byte {
	var b bytes.Buffer
	for _, f := range families {
		b.WriteString("# HELP " + f.Name + " " + helpEscaper.Replace(f.Help) + "\n")
		b.WriteString("# TYPE " + f.Name + " " + string(f.Type) + "\n")
		for _, s := range f.Samples {
			b.WriteString(f.Name + s.Suffix)
			for i, l := range s.Labels {
				if i == 0 {
					b.WriteByte('{')
				} else {
					b.WriteByte(',')
				}
				b.WriteString(l.Name + `="` + labelEscaper.Replace(l.Value) + `"`)
			}
			if len(s.Labels) > 0 {
				b.WriteByte('}')
			}
			b.WriteString(" " + formatValue(s.Value) + "\n")
		}
	}
	return b.Bytes()
}

// formatValue writes a number the way the format spells it. A whole number
// is written in full (14700000, not 1.47e+07) for as long as a float64 holds
// it exactly.
func formatValue(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1<<53 {
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
