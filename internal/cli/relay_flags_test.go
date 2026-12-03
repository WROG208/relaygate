package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/mvanhorn/agent-tincan/internal/relay"
	"github.com/mvanhorn/agent-tincan/internal/wake"
)

// --wake-grace defaults to 10 minutes, reaches the relay config, and must be
// positive.
func TestRelayWakeGraceFlag(t *testing.T) {
	cmd := relayCmd()
	if err := cmd.Flags().Parse(nil); err != nil {
		t.Fatal(err)
	}
	if d, err := cmd.Flags().GetDuration("wake-grace"); err != nil || d != 10*time.Minute {
		t.Fatalf("default --wake-grace = %v %v, want 10m", d, err)
	}
	if got := (relayFlags{wakeGrace: 2 * time.Minute}).relayConfig().WakeGrace; got != 2*time.Minute {
		t.Fatalf("relay config wake grace = %v, want 2m", got)
	}
	opts := wakerOptions(relayFlags{wakeGrace: 2 * time.Minute, replyGrace: 45 * time.Second}, new(relay.Server))
	if opts.WakeGrace != 2*time.Minute {
		t.Fatalf("waker WakeGrace = %v, want 2m", opts.WakeGrace)
	}
	if opts.LastPoll == nil {
		t.Fatal("waker LastPoll callback missing")
	}
	if wake.DefaultWakeGrace != relay.DefaultWakeGrace {
		t.Fatalf("waker default %v, relay default %v", wake.DefaultWakeGrace, relay.DefaultWakeGrace)
	}
	bad := relayCmd()
	if err := bad.Flags().Parse([]string{"--wake-grace", "0s"}); err != nil {
		t.Fatal(err)
	}
	if err := bad.RunE(bad, nil); err == nil || !strings.Contains(err.Error(), "--wake-grace") {
		t.Fatalf("zero --wake-grace: %v", err)
	}
}

// --urgent-wake-grace defaults to 2 minutes, reaches the relay config and
// the waker with the urgent count and the asker notice hook, and must be
// positive.
func TestRelayUrgentWakeGraceFlag(t *testing.T) {
	cmd := relayCmd()
	if err := cmd.Flags().Parse(nil); err != nil {
		t.Fatal(err)
	}
	if d, err := cmd.Flags().GetDuration("urgent-wake-grace"); err != nil || d != 2*time.Minute {
		t.Fatalf("default --urgent-wake-grace = %v %v, want 2m", d, err)
	}
	f := relayFlags{wakeGrace: 10 * time.Minute, urgentGrace: 90 * time.Second}
	if got := f.relayConfig().UrgentWakeGrace; got != 90*time.Second {
		t.Fatalf("relay config urgent wake grace = %v, want 90s", got)
	}
	opts := wakerOptions(f, new(relay.Server))
	if opts.UrgentWakeGrace != 90*time.Second || opts.WakeGrace != 10*time.Minute {
		t.Fatalf("waker graces = %v urgent, %v normal", opts.UrgentWakeGrace, opts.WakeGrace)
	}
	if opts.UrgentQueued == nil || opts.Unanswered == nil {
		t.Fatal("waker UrgentQueued or Unanswered callback missing")
	}
	if wake.DefaultUrgentWakeGrace != relay.DefaultUrgentWakeGrace {
		t.Fatalf("waker default %v, relay default %v", wake.DefaultUrgentWakeGrace, relay.DefaultUrgentWakeGrace)
	}
	bad := relayCmd()
	if err := bad.Flags().Parse([]string{"--urgent-wake-grace", "0s"}); err != nil {
		t.Fatal(err)
	}
	if err := bad.RunE(bad, nil); err == nil || !strings.Contains(err.Error(), "--urgent-wake-grace") {
		t.Fatalf("zero --urgent-wake-grace: %v", err)
	}
}

// --urgent-claim-lease defaults to 10 minutes, reaches the relay config, and
// must be positive.
func TestRelayUrgentClaimLeaseFlag(t *testing.T) {
	cmd := relayCmd()
	if err := cmd.Flags().Parse(nil); err != nil {
		t.Fatal(err)
	}
	if d, err := cmd.Flags().GetDuration("urgent-claim-lease"); err != nil || d != 10*time.Minute {
		t.Fatalf("default --urgent-claim-lease = %v %v, want 10m", d, err)
	}
	f := relayFlags{wakeGrace: time.Minute, urgentGrace: time.Minute, urgentLease: 5 * time.Minute}
	if got := f.relayConfig().UrgentClaimLease; got != 5*time.Minute {
		t.Fatalf("relay config urgent claim lease = %v, want 5m", got)
	}
	bad := relayCmd()
	if err := bad.Flags().Parse([]string{"--urgent-claim-lease", "0s"}); err != nil {
		t.Fatal(err)
	}
	if err := bad.RunE(bad, nil); err == nil || !strings.Contains(err.Error(), "--urgent-claim-lease") {
		t.Fatalf("zero --urgent-claim-lease: %v", err)
	}
}

// --owner-notice-after defaults to 3, reaches the relay config, and must be
// at least 1.
func TestRelayOwnerNoticeAfterFlag(t *testing.T) {
	cmd := relayCmd()
	if err := cmd.Flags().Parse(nil); err != nil {
		t.Fatal(err)
	}
	if n, err := cmd.Flags().GetInt("owner-notice-after"); err != nil || n != 3 {
		t.Fatalf("default --owner-notice-after = %v %v, want 3", n, err)
	}
	if got := (relayFlags{ownerNotice: 5}).relayConfig().OwnerNoticeAfter; got != 5 {
		t.Fatalf("relay config owner notice after = %v, want 5", got)
	}
	bad := relayCmd()
	if err := bad.Flags().Parse([]string{"--owner-notice-after", "0"}); err != nil {
		t.Fatal(err)
	}
	if err := bad.RunE(bad, nil); err == nil || !strings.Contains(err.Error(), "--owner-notice-after") {
		t.Fatalf("zero --owner-notice-after: %v", err)
	}
}

func TestRelayUnansweredQuestionAfterFlag(t *testing.T) {
	cmd := relayCmd()
	if d, err := cmd.Flags().GetDuration("unanswered-question-after"); err != nil || d != 4*time.Hour {
		t.Fatalf("default --unanswered-question-after = %v, %v", d, err)
	}
	if got := (relayFlags{unansweredQuestionAfter: 30 * time.Minute}).relayConfig().UnansweredQuestionAfter; got != 30*time.Minute {
		t.Fatalf("relay config unanswered question threshold = %v", got)
	}
	if err := cmd.Flags().Parse([]string{"--unanswered-question-after", "0s"}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "--unanswered-question-after") {
		t.Fatalf("zero --unanswered-question-after: %v", err)
	}
}

func TestRelayFileAllAsksFlag(t *testing.T) {
	cmd := relayCmd()
	if got, err := cmd.Flags().GetString("file-all-asks"); err != nil || got != "auto" {
		t.Fatalf("default --file-all-asks = %q, %v", got, err)
	}
	for _, mode := range []string{"auto", "on", "off"} {
		if got := (relayFlags{fileAllAsks: mode}).relayConfig().FileAllAsks; got != mode {
			t.Fatalf("file mode = %q, want %q", got, mode)
		}
	}
	for _, mode := range []string{"", "invalid"} {
		cmd := relayCmd()
		if err := cmd.Flags().Parse([]string{"--file-all-asks=" + mode}); err != nil {
			t.Fatal(err)
		}
		if err := cmd.RunE(cmd, nil); err == nil || !strings.Contains(err.Error(), "--file-all-asks") {
			t.Fatalf("--file-all-asks=%q: %v", mode, err)
		}
	}
}
