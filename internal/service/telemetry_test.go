package service

import (
	"testing"
	"time"
)

// The bucket is the narrowest that keeps a series to 60 points.
func TestTelemetryBucket(t *testing.T) {
	const day = 24 * time.Hour
	for span, want := range map[time.Duration]time.Duration{
		0:                      time.Minute,
		30 * time.Minute:       time.Minute,
		time.Hour:              time.Minute,
		time.Hour + 1:          5 * time.Minute,
		3 * time.Hour:          5 * time.Minute,
		10 * time.Hour:         15 * time.Minute,
		day:                    time.Hour,
		3 * day:                3 * time.Hour,
		7 * day:                3 * time.Hour,
		14 * day:               6 * time.Hour,
		30 * day:               12 * time.Hour,
		60 * day:               day,
		MaxTelemetryDays * day: 7 * day,
		420 * day:              7 * day,
		// Past the widest, the span is cut into 60 equal buckets.
		600 * day: 10*day + time.Second,
	} {
		got := TelemetryBucket(span)
		if got != want {
			t.Errorf("TelemetryBucket(%s) = %s, want %s", span, got, want)
		}
		if got <= 0 || span/got > MaxSeriesPoints {
			t.Errorf("TelemetryBucket(%s) = %s gives %d points, want %d at most", span, got, span/got, MaxSeriesPoints)
		}
	}
}
