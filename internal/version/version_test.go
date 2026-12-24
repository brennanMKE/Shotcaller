package version

import (
	"regexp"
	"testing"
)

// Info.plist and the Windows version resource accept only numbers.
func TestVersion(t *testing.T) {
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(Version) {
		t.Errorf("VERSION is %q, not three numbers", Version)
	}
}
