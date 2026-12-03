package identity_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mvanhorn/agent-tincan/internal/identity"
	"github.com/mvanhorn/agent-tincan/internal/identity/identitytest"
)

// rosterFixture is a directory whose Config carries the given roster (nil
// for none) over a store and resolver the test may share with a second
// directory.
func rosterDir(st *identity.MemoryStore, who *identitytest.Resolver, roster []string) *identity.Directory {
	return identity.NewDirectory(st, who, identity.Config{
		Admins:       []string{"macbook-pro-44"},
		Roster:       roster,
		InvitePepper: []byte("0123456789abcdef0123456789abcdef"),
		Now:          func() time.Time { return time.Unix(1_790_000_000, 0) },
	})
}

func rosterResolver() *identitytest.Resolver {
	return identitytest.New(map[string]identity.Node{
		"100.0.0.1:1": macNode, "100.0.0.2:1": grokNode, "100.0.0.4:1": museNode, "100.0.0.9:1": newNode,
	})
}

// With a roster set, every path that creates a binding refuses a name the
// roster does not list: minting an invite, filing a join request, and
// redeeming an invite. Listed names join as before.
func TestRosterRefusesOffListNames(t *testing.T) {
	ctx := context.Background()
	dir := rosterDir(identity.NewMemoryStore(), rosterResolver(), []string{"celine", "vanessa"})

	if _, err := dir.Invite(ctx, "100.0.0.1:1", "mallory"); !errors.Is(err, identity.ErrNotOnRoster) {
		t.Fatalf("invite off-roster: %v, want ErrNotOnRoster", err)
	}
	if _, err := dir.FileJoinRequest(ctx, newNode, []identity.RequestedAgent{{Name: "mallory"}}); !errors.Is(err, identity.ErrNotOnRoster) {
		t.Fatalf("join request off-roster: %v, want ErrNotOnRoster", err)
	}
	code, err := dir.Invite(ctx, "100.0.0.1:1", "celine")
	if err != nil {
		t.Fatalf("invite on-roster: %v", err)
	}
	if got, err := dir.Join(ctx, "100.0.0.2:1", code); err != nil || got != "celine" {
		t.Fatalf("join on-roster: %q, %v", got, err)
	}
	if _, err := dir.FileJoinRequest(ctx, newNode, []identity.RequestedAgent{{Name: "vanessa"}}); err != nil {
		t.Fatalf("join request on-roster: %v", err)
	}
}

// A code minted before the roster was set (here, by a second directory
// over the same store with no roster) does not join an off-list name: the
// roster is checked again when the code is redeemed.
func TestRosterRefusesJoinWithCodeMintedBeforeRoster(t *testing.T) {
	ctx := context.Background()
	st := identity.NewMemoryStore()
	who := rosterResolver()
	open := rosterDir(st, who, nil)
	code, err := open.Invite(ctx, "100.0.0.1:1", "mallory")
	if err != nil {
		t.Fatalf("invite without roster: %v", err)
	}
	locked := rosterDir(st, who, []string{"celine", "vanessa"})
	if _, err := locked.Join(ctx, "100.0.0.2:1", code); !errors.Is(err, identity.ErrNotOnRoster) {
		t.Fatalf("join off-roster with older code: %v, want ErrNotOnRoster", err)
	}
	if _, ok, err := locked.Agent(ctx, "mallory"); err != nil || ok {
		t.Fatalf("mallory bound: %v, %v", ok, err)
	}
}

// No roster keeps the upstream behavior: any well-formed name may join.
func TestNoRosterKeepsOpenJoins(t *testing.T) {
	ctx := context.Background()
	dir := rosterDir(identity.NewMemoryStore(), rosterResolver(), nil)
	code, err := dir.Invite(ctx, "100.0.0.1:1", "mallory")
	if err != nil {
		t.Fatalf("invite without roster: %v", err)
	}
	if got, err := dir.Join(ctx, "100.0.0.2:1", code); err != nil || got != "mallory" {
		t.Fatalf("join without roster: %q, %v", got, err)
	}
}
