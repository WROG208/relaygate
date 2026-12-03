// Package svcdef writes background-service definitions (a launchd agent on
// macOS, a systemd user unit on Linux) for tincan's own services: the relay,
// the relay watchdog and command-wake listeners. It was extracted from the
// history package, whose generic InstallServiceDef machinery the kept
// services already used; the history service itself is gone.
package svcdef

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// basePaths are the OS default bins at the end of a service's PATH. The
// Linux list carries no macOS (Homebrew) paths.
var basePaths = map[string][]string{
	"darwin": {"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"},
	"linux":  {"/usr/local/bin", "/usr/bin", "/bin"},
}

// userBins are per-user bin directories under $HOME where npm, pipx and
// friends put tools, put on a service's PATH before the OS bins.
var userBins = []string{".local/bin", ".npm-global/bin", "bin"}

// ServiceOptions controls InstallServiceDef. Zero fields take the current
// user's values.
type ServiceOptions struct {
	GOOS   string
	Home   string
	Binary string
	// ToolDirs are put on the service's PATH, for a service whose command
	// runs other tools.
	ToolDirs []string
	// UID fills the printed launchctl command (default: os.Getuid()).
	UID int
}

// ServiceResult says what InstallServiceDef wrote and the command that
// starts it. InstallServiceDef never starts or loads the service itself.
type ServiceResult struct {
	Path string
	Next string
}

// fill defaults o's empty fields to the running system and checks the
// binary.
func (o *ServiceOptions) fill() error {
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	if o.Home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		o.Home = h
	}
	if o.Binary == "" {
		b, err := os.Executable()
		if err != nil {
			return err
		}
		o.Binary = b
	}
	if err := validateServiceBinary(o.Binary); err != nil {
		return err
	}
	if o.UID == 0 {
		o.UID = os.Getuid()
	}
	return nil
}

// validateServiceBinary refuses a binary path that cannot be written
// safely into a plist or a systemd ExecStart line.
func validateServiceBinary(b string) error {
	if !filepath.IsAbs(b) || strings.ContainsAny(b, "\"\n\r\x00%") {
		return fmt.Errorf("service binary %q must be an absolute path without quotes, %% or newlines", b)
	}
	return nil
}

// ServiceDef is a service definition for InstallServiceDef. Its templates
// may use __TINCAN_BINARY__, __HOME__ and __PATH__, filled in from the
// options, and the placeholder/value pairs in Vars.
type ServiceDef struct {
	Label, Unit      string
	Launchd, Systemd string
	Vars             []string
	Unsupported      string
	// Args are arguments of any number, written at the __ARGS__ placeholder:
	// in the plist, on a line of its own inside ProgramArguments, one
	// escaped <string> each; in the unit, right after the fixed ExecStart
	// words, one quoted word each.
	Args []string
	// Mode is the service file's permission bits, 0644 when zero. A
	// definition that holds the owner's secrets (a token kept on reinstall)
	// passes 0600, and the file is written with it from the start.
	Mode os.FileMode
}

// InstallServiceDef writes d: a launchd agent on macOS, a systemd user
// unit on Linux. It does not load or enable it.
func InstallServiceDef(o ServiceOptions, d ServiceDef) (ServiceResult, error) {
	if err := o.fill(); err != nil {
		return ServiceResult{}, err
	}
	path := servicePath(o.GOOS, o.Home, o.ToolDirs...)
	return installServiceDef(o, serviceDef{
		label:       d.Label,
		unit:        d.Unit,
		launchd:     d.Launchd,
		systemd:     d.Systemd,
		vars:        append([]string{"__TINCAN_BINARY__", o.Binary, "__HOME__", o.Home, "__PATH__", path}, d.Vars...),
		args:        d.Args,
		unsupported: d.Unsupported,
		mode:        d.Mode,
	})
}

// serviceDef is one service definition: its launchd label and plist
// template, its systemd unit name and template, and the placeholder/value
// pairs both templates are filled with (XML-escaped for the plist).
type serviceDef struct {
	label, unit      string
	launchd, systemd string
	vars             []string
	args             []string
	unsupported      string
	mode             os.FileMode
}

// installServiceDef writes d for o.GOOS: the launchd agent in
// ~/Library/LaunchAgents (making ~/Library/Logs for its log) or the systemd
// user unit, and returns the command that starts it.
func installServiceDef(o ServiceOptions, d serviceDef) (ServiceResult, error) {
	switch o.GOOS {
	case "darwin":
		dst := filepath.Join(o.Home, "Library", "LaunchAgents", d.label+".plist")
		esc := make([]string, len(d.vars))
		for i, v := range d.vars {
			if i%2 == 1 {
				v = xmlEscape(v)
			}
			esc[i] = v
		}
		body := strings.NewReplacer(esc...).Replace(d.launchd)
		var lines strings.Builder
		for _, a := range d.args {
			lines.WriteString("    <string>" + xmlEscape(a) + "</string>\n")
		}
		body = strings.Replace(body, "    __ARGS__\n", lines.String(), 1)
		if err := os.MkdirAll(filepath.Join(o.Home, "Library", "Logs"), 0o755); err != nil {
			return ServiceResult{}, err
		}
		if err := writeService(dst, body, d.mode); err != nil {
			return ServiceResult{}, err
		}
		return ServiceResult{Path: dst, Next: fmt.Sprintf("launchctl bootstrap gui/%d %s", o.UID, dst)}, nil
	case "linux":
		dst := filepath.Join(o.Home, ".config", "systemd", "user", d.unit)
		esc := make([]string, len(d.vars))
		for i, v := range d.vars {
			if i%2 == 1 {
				v = systemdEscape(v)
			}
			esc[i] = v
		}
		body := strings.NewReplacer(esc...).Replace(d.systemd)
		var words strings.Builder
		for _, a := range d.args {
			// systemd expands $ in ExecStart; $$ is a literal $.
			words.WriteString(` "` + strings.ReplaceAll(systemdEscape(a), "$", "$$") + `"`)
		}
		body = strings.Replace(body, "__ARGS__", words.String(), 1)
		if err := writeService(dst, body, d.mode); err != nil {
			return ServiceResult{}, err
		}
		return ServiceResult{Path: dst, Next: "systemctl --user daemon-reload && systemctl --user enable --now " + d.unit}, nil
	}
	return ServiceResult{}, errors.New(d.unsupported)
}

// servicePath is the PATH a service runs with on goos: the tool
// directories given at install time, then the per-user bins under home,
// then the OS default bins. The result is raw; installServiceDef escapes it
// for the plist (XML) or the quoted systemd Environment line, so spaces,
// %, $ and backslashes are kept. Only directories that cannot be written
// at all are skipped: relative ones, and those holding a colon (the PATH
// separator), a newline, a NUL or a double quote. None repeats.
func servicePath(goos, home string, toolDirs ...string) string {
	var dirs []string
	dirs = append(dirs, toolDirs...)
	if home != "" {
		for _, b := range userBins {
			dirs = append(dirs, filepath.Join(home, b))
		}
	}
	base, ok := basePaths[goos]
	if !ok {
		base = basePaths["linux"]
	}
	dirs = append(dirs, base...)
	var parts []string
	for _, d := range dirs {
		if d == "" || !filepath.IsAbs(d) || strings.ContainsAny(d, ":\n\r\x00\"") || slices.Contains(parts, d) {
			continue
		}
		parts = append(parts, d)
	}
	return strings.Join(parts, ":")
}

// writeService writes body to dst with mode, 0644 when zero. The file is
// published by rename, so it never exists with other bits than mode.
func writeService(dst, body string, mode os.FileMode) error {
	if mode == 0 {
		mode = 0o644
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(dst, []byte(body), mode)
}

// systemdEscape makes s safe inside a double-quoted systemd value (the
// ExecStart binary, the Environment="PATH=..." assignment): backslashes
// and quotes are escaped and % is doubled so it is not read as a
// specifier.
func systemdEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(s)
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

var atomicWriteHook func(tmp *os.File)

// writeFileAtomic writes data to a temporary file next to path and renames
// it over path. The temporary file is created 0600 and set to mode before
// any byte is written, so data is never readable with wider bits.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if atomicWriteHook != nil {
		atomicWriteHook(tmp)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
