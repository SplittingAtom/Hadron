package models

import (
	"math"
	"slices"
)

// This file is the one place that says how a benchmark stands. It is plain
// calculation: what is stored is read elsewhere and handed in.

// BenchmarkBetter says which way a benchmark's number should go.
type BenchmarkBetter string

const (
	LowerIsBetter  BenchmarkBetter = "lower"
	HigherIsBetter BenchmarkBetter = "higher"
)

func (BenchmarkBetter) EnumName() string { return "direction" }
func (BenchmarkBetter) EnumValues() []string {
	return enumStrings([]BenchmarkBetter{LowerIsBetter, HigherIsBetter})
}

// Looser reports whether b is a worse number than a.
func (d BenchmarkBetter) Looser(a, b float64) bool {
	if d == HigherIsBetter {
		return b < a
	}
	return b > a
}

// best and worst are the better and the worse of two numbers.
func (d BenchmarkBetter) best(a, b float64) float64 {
	if d.Looser(a, b) {
		return a
	}
	return b
}

func (d BenchmarkBetter) worst(a, b float64) float64 {
	if d.Looser(a, b) {
		return b
	}
	return a
}

// BenchmarkKind is how a benchmark's number comes about.
type BenchmarkKind string

const (
	BenchmarkTimed    BenchmarkKind = "timed"
	BenchmarkExact    BenchmarkKind = "exact"
	BenchmarkObserved BenchmarkKind = "observed"
)

func (BenchmarkKind) EnumName() string { return "benchmark kind" }
func (BenchmarkKind) EnumValues() []string {
	return enumStrings([]BenchmarkKind{BenchmarkTimed, BenchmarkExact, BenchmarkObserved})
}

// DefaultLimit is how much worse than its baseline, in percent, a benchmark of
// the kind may be unless another limit is set.
func (k BenchmarkKind) DefaultLimit() float64 {
	if k == BenchmarkExact {
		return 5
	}
	return 15
}

// MinBenchmarkSamples is the fewest samples of a timed measurement, and events
// of an observed one, that are compared.
const MinBenchmarkSamples = 5

// Comparable reports whether measurements of the kind have samples enough to be
// compared.
func (k BenchmarkKind) Comparable(first, second *BenchmarkMeasurement) bool {
	enough := func(m *BenchmarkMeasurement) bool {
		return m != nil && m.Samples != nil && *m.Samples >= MinBenchmarkSamples
	}
	switch k {
	case BenchmarkTimed:
		return enough(first) && enough(second)
	case BenchmarkObserved:
		return enough(first)
	}
	return first != nil
}

// CountingValue is the result that counts: the better of the two measurements,
// so that a slowdown needs both. It is nil when nothing was measured.
func (d BenchmarkBetter) CountingValue(first, second *BenchmarkMeasurement) *float64 {
	if first == nil {
		return nil
	}
	value := first.Value
	if second != nil {
		value = d.best(value, second.Value)
	}
	return &value
}

// BenchmarkState is how a benchmark stands against its baseline.
type BenchmarkState string

const (
	BenchmarkNew      BenchmarkState = "new"
	BenchmarkSteady   BenchmarkState = "steady"
	BenchmarkImproved BenchmarkState = "better"
	BenchmarkWorse    BenchmarkState = "worse"
	BenchmarkFailed   BenchmarkState = "failed"
)

func (BenchmarkState) EnumName() string { return "benchmark state" }
func (BenchmarkState) EnumValues() []string {
	return enumStrings([]BenchmarkState{BenchmarkNew, BenchmarkSteady, BenchmarkImproved, BenchmarkWorse, BenchmarkFailed})
}

// BenchmarkVerdict is how a benchmark stands. It can be over target in any
// state but failed.
type BenchmarkVerdict struct {
	State         BenchmarkState `json:"state" doc:"new until there is a baseline; failed when the newest run could not measure it. Results with too few samples are passed over."`
	OverTarget    bool           `json:"over_target" doc:"Whether the result misses the approved target. A proposed one cannot be missed."`
	ChangePercent *float64       `json:"change_percent" doc:"The result against the baseline, in percent of it: 20 is a fifth more. null without both, for a baseline of 0, and when the two are too far apart for a number."`
}

// Bad reports whether it is worse or over target.
func (v BenchmarkVerdict) Bad() bool { return v.State == BenchmarkWorse || v.OverTarget }

// JudgeBenchmark works out how b stands from the baseline in force, nil for
// none, and the newest result that failed or was compared, nil for none.
func JudgeBenchmark(b *Benchmark, baseline *float64, newest *BenchmarkResult) BenchmarkVerdict {
	v := BenchmarkVerdict{State: BenchmarkNew}
	if newest == nil {
		return v
	}
	value := b.Better.CountingValue(newest.First, newest.Second)
	if value == nil {
		v.State = BenchmarkFailed
		return v
	}
	v.OverTarget = b.Target != nil && b.TargetApproved && b.Better.beyond(*b.Target, *value)
	if baseline == nil {
		return v
	}
	v.ChangePercent = ChangePercent(*baseline, *value)
	margin := *baseline * b.LimitPercent / 100
	worseThan, betterThan := *baseline+margin, *baseline-margin
	if b.Better == HigherIsBetter {
		worseThan, betterThan = betterThan, worseThan
	}
	// The value that counts is the better one, so when it is worse both are.
	// To be better, the worse one has to be.
	worst := *value
	if newest.Second != nil {
		worst = b.Better.worst(newest.First.Value, newest.Second.Value)
	}
	switch {
	case b.Better.beyond(worseThan, *value):
		v.State = BenchmarkWorse
	case b.Better.beyond(worst, betterThan):
		v.State = BenchmarkImproved
	default:
		v.State = BenchmarkSteady
	}
	return v
}

// ChangePercent is value against baseline, in percent of it. It is nil when that
// is no finite number, which JSON has no way to write: for a baseline of 0, and
// for one so near 0 that the quotient overflows.
func ChangePercent(baseline, value float64) *float64 {
	change := (value - baseline) / baseline * 100
	if math.IsInf(change, 0) || math.IsNaN(change) {
		return nil
	}
	return &change
}

// beyond reports whether value is worse than bound by more than rounding: 15 %
// over 100 is not more than 115, whatever the last bit of the product says.
func (d BenchmarkBetter) beyond(bound, value float64) bool {
	return d.Looser(bound, value) && math.Abs(value-bound) > 1e-9*math.Max(math.Abs(bound), math.Abs(value))
}

// Median is the middle of values, which must not be empty, or the mean of the
// two in the middle.
func Median(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}
