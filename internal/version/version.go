// Package version holds the version of paner.
package version

import (
	_ "embed"
	"strings"
)

//go:embed version
var version string

// Version is the version of paner, e.g. "0.1.0".
var Version = strings.TrimSpace(version)
