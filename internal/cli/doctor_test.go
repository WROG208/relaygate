package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mvanhorn/agent-tincan/internal/client"
	"github.com/mvanhorn/agent-tincan/internal/relay"
	"github.com/mvanhorn/agent-tincan/internal/testrelay"
)

// setVersion runs the test as tincan version v.
func setVersion(t *testing.T, v string) {
	t.Helper()
	old := Version
	Version = v
	t.Cleanup(func() { Version = old })
}

// The unanswered-wakes check lists every unanswered agent with its last wake
// result on an admin device, says all is well when none is, and is skipped
// on a device that is not an admin.
func TestUnansweredWakeCheck(t *testing.T) {
	now := time.Now()
	roster := fmt.Sprintf(`{"agents":[
{"name":"grokbot","wake":"webhook","woken_at":%q,"wake_result":"ok","unanswered":true},
{"name":"hermes","wake":"webhook","woken_at":%q,"wake_result":"ok"},
{"name":"instinct","wake":"webhook","woken_at":%q,"wake_result":"hooks.example.com returned 502 Bad Gateway","unanswered":true}]}`,
		now.Add(-12*time.Minute).Format(time.RFC3339), now.Format(time.RFC3339), now.Add(-3*time.Minute).Format(time.RFC3339))
	for _, tc := range []struct {
		name, roster string
		admin        int
		status       string
		want         []string
	}{
		{"unanswered", roster, 200, "warn", []string{
			"grokbot woken 12m ago, no check-in (webhook ok); instinct woken 3m ago, no check-in (webhook failed: hooks.example.com returned 502 Bad Gateway)",
			"same webhook",
			"next check-in"}},
		{"none", `{"agents":[{"name":"hermes","wake":"webhook"}]}`, 200, "ok", []string{"no webhook agent is waiting on an unanswered wake"}},
		{"not admin", roster, 403, "ok", []string{"skipped", "admin device"}},
		{"old relay", roster, 404, "ok", []string{"skipped"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/agents":
					fmt.Fprint(w, tc.roster)
				case "/v1/admin/held":
					w.WriteHeader(tc.admin)
					if tc.admin == 200 {
						fmt.Fprint(w, `[]`)
					} else {
						fmt.Fprint(w, `{"error":"no"}`)
					}
				default:
					t.Errorf("unexpected route %s", r.URL.Path)
				}
			}))
			defer srv.Close()
			r, err := client.NewRelayFor(client.Config{Relay: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			c := unansweredCheck(t.Context(), r, now)
			text := c.Detail + "\n" + c.Fix
			if c.Name != "unanswered wakes" || c.Status != tc.status {
				t.Fatalf("check = %+v", c)
			}
			for _, w := range tc.want {
				if !strings.Contains(text, w) {
					t.Errorf("missing %q in %q", w, text)
				}
			}
			if tc.admin != 200 && strings.Contains(text, "grokbot") {
				t.Errorf("non-admin check names agents: %q", text)
			}
		})
	}
}

// setupConsoleCheck asks the console's JSON routes the way the /admin/
// page does: kinds for the invite form, peers for the Tailnet devices
// section. Non-admin devices and relays that predate the console skip it.
func TestSetupConsoleCheck(t *testing.T) {
	for _, tc := range []struct {
		name      string
		kindsCode int
		kinds     string
		peersCode int
		peers     string
		status    string
		want      []string
	}{
		{"console", 200, `{"kinds":["hermes","codex"]}`, 200, `{"peers":[{},{},{}]}`, "ok", []string{"setup console at /admin/", "2 agent kinds", "lists 3 peers"}},
		{"no peers route", 200, `{"kinds":["hermes"]}`, 404, `{"error":"no"}`, "warn", []string{"1 agent kinds", "devices section cannot load"}},
		{"empty kinds", 200, `{"kinds":[]}`, 200, `{"peers":[]}`, "warn", []string{"no agent kinds"}},
		{"not admin", 403, `{"error":"no"}`, 403, `{"error":"no"}`, "ok", []string{"skipped", "admin device"}},
		{"old relay", 404, `{"error":"no"}`, 404, `{"error":"no"}`, "ok", []string{"skipped", "predates"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/admin/kinds":
					w.WriteHeader(tc.kindsCode)
					fmt.Fprint(w, tc.kinds)
				case "/v1/admin/peers":
					w.WriteHeader(tc.peersCode)
					fmt.Fprint(w, tc.peers)
				default:
					t.Errorf("unexpected route %s", r.URL.Path)
				}
			}))
			defer srv.Close()
			r, err := client.NewRelayFor(client.Config{Relay: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			c := setupConsoleCheck(t.Context(), r)
			text := c.Detail + "\n" + c.Fix
			if c.Name != "setup console" || c.Status != tc.status {
				t.Fatalf("check = %+v", c)
			}
			for _, w := range tc.want {
				if !strings.Contains(text, w) {
					t.Errorf("missing %q in %q", w, text)
				}
			}
		})
	}
}

// The setup-console check also runs for an admin device that never
// joined: the console answers the same admin routes, so a configured
// relay is enough.
func TestSetupConsoleForUnjoinedAdmin(t *testing.T) {
	m := testrelay.New(t, relay.Config{})
	useConfig(t, client.Config{Relay: m.URL("admin")})
	stubTailnet(t, tailnetSelf("1.104.4", false))
	var found *check
	for _, c := range runDoctor(t.Context(), "").Checks {
		if c.Name == "setup console" {
			got := c
			found = &got
			break
		}
	}
	if found == nil || found.Status != "ok" || !strings.Contains(found.Detail, "/admin/") {
		t.Fatalf("setup console check: %+v", found)
	}
}

// An unjoined admin laptop configured solely via TINCAN_RELAY (no saved
// config file) still gets the setup console check after a "not joined"
// whoami reply.
func TestSetupConsoleForUnjoinedAdminViaEnv(t *testing.T) {
	m := testrelay.New(t, relay.Config{})
	t.Setenv("TINCAN_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	t.Setenv("TINCAN_RELAY", m.URL("admin"))
	stubTailnet(t, tailnetSelf("1.104.4", false))
	var found *check
	for _, c := range runDoctor(t.Context(), "").Checks {
		if c.Name == "setup console" {
			got := c
			found = &got
			break
		}
	}
	if found == nil || found.Status != "ok" || !strings.Contains(found.Detail, "/admin/") {
		t.Fatalf("setup console check via TINCAN_RELAY: %+v", found)
	}
}

func TestDoctorWarnsWhenTaskHostsLackFallback(t *testing.T) {
	var status atomic.Pointer[client.TaskFallbackStatus]
	status.Store(&client.TaskFallbackStatus{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/agents" {
			t.Errorf("unexpected route %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(client.Roster{TaskFallback: status.Load()})
	}))
	defer srv.Close()
	r, err := client.NewRelay(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}

	if got := taskFallbackCheck(t.Context(), r); got != nil {
		t.Fatalf("warning without any task hosts = %+v", got)
	}
	status.Store(&client.TaskFallbackStatus{Hosts: []string{"grokbot"}})
	got := taskFallbackCheck(t.Context(), r)
	if got == nil || got.Status != "warn" || !strings.Contains(got.Detail, "grokbot") ||
		!strings.Contains(got.Fix, "tincan relay notify <agent>") {
		t.Fatalf("missing destination check = %+v", got)
	}
	status.Store(&client.TaskFallbackStatus{Hosts: []string{"grokbot"}, NotifySet: true})
	if got := taskFallbackCheck(t.Context(), r); got != nil {
		t.Fatalf("warning with fallback configured = %+v", got)
	}
}
