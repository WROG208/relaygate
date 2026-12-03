package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mvanhorn/agent-tincan/internal/client"
	"github.com/mvanhorn/agent-tincan/internal/envelope"
	"github.com/mvanhorn/agent-tincan/internal/relay"
	"github.com/mvanhorn/agent-tincan/internal/testrelay"
)

// A flaky tailnet path (Instinct saw this) must not end a background wait.
func TestWaitRetriesTransientErrors(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			http.Error(w, "bad gateway", http.StatusBadGateway)
		case 2:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"requests":[{"id":"r1","from":"grokbot","to":"muse","body":"call Joe's Garage"}]}`))
		}
	}))
	defer ts.Close()
	r, _ := client.NewRelay(ts.URL, "")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	in, _, err := waitForInbox(ctx, r, 0, client.RepliesKeep)
	if err != nil || len(in.Requests) != 1 || in.Requests[0].ID != "r1" {
		t.Fatalf("wait = %+v, %v after %d calls", in, err, calls.Load())
	}
}

func TestWaitStopsWhenNotJoined(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"not a joined agent"}`, http.StatusForbidden)
	}))
	defer ts.Close()
	r, _ := client.NewRelay(ts.URL, "")
	if _, _, err := waitForInbox(context.Background(), r, 0, client.RepliesKeep); !client.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("want 403, got %v", err)
	}
}

func TestListenRunsCommandWithoutTakingRequests(t *testing.T) {
	skipOnWindows(t, skipNoShell)
	m := testrelay.New(t, relay.Config{PollHold: 2 * time.Second})
	muse := m.Client(t, "muse")
	out := filepath.Join(t.TempDir(), "nudged")
	go func() {
		time.Sleep(200 * time.Millisecond)
		m.Client(t, "grokbot").Send(context.Background(), "muse", "call Joe's Garage", envelope.KindAsk, "", false)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := listen(ctx, muse, `echo "$TINCAN_WAITING" > `+out, true); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if strings.TrimSpace(string(got)) != "1" {
		t.Fatalf("command saw TINCAN_WAITING=%q", got)
	}
	in, err := muse.Poll(context.Background(), 0)
	if err != nil || len(in.Requests) != 1 {
		t.Fatalf("request should still be waiting for muse: %+v %v", in, err)
	}
}

// recordPusher records every push.
type recordPusher struct {
	ready chan struct{}
	mu    sync.Mutex
	got   []map[string]string
	texts []string
}

func newRecordPusher() *recordPusher {
	p := &recordPusher{ready: make(chan struct{})}
	close(p.ready)
	return p
}

func (p *recordPusher) Ready() <-chan struct{} { return p.ready }

func (p *recordPusher) Push(_ context.Context, content string, meta map[string]string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, meta)
	p.texts = append(p.texts, content)
	return nil
}

func (p *recordPusher) pushes() []map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]map[string]string(nil), p.got...)
}

func waitPushes(t *testing.T, p *recordPusher, n int) []map[string]string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(p.pushes()) < n && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	return p.pushes()
}

// tincan wait --timeout holds even while a failed pong is retrying.
func TestWaitTimeoutBoundsPongRetries(t *testing.T) {
	old := client.PongRetry
	client.PongRetry = []time.Duration{10 * time.Second}
	t.Cleanup(func() { client.PongRetry = old })
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/poll":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"requests":[{"id":"p1","kind":"ping","from":"grokbot","to":"muse"},{"id":"r1","from":"grokbot","to":"muse","body":"work"}]}`))
		case strings.HasSuffix(r.URL.Path, "/claim"):
			w.Write([]byte(`{}`))
		default:
			http.Error(w, `{"error":"relay busy"}`, http.StatusServiceUnavailable)
		}
	}))
	defer ts.Close()
	r, _ := client.NewRelay(ts.URL, "")
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	in, finish, err := waitForInbox(ctx, r, 0, client.RepliesKeep)
	if err != nil || len(in.Requests) != 1 || in.Requests[0].ID != "r1" {
		t.Fatalf("wait = %+v, %v", in, err)
	}
	finish(context.Background())
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("wait ran %v past a 500ms timeout", d)
	}
}

// A background wait whose proxy password has expired, with nothing fresher
// in its config, exits with the proxy error instead of retrying 407s
// forever, so the agent reruns it from a shell with current credentials.
func TestWaitExitsOnExpiredProxyPassword(t *testing.T) {
	m := testrelay.New(t, relay.Config{})
	proxy := forwardProxy(t, "fresh")
	host := strings.TrimPrefix(proxy.URL, "http://")
	useConfig(t, client.Config{Relay: m.URL("muse"), Agent: "muse", Proxy: "http://u:expired-secret@" + host})
	start := time.Now()
	_, err := run(t, Root(), "wait", "--timeout", "20s")
	if err == nil || !strings.Contains(err.Error(), host) || !strings.Contains(err.Error(), "407") {
		t.Fatalf("wait = %v, want the proxy authentication error", err)
	}
	if strings.Contains(err.Error(), "expired-secret") {
		t.Fatalf("error leaks the proxy password: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("wait took %s to give up; it retried the 407", time.Since(start))
	}
}

// listen stops on an expired proxy password as wait does.
func TestListenExitsOnExpiredProxyPassword(t *testing.T) {
	proxy := forwardProxy(t, "fresh")
	host := strings.TrimPrefix(proxy.URL, "http://")
	r, err := client.NewRelay("http://tincan-relay", "http://u:expired@"+host)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := listen(ctx, r, "", false); !client.IsProxyAuth(err) {
		t.Fatalf("listen = %v, want the proxy authentication error", err)
	}
}
