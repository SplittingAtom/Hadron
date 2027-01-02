package models

import (
	"math"
	"testing"
)

func measured(value float64, samples int) *BenchmarkMeasurement {
	return &BenchmarkMeasurement{Value: value, Samples: &samples}
}

// result is one measured once, or twice.
func result(values ...float64) *BenchmarkResult {
	r := &BenchmarkResult{First: measured(values[0], 20)}
	if len(values) > 1 {
		r.Second = measured(values[1], 20)
	}
	return r
}

func TestJudgeBenchmark(t *testing.T) {
	number := func(v float64) *float64 { return &v }
	lower := Benchmark{Kind: BenchmarkTimed, Better: LowerIsBetter, LimitPercent: 15}
	higher := Benchmark{Kind: BenchmarkTimed, Better: HigherIsBetter, LimitPercent: 15}
	held := func(b Benchmark, target float64, approved bool) Benchmark {
		b.Target, b.TargetApproved = &target, approved
		return b
	}
	for name, c := range map[string]struct {
		b        Benchmark
		baseline *float64
		newest   *BenchmarkResult
		state    BenchmarkState
		over     bool
		change   *float64
	}{
		"no run":                            {lower, nil, nil, BenchmarkNew, false, nil},
		"no run with a baseline":            {lower, number(100), nil, BenchmarkNew, false, nil},
		"no baseline":                       {lower, nil, result(100, 100), BenchmarkNew, false, nil},
		"no baseline, over target":          {held(lower, 90, true), nil, result(100, 100), BenchmarkNew, true, nil},
		"failed":                            {held(lower, 90, true), number(100), &BenchmarkResult{Error: "timeout"}, BenchmarkFailed, false, nil},
		"the same":                          {lower, number(100), result(100, 100), BenchmarkSteady, false, number(0)},
		"at the limit, for all rounding":    {lower, number(100), result(115, 130), BenchmarkSteady, false, number(15)},
		"over the limit in both":            {lower, number(100), result(116, 130), BenchmarkWorse, false, number(16)},
		"over the limit in the first only":  {lower, number(100), result(200, 101), BenchmarkSteady, false, number(1)},
		"over the limit in the second only": {lower, number(100), result(101, 200), BenchmarkSteady, false, number(1)},
		"better in both":                    {lower, number(100), result(80, 84), BenchmarkImproved, false, number(-20)},
		"better in one":                     {lower, number(100), result(80, 86), BenchmarkSteady, false, number(-20)},
		"measured once":                     {lower, number(100), result(120), BenchmarkWorse, false, number(20)},
		"higher is better, worse":           {higher, number(100), result(84, 80), BenchmarkWorse, false, number(-16)},
		"higher is better, one is fine":     {higher, number(100), result(85, 50), BenchmarkSteady, false, number(-15)},
		"higher is better, better":          {higher, number(100), result(116, 120), BenchmarkImproved, false, number(20)},
		"over target and steady":            {held(lower, 90, true), number(100), result(100, 101), BenchmarkSteady, true, number(0)},
		"over target in one only":           {held(lower, 90, true), number(100), result(90, 101), BenchmarkSteady, false, number(-10)},
		"a proposed target is not missed":   {held(lower, 90, false), number(100), result(100, 101), BenchmarkSteady, false, number(0)},
		"under a higher target":             {held(higher, 99, true), number(98), result(98, 98), BenchmarkSteady, true, number(0)},
		"a baseline of 0":                   {lower, number(0), result(0, 0), BenchmarkSteady, false, nil},
		"anything over a baseline of 0":     {lower, number(0), result(0.1, 0.1), BenchmarkWorse, false, nil},
		"too far apart for a change":        {lower, number(1e-300), result(1e15, 1e15), BenchmarkWorse, false, nil},
	} {
		got := JudgeBenchmark(&c.b, c.baseline, c.newest)
		same := (got.ChangePercent == nil) == (c.change == nil) && (c.change == nil || math.Abs(*got.ChangePercent-*c.change) < 1e-9)
		if got.State != c.state || got.OverTarget != c.over || !same {
			t.Errorf("%s: %s, over target %v, change %v", name, got.State, got.OverTarget, got.ChangePercent)
		}
		if got.Bad() != (c.state == BenchmarkWorse || c.over) {
			t.Errorf("%s: Bad() = %v", name, got.Bad())
		}
	}
}

func TestComparable(t *testing.T) {
	few, enough, unsaid := measured(1, 4), measured(1, 5), &BenchmarkMeasurement{Value: 1}
	for _, c := range []struct {
		kind          BenchmarkKind
		first, second *BenchmarkMeasurement
		want          bool
	}{
		{BenchmarkTimed, enough, enough, true}, {BenchmarkTimed, few, enough, false}, {BenchmarkTimed, enough, few, false},
		{BenchmarkTimed, enough, nil, false}, {BenchmarkTimed, unsaid, enough, false},
		{BenchmarkObserved, enough, nil, true}, {BenchmarkObserved, few, nil, false},
		{BenchmarkExact, unsaid, nil, true}, {BenchmarkExact, nil, nil, false}, {BenchmarkObserved, nil, nil, false},
	} {
		if got := c.kind.Comparable(c.first, c.second); got != c.want {
			t.Errorf("%s %+v %+v: %v", c.kind, c.first, c.second, got)
		}
	}
}

func TestMedian(t *testing.T) {
	for _, c := range []struct {
		values []float64
		want   float64
	}{{[]float64{3}, 3}, {[]float64{9, 1, 5}, 5}, {[]float64{4, 1, 2, 9}, 3}} {
		if got := Median(c.values); got != c.want {
			t.Errorf("Median(%v) = %v, want %v", c.values, got, c.want)
		}
	}
}

func TestShortRefOfABenchmark(t *testing.T) {
	kind, code, number, ok := ParseShortRef("hdn-b3")
	if kind != ShortRefBenchmark || code != "HDN" || number != 3 || !ok || kind.Example() != "HDN-B3" {
		t.Errorf("%s %s %d %v", kind, code, number, ok)
	}
}
