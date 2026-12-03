package relay_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mvanhorn/agent-tincan/internal/envelope"
	"github.com/mvanhorn/agent-tincan/internal/policy"
	"github.com/mvanhorn/agent-tincan/internal/relay"
	"github.com/mvanhorn/agent-tincan/internal/testrelay"
)

// The Stage 2 default: with no approval.json at all, an ask between two
// joined agents is held for the owner — absent from the target's inbox and
// its queue — until the owner approves it, after which it is delivered and
// the reply round-trips. (Production always installs a policy through
// LoadApproval; a nil policy, used by other tests, is the test-only open
// path.)
func TestDefaultGateHoldsWithoutApprovalFile(t *testing.T) {
	m := testrelay.New(t, relay.Config{})
	a, err := policy.LoadApproval(filepath.Join(t.TempDir(), "approval.json"))
	if err != nil {
		t.Fatal(err)
	}
	m.Server.SetPreparer(policy.New(m.Store, policy.Config{Approval: a}))
	sender, target, admin := m.Client(t, "grokbot"), m.Client(t, "muse"), m.Client(t, "admin")
	ctx := t.Context()

	req, err := sender.Send(ctx, "muse", "is the lab build green?", envelope.KindAsk, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if req.Status != envelope.StatusHeld {
		t.Fatalf("send status = %s, want held", req.Status)
	}
	if got := m.Server.QueuedCount("muse"); got != 0 {
		t.Fatalf("held request queued for muse: %d", got)
	}
	inbox, err := target.Poll(ctx, time.Millisecond)
	if err != nil || len(inbox.Requests) != 0 {
		t.Fatalf("held request in target inbox: %+v %v", inbox, err)
	}
	var held []envelope.Request
	if err := admin.Raw(ctx, "GET", "/v1/admin/held", nil, &held); err != nil || len(held) != 1 || held[0].ID != req.ID {
		t.Fatalf("held list = %+v, %v", held, err)
	}
	if err := admin.Raw(ctx, "POST", "/v1/admin/requests/"+req.ID+"/approve", nil, nil); err != nil {
		t.Fatal(err)
	}
	inbox, err = target.Poll(ctx, time.Millisecond)
	if err != nil || len(inbox.Requests) != 1 || inbox.Requests[0].ID != req.ID {
		t.Fatalf("approved delivery = %+v, %v", inbox, err)
	}
	if _, err := target.Reply(ctx, req.ID, "green as of this morning", envelope.StatusAnswered); err != nil {
		t.Fatal(err)
	}
	res, err := sender.Get(ctx, req.ID, time.Second)
	if err != nil || res.Status != envelope.StatusAnswered || res.Reply == nil || res.Reply.Body != "green as of this morning" {
		t.Fatalf("reply round-trip = %+v, %v", res, err)
	}
}

// An explicit allowlist entry — {"from": []} for the target — is the one
// way a pair skips the hold: the ask is delivered at once and the reply
// round-trips with no owner decision.
func TestAllowlistedPairSkipsHold(t *testing.T) {
	m := testrelay.New(t, relay.Config{})
	path := filepath.Join(t.TempDir(), "approval.json")
	if err := os.WriteFile(path, []byte(`{"gate":{"muse":{"from":[]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := policy.LoadApproval(path)
	if err != nil {
		t.Fatal(err)
	}
	m.Server.SetPreparer(policy.New(m.Store, policy.Config{Approval: a}))
	sender, target := m.Client(t, "grokbot"), m.Client(t, "muse")
	ctx := t.Context()

	req, err := sender.Send(ctx, "muse", "ship it?", envelope.KindAsk, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if req.Status == envelope.StatusHeld {
		t.Fatalf("allowlisted send held: %+v", req)
	}
	inbox, err := target.Poll(ctx, time.Millisecond)
	if err != nil || len(inbox.Requests) != 1 || inbox.Requests[0].ID != req.ID {
		t.Fatalf("allowlisted delivery = %+v, %v", inbox, err)
	}
	if _, err := target.Reply(ctx, req.ID, "shipped", envelope.StatusAnswered); err != nil {
		t.Fatal(err)
	}
	res, err := sender.Get(ctx, req.ID, time.Second)
	if err != nil || res.Status != envelope.StatusAnswered || res.Reply == nil || res.Reply.Body != "shipped" {
		t.Fatalf("reply round-trip = %+v, %v", res, err)
	}
}
