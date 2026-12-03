package cli

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mvanhorn/agent-tincan/internal/client"
	"github.com/mvanhorn/agent-tincan/internal/testrelay"
	"github.com/spf13/cobra"
)

// useConfig points this test at a fresh client config holding cfg (nothing is
// saved when cfg is empty) and clears the env overrides.
func useConfig(t *testing.T, cfg client.Config) {
	t.Helper()
	t.Setenv("TINCAN_CONFIG", filepath.Join(t.TempDir(), "client.json"))
	t.Setenv("TINCAN_RELAY", "")
	t.Setenv("TINCAN_PROXY", "")
	// Admin and roster commands fall back to a local relay's admin socket
	// under the user config dir; point it at an empty dir so a relay running
	// on the test machine is never reached.
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if !reflect.DeepEqual(cfg, client.Config{}) {
		if err := client.SaveConfig(cfg); err != nil {
			t.Fatal(err)
		}
	}
}

// run executes cmd with args and returns its combined output.
func run(t *testing.T, cmd *cobra.Command, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return out.String(), err
}

// serveAdminSocket serves the mesh's admin API on the local admin socket of
// this test's home, the way a relay running on this machine does. Unix
// socket paths are length-limited, so the home lives directly under /tmp
// rather than in the test's own temp dir.
func serveAdminSocket(t *testing.T, m *testrelay.Mesh) {
	t.Helper()
	skipOnWindows(t, skipRelayHost)
	home, err := os.MkdirTemp("/tmp", "tincan-host-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	dir := defaultStateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := client.ListenUnix(filepath.Join(dir, "admin.sock"))
	if err != nil {
		t.Skipf("unix socket unavailable: %v", err)
	}
	srv := &http.Server{Handler: m.Server.AdminHandler()}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
}
