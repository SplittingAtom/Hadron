package handlers

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/splittingatom/hadron/internal/promtext"
	"github.com/splittingatom/hadron/internal/service"
)

// MetricsPath is where the metrics are served.
const MetricsPath = "/api/v1/metrics"

// MetricsHandler serves every project's figures to a Prometheus scraper.
type MetricsHandler struct {
	svc *service.MetricsService
}

func NewMetricsHandler(svc *service.MetricsService) *MetricsHandler {
	return &MetricsHandler{svc: svc}
}

// Get answers a scrape in the Prometheus text exposition format, which is
// the one success of the API that is neither JSON nor Markdown. When the
// figures cannot be read in time it answers 503, in the JSON error envelope:
// a scraper records the scrape as failed and tries again at its next
// interval.
func (h *MetricsHandler) Get(w http.ResponseWriter, r *http.Request) {
	text, err := h.svc.Text(r.Context())
	if err != nil {
		// The cause can hold database text; it goes to the log only. A
		// scraper that went away before the read finished is not a failure.
		if r.Context().Err() == nil {
			slog.Error("metrics scrape failed", "error", err, "request_id", w.Header().Get("X-Request-ID"))
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(service.MetricsCacheFor.Seconds())))
		writeError(w, r, http.StatusServiceUnavailable, "METRICS_UNAVAILABLE",
			"the metrics could not be read from the database in time; scrape again")
		return
	}
	w.Header().Set("Content-Type", promtext.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(text)))
	w.WriteHeader(http.StatusOK)
	w.Write(text)
}
