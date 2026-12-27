package cli

import (
	"encoding/json"
	"testing"
)

func TestTelemetryLine(t *testing.T) {
	for name, tc := range map[string]struct{ data, want string }{
		"a lane under way": {
			`{"lane":{"display_id":"HDN-L3","status":"active"},
			  "progress":{"tickets":5,"done":2,"cancelled":1,"percent_done":50},
			  "stages":[{"stage":"build","count":4,"p50_seconds":5400},{"stage":"lead_time","count":3,"p50_seconds":13800}],
			  "cost":{"total":{"dollars":10.5,"count":5}},
			  "concurrency":{"cap":2,"running":1},
			  "health":{"stale_lanes":0,"overdue_runs":1}}`,
			"lane HDN-L3 active: 2/4 done (50%), lead time p50 3h50m (n=3), cost $10.50 over 5 runs, running 1/2, 1 overdue, not stale",
		},
		"a stale lane with nothing merged": {
			`{"lane":{"display_id":"HDN-L4","status":"active"},
			  "progress":{"tickets":3,"done":0,"cancelled":0,"percent_done":0},
			  "stages":[{"stage":"lead_time","count":0,"p50_seconds":null}],
			  "cost":{"total":{"dollars":0.25,"count":1}},
			  "concurrency":{"cap":3,"running":0},
			  "health":{"stale_lanes":1,"overdue_runs":0}}`,
			"lane HDN-L4 active: 0/3 done (0%), lead time p50 -, cost $0.25 over 1 run, running 0/3, STALE",
		},
	} {
		var view telemetryView
		if err := json.Unmarshal([]byte(tc.data), &view); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := telemetryLine(&view); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
}
