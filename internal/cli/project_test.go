package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mvanhorn/agent-tincan/internal/client"
	"github.com/mvanhorn/agent-tincan/internal/relay"
	"github.com/mvanhorn/agent-tincan/internal/testrelay"
)

// tincan ask --project reaches the matching window, tells the sender when
// no such window is live, and refuses a bad label before calling the relay.
func TestAskProjectFlag(t *testing.T) {
	m := testrelay.New(t, relay.Config{})
	t.Setenv("TINCAN_CONFIG", filepath.Join(t.TempDir(), "grokbot.json"))
	t.Setenv("TINCAN_RELAY", "")
	t.Setenv("TINCAN_PROXY", "")
	if err := client.SaveConfig(client.Config{Relay: m.URL("grokbot"), Agent: "grokbot"}); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, askCmd(), "muse", "fix it", "--project", "Bad Label", "--wait", "0s"); err == nil {
		t.Fatalf("bad label accepted: %s", out)
	}
	out, err := run(t, askCmd(), "muse", "fix it", "--project", "alpha", "--wait", "0s")
	if err != nil || !strings.Contains(out, "No reply yet") {
		t.Fatalf("ask = %q %v", out, err)
	}
	wrong, right := m.Client(t, "muse"), m.Client(t, "muse")
	wrong.SetProject("beta")
	right.SetProject("alpha")
	if in, err := wrong.Poll(t.Context(), time.Millisecond); err != nil || len(in.Requests) != 0 {
		t.Fatalf("wrong window = %+v %v", in, err)
	}
	if in, err := right.Poll(t.Context(), time.Millisecond); err != nil || len(in.Requests) != 1 {
		t.Fatalf("matching window = %+v %v", in, err)
	}
}
