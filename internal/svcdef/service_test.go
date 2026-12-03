package svcdef

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestServicePathKeepsSpacesDropsUnsafe(t *testing.T) {
	got := servicePath("linux", "", "/opt/my tools/bin", "/opt/my tools/bin", "/usr/bin", "/a:b", "/bad\ndir", "/bad\x00dir", `/q"d`, "relative/bin", "", "/opt/100%/bin", `/opt/back\slash`, "/opt/$HOME/bin")
	want := "/opt/my tools/bin:/usr/bin:/opt/100%/bin:/opt/back\\slash:/opt/$HOME/bin:/usr/local/bin:/bin"
	if got != want {
		t.Fatalf("servicePath = %q\nwant %q", got, want)
	}
}

func TestInstallServiceDefToolDirsWithSpace(t *testing.T) {
	const launchd = "<plist>\n  <array>\n    <string>__PATH__</string>\n  </array>\n</plist>\n"
	const systemd = "[Service]\nEnvironment=\"PATH=__PATH__\"\n"
	def := ServiceDef{Label: "com.agenttincan.x", Unit: "x.service", Launchd: launchd, Systemd: systemd}
	home := t.TempDir()
	opts := ServiceOptions{GOOS: "linux", Home: home, Binary: "/opt/tincan", ToolDirs: []string{"/opt/my tools/bin", "/opt/50% & more"}}
	res, err := InstallServiceDef(opts, def)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(res.Path)
	// The whole assignment is quoted so the space stays in the value, and
	// % is doubled so systemd does not read it as a specifier.
	if want := `Environment="PATH=/opt/my tools/bin:/opt/50%% & more:` + home + `/.local/bin:`; !strings.Contains(string(b), want) {
		t.Fatalf("unit missing %q:\n%s", want, b)
	}
	opts.GOOS = "darwin"
	opts.UID = 501
	res, err = InstallServiceDef(opts, def)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(res.Path)
	if want := "<string>/opt/my tools/bin:/opt/50% &amp; more:" + home + "/.local/bin:"; !strings.Contains(string(b), want) {
		t.Fatalf("plist missing %q:\n%s", want, b)
	}
}

// systemdEscape makes a value safe inside a double-quoted systemd
// assignment.
func TestSystemdEscape(t *testing.T) {
	if got := systemdEscape(`/a b\c%d`); got != `/a b\\c%%d` {
		t.Fatalf("systemdEscape = %q", got)
	}
}

func TestInstallServiceDefArgs(t *testing.T) {
	const launchd = "<?xml version=\"1.0\"?>\n<plist version=\"1.0\">\n<dict>\n  <key>ProgramArguments</key>\n  <array>\n    <string>__TINCAN_BINARY__</string>\n    <string>relay</string>\n    __ARGS__\n  </array>\n</dict>\n</plist>\n"
	const systemd = "[Service]\nExecStart=\"__TINCAN_BINARY__\" relay__ARGS__\nEnvironment=\"PATH=__PATH__\"\n"
	args := []string{"--admin=a&b", `--state-dir=/s "q" $HOME 100%`}
	def := ServiceDef{Label: "com.agenttincan.x", Unit: "x.service", Launchd: launchd, Systemd: systemd, Args: args}

	home := t.TempDir()
	res, err := InstallServiceDef(ServiceOptions{GOOS: "darwin", Home: home, Binary: "/opt/tincan", UID: 501}, def)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(res.Path)
	if strings.Contains(string(b), "__") {
		t.Fatalf("placeholder left:\n%s", b)
	}
	dec := xml.NewDecoder(strings.NewReader(string(b)))
	var strs []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if cd, ok := tok.(xml.CharData); ok && strings.TrimSpace(string(cd)) != "" {
			strs = append(strs, string(cd))
		}
	}
	if got, want := strings.Join(strs, "|"), "ProgramArguments|/opt/tincan|relay|"+strings.Join(args, "|"); got != want {
		t.Fatalf("plist strings = %s\nwant %s", got, want)
	}

	t.Setenv("PATH", t.TempDir())
	res, err = InstallServiceDef(ServiceOptions{GOOS: "linux", Home: t.TempDir(), Binary: "/opt/tincan"}, def)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(res.Path)
	want := `ExecStart="/opt/tincan" relay "--admin=a&b" "--state-dir=/s \"q\" $$HOME 100%%"` + "\n"
	if !strings.Contains(string(b), want) {
		t.Fatalf("unit missing %q:\n%s", want, b)
	}
}

// With no Args the placeholder line disappears.
func TestInstallServiceDefNoArgs(t *testing.T) {
	const launchd = "<plist>\n  <array>\n    <string>__TINCAN_BINARY__</string>\n    __ARGS__\n  </array>\n</plist>\n"
	res, err := InstallServiceDef(ServiceOptions{GOOS: "darwin", Home: t.TempDir(), Binary: "/opt/tincan", UID: 501}, ServiceDef{Label: "com.agenttincan.x", Launchd: launchd})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(res.Path)
	if want := "<plist>\n  <array>\n    <string>/opt/tincan</string>\n  </array>\n</plist>\n"; string(b) != want {
		t.Fatalf("plist = %q", b)
	}
}

// A service file given Mode 0600 is written 0600 from the start: its
// temporary file already has those bits when its bytes are in it, and the
// published file keeps them. One with no Mode is still 0644.
func TestInstallServiceDefModeFromTheStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX file modes")
	}
	const launchd = "<plist>\n  <array>\n    <string>__TINCAN_BINARY__</string>\n    __ARGS__\n  </array>\n</plist>\n"
	const systemd = "[Service]\nExecStart=\"__TINCAN_BINARY__\"__ARGS__\n"
	for _, tc := range []struct {
		name string
		mode os.FileMode
		want os.FileMode
	}{{"owner only", 0o600, 0o600}, {"default", 0, 0o644}} {
		for _, goos := range []string{"darwin", "linux"} {
			t.Run(tc.name+"/"+goos, func(t *testing.T) {
				var seen []os.FileMode
				t.Cleanup(func() { atomicWriteHook = nil })
				atomicWriteHook = func(tmp *os.File) {
					fi, err := tmp.Stat()
					if err != nil {
						t.Error(err)
						return
					}
					seen = append(seen, fi.Mode().Perm())
				}
				t.Setenv("PATH", t.TempDir())
				res, err := InstallServiceDef(ServiceOptions{GOOS: goos, Home: t.TempDir(), Binary: "/opt/tincan", UID: 501},
					ServiceDef{Label: "com.agenttincan.x", Unit: "x.service", Launchd: launchd, Systemd: systemd, Mode: tc.mode})
				if err != nil {
					t.Fatal(err)
				}
				if len(seen) != 1 || seen[0] != tc.want {
					t.Fatalf("temporary file modes = %v, want [%v]", seen, tc.want)
				}
				fi, err := os.Stat(res.Path)
				if err != nil {
					t.Fatal(err)
				}
				if fi.Mode().Perm() != tc.want {
					t.Fatalf("published mode = %v, want %v", fi.Mode().Perm(), tc.want)
				}
			})
		}
	}
}

var _ = filepath.Join // keep filepath imported if tests above change
