// Package version holds build metadata injected at link time.
package version

import "fmt"

var (
	// Version is the semantic version of the gateway.
	Version = "0.1.0"
	// Commit is the git commit the binary was built from.
	Commit = "dev"
	// BuildDate is the RFC3339 timestamp of the build.
	BuildDate = "unknown"
)

// String returns a compact human readable build identifier.
func String() string {
	return fmt.Sprintf("%s (%s, %s)", Version, Commit, BuildDate)
}
