// Package version holds the build's identity. The values are set at link time:
//
//	go build -ldflags "-X github.com/splittingatom/hadron/internal/version.Version=v0.2.0 \
//	                   -X github.com/splittingatom/hadron/internal/version.Commit=<sha>"
//
// A plain `go build` leaves the defaults, which mark a development build.
package version

var (
	// Version is the release version, or "dev".
	Version = "dev"
	// Commit is the full git commit SHA the binary was built from, or "unknown".
	Commit = "unknown"
)

// Info is what the API and the CLI report.
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Get returns the build's identity.
func Get() Info {
	return Info{Version: Version, Commit: Commit}
}
