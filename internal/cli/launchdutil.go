package cli

// Generic launchd helpers shared by the relay installer, the listener
// check and the doctor: reading LaunchAgent plists and asking launchctl
// what is loaded. They know nothing of any one service.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const plutilBin = "/usr/bin/plutil"

// launchdOps is the part of launchctl refresh uses.
type launchdOps interface {
	Loaded(label string) bool
	Bootout(label string) error
	Bootstrap(path string) error
}

type launchJob struct {
	target     string   // the binary that ends up running
	args       []string // its arguments
	hasProgram bool     // the plist names its program with the Program key
}

func parseJob(m map[string]any) (launchJob, bool) {
	args, ok := stringList(m["ProgramArguments"])
	prog, hasProgram := m["Program"].(string)
	if !hasProgram {
		if !ok || len(args) == 0 {
			return launchJob{}, false
		}
		prog, args = args[0], args[1:]
	} else if len(args) > 0 {
		args = args[1:] // with Program, ProgramArguments[0] is only argv[0]
	}
	return launchJob{target: prog, args: args, hasProgram: hasProgram}, true
}

func (j launchJob) runs(exe string) bool {
	resolved, err := filepath.EvalSymlinks(j.target)
	return err == nil && resolved == exe
}

func readPlistJSON(path string) (map[string]any, error) {
	out, err := exec.Command(plutilBin, "-convert", "json", "-o", "-", path).Output()
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func stringList(v any) ([]string, bool) {
	xs, ok := v.([]any)
	if !ok {
		return nil, false
	}
	var s []string
	for _, x := range xs {
		str, ok := x.(string)
		if !ok {
			return nil, false
		}
		s = append(s, str)
	}
	return s, true
}

// launchAgentPrefix starts the file name of every LaunchAgent tincan writes.
const launchAgentPrefix = "com.agenttincan."

// launchAgentPlists lists tincan's LaunchAgent plists under home: every
// com.agenttincan.* plist, and any other regular plist whose program is exe,
// such as a relay
// service an operator wrote by hand under a label of their own. Other
// plists are left out, so refresh never touches or reports them, and so are
// hidden files (refresh's own staging files), copies that reuse a tincan
// label, and a second plist for a label already listed.
func launchAgentPlists(home, exe string) []string {
	paths, _ := filepath.Glob(filepath.Join(home, "Library", "LaunchAgents", "*.plist"))
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		if strings.HasPrefix(filepath.Base(p), launchAgentPrefix) {
			out = append(out, p)
			seen[plistLabel(p)] = true
		}
	}
	if exe == "" {
		return out
	}
	type cand struct {
		path, label string
	}
	var named, other []cand
	for _, p := range paths {
		base := filepath.Base(p)
		if strings.HasPrefix(base, launchAgentPrefix) || strings.HasPrefix(base, ".") {
			continue
		}
		if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		m, err := readPlistJSON(p)
		if err != nil {
			continue
		}
		label, _ := m["Label"].(string)
		if label == "" || strings.HasPrefix(label, launchAgentPrefix) {
			continue
		}
		if j, ok := parseJob(m); ok && j.runs(exe) {
			if plistLabel(p) == label {
				named = append(named, cand{p, label})
			} else {
				other = append(other, cand{p, label})
			}
		}
	}
	// A file named for its label is the real service; a copy such as
	// "<label> copy.plist" sorts before it, so it is only taken when no
	// file carries the label's own name.
	for _, c := range append(named, other...) {
		if !seen[c.label] {
			out = append(out, c.path)
			seen[c.label] = true
		}
	}
	return out
}

func plistLabel(path string) string { return strings.TrimSuffix(filepath.Base(path), ".plist") }

// loginItemsEnv is what the doctor's login items check reads.
type loginItemsEnv struct {
	home, exe   string
	embedded    bool                      // this build carries Agent Tincan.app
	validateApp func(app string) error    // the installed app's signature
	signed      func(exe string) error    // exe satisfies the launcher's requirement
	liveProgram func(label string) string // the program a loaded job runs, "" if not loaded
}
type launchctl struct{ uid int }

func (l launchctl) target(label string) string { return fmt.Sprintf("gui/%d/%s", l.uid, label) }

func (l launchctl) Loaded(label string) bool {
	return exec.Command("/bin/launchctl", "print", l.target(label)).Run() == nil
}

// Program is the program launchd runs for a loaded job, "" if not loaded.
func (l launchctl) Program(label string) string {
	out, err := exec.Command("/bin/launchctl", "print", l.target(label)).Output()
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(out)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "program = "); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (l launchctl) Bootout(label string) error {
	if out, err := exec.Command("/bin/launchctl", "bootout", l.target(label)).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (l launchctl) Bootstrap(path string) error {
	if out, err := exec.Command("/bin/launchctl", "bootstrap", fmt.Sprintf("gui/%d", l.uid), path).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
