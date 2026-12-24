// Package version holds Shotcaller's version. The app, the runner and the
// packaging scripts all take it from the VERSION file here.
package version

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var file string

// Version is three numbers, such as 0.1.0.
var Version = strings.TrimSpace(file)
