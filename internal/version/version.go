// Package version says which build this is.
package version

import "runtime/debug"

// String is the version Go recorded: a tag, or a commit's date and hash.
func String() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "development"
}
