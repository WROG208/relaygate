// Package examples carries the wake scripts that tincan listen install
// writes, embedded from the files the docs link to, so a release can install
// them without a repo checkout. go:embed cannot reach parent folders, which
// is why this package sits beside the scripts.
package examples

import (
	_ "embed"
	"fmt"
	"maps"
	"slices"
)

// WakeLibName is the shared library some wake scripts source from the
// folder they run in.
const WakeLibName = "tincan-wake-lib.sh"

//go:embed lib/tincan-wake-lib.sh
var wakeLib []byte

// WakeScript is one installable wake: its script, the repo file it comes
// from, and what the owner is told before it is installed.
type WakeScript struct {
	Name     string // the --wake value, matching the agent kind
	File     string // file name it is written under
	Source   string // repo path, slash-separated
	Script   []byte
	NeedsLib bool   // sources WakeLibName from its own folder
	Tool     string // the program the wake starts, looked up on the service's PATH
	MacOS    bool   // drives a macOS-only app (cmux), so it is refused elsewhere
	Notice   string // what a woken agent may do with nobody watching
}

var wakes = map[string]WakeScript{}

// WakeNames lists the wakes tincan listen install supports, sorted.
func WakeNames() []string {
	return slices.Sorted(maps.Keys(wakes))
}

// Wake returns the named wake. This fork ships no installable wake
// scripts: the sister agents wake through the relay's wait channel, not
// through a platform wake script, so every name is refused.
func Wake(name string) (WakeScript, error) {
	w, ok := wakes[name]
	if !ok {
		return WakeScript{}, fmt.Errorf("no installable wake %q in this build", name)
	}
	return w, nil
}

// WakeLib returns the shared wake library.
func WakeLib() []byte { return wakeLib }
