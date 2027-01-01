// Package compress sends answers gzip-encoded to the clients that take them:
// the API's large answers (Answers), and the rules both it and the web UI's
// files go by (AcceptsGzip, AddVary).
package compress

import (
	"net/http"
	"strconv"
	"strings"
)

// AcceptsGzip reports whether the Accept-Encoding of a request lets the answer
// be gzip-encoded, as RFC 9110 section 12.5.3 reads it: q=0 is a refusal, "*"
// stands for the encodings that are not named, and a request without the header
// has not asked for any. An encoding with a weight that is not one is refused,
// and gzip is not used where the client would rather have the plain form.
func AcceptsGzip(h http.Header) bool {
	gzip, any, identity := -1.0, -1.0, -1.0 // -1: not named
	for _, line := range h.Values("Accept-Encoding") {
		for _, item := range strings.Split(line, ",") {
			name, params, _ := strings.Cut(item, ";")
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "gzip", "x-gzip": // the same, by RFC 9110 section 8.4.1.3
				gzip = weight(params)
			case "*":
				any = weight(params)
			case "identity":
				identity = weight(params)
			}
		}
	}
	if gzip < 0 {
		gzip = any
	}
	return gzip > 0 && gzip >= identity
}

// weight reads ";q=0.5", without its semicolon. No weight is 1.
func weight(params string) float64 {
	params = strings.TrimSpace(params)
	if params == "" {
		return 1
	}
	name, value, _ := strings.Cut(params, "=")
	q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if !strings.EqualFold(strings.TrimSpace(name), "q") || err != nil || !(q >= 0 && q <= 1) {
		return 0
	}
	return q
}

// AddVary tells caches that the answer depends on Accept-Encoding. It belongs
// on the plain form as well as on the compressed one.
func AddVary(h http.Header) { h.Add("Vary", "Accept-Encoding") }
