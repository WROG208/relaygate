package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mvanhorn/agent-tincan/internal/client"
)

// check is one line of the doctor's report.
type check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, or fail
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

type doctorReport struct {
	Version string  `json:"version"`
	Binary  string  `json:"binary"`
	Checks  []check `json:"checks"`
	OK      bool    `json:"ok"`
}

// doctorExecutable resolves the current binary path; tests override it to avoid
// spawning the test binary as `tincan mcp`.
var doctorExecutable = os.Executable

func doctorCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Find out why this agent's tincan tools are missing, and how to fix it",
		Long: `Check everything between this agent and its teammates, and print a fix for
each problem found. Run it whenever the tincan MCP tools are missing, show 0
tools, or stop answering. It works without MCP, so an agent whose app lost
the tools can still run it from a shell.

It checks, in order: the saved join, the relay, a join request this
machine filed with tincan join --request and has not finished, whether this binary is the
relay's current release, on an admin device any webhook agent that
was woken and has not checked in and whether task hosts have a fallback, and whether the setup console at /admin/ answers,
this machine's Tailscale (its version against
the minimum, Tailscale SSH, and whether the machine is tagged, including whether it carries the relay's --admin-tag), a self-test of
tincan mcp in both stdio framings,
the MCP config entries that point at tincan, whether the app has
actually been starting tincan mcp (every tincan mcp records its launch),
whether a running tincan mcp is on a different build than this
binary, as after tincan upgrade until the app reloads it, and the Tincan
Chrome extension's native hosts: the Chrome profile each one serves, and
any host waiting because another holds its socket.

Exit status is 1 when a check fails.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, err := doctorExecutable()
			if err == nil {
				exe, _ = filepath.EvalSymlinks(exe)
			}
			rep := runDoctor(cmd.Context(), exe)
			if asJSON {
				if err := printJSON(cmd, rep); err != nil {
					return err
				}
			} else {
				printDoctor(cmd.OutOrStdout(), rep)
			}
			if !rep.OK {
				return errDoctorFailed
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the report as JSON")
	return cmd
}

// errDoctorFailed makes tincan exit 1 without repeating the report.
var errDoctorFailed = errors.New("tincan doctor found problems (see above)")

func runDoctor(ctx context.Context, exe string) doctorReport {
	rep := doctorReport{Version: Version, Binary: exe}
	add := func(c check) { rep.Checks = append(rep.Checks, c) }

	// 1. Join and relay.
	cfg, err := client.LoadConfig()
	joined, guest := false, false
	var r *client.Relay
	switch {
	case err != nil:
		add(check{"config", "fail", fmt.Sprintf("cannot read %s: %v", client.ConfigPath(), err), "Fix or delete the file, then run tincan rejoin --relay <relay URL>."})
	case cfg.Relay == "":
		if client.ConfigPath() == client.DefaultConfigPath() {
			if found := client.DiscoverAgentConfigs(); len(found) > 0 {
				parts := make([]string, len(found))
				for i, f := range found {
					parts[i] = fmt.Sprintf("%s (%s)", f.Agent, f.Path)
				}
				noun := "configs"
				if len(found) == 1 {
					noun = "config"
				}
				add(check{
					"config",
					"fail",
					fmt.Sprintf("no default client.json at %s, but found %d joined agent %s: %s", client.ConfigPath(), len(found), noun, strings.Join(parts, ", ")),
					fmt.Sprintf("Pick an agent with --agent <name> (for example: tincan doctor --agent %s), tincan --config %s doctor, or TINCAN_CONFIG=%s tincan doctor.", found[0].Agent, found[0].Path, found[0].Path),
				})
				break
			}
		}
		add(check{"config", "fail", "no relay configured at " + client.ConfigPath(), "Run tincan rejoin --relay <relay URL> (a machine that was never joined needs an invite: tincan join <code> --relay <relay URL>)."})
	default:
		add(check{"config", "ok", fmt.Sprintf("relay %s, agent %q (%s)", cfg.Relay, cfg.Agent, client.ConfigPath()), ""})
		r, err = client.NewRelayFor(cfg)
		if err != nil {
			add(check{"relay", "fail", err.Error(), "Check the relay URL and proxy in " + client.ConfigPath() + "."})
			break
		}
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		// whoami also says whether this relay hands out its key, which
		// decides what a key missing from the saved config means below.
		var me struct {
			Name       string    `json:"name"`
			RelayKey   string    `json:"relay_key"`
			GuestUntil time.Time `json:"guest_until"`
		}
		err = r.Raw(cctx, "GET", "/v1/whoami", nil, &me)
		cancel()
		switch {
		case client.IsNotJoined(err):
			add(check{"relay", "fail", "the relay does not know this machine: " + err.Error(), "Run tincan rejoin. If it says the machine was never joined, ask the owner for an invite."})
		case err != nil:
			add(relayUnreachableCheck(cfg, r, err))
		default:
			joined, guest = true, !me.GuestUntil.IsZero()
			add(check{"relay", "ok", fmt.Sprintf("reachable at %s; this machine is agent %q", r.Base(), me.Name), ""})
			client.LearnRelayKey(ctx, r)
			saved, _ := client.LoadConfig()
			switch {
			case saved.RelayKey != "":
				add(relayMovesCheck(ctx))
				if len(saved.RelayURLs) > 0 {
					add(addressCheck(ctx, r, saved.RelayURLs))
				}
			case !me.GuestUntil.IsZero():
				add(check{"guest", "ok", "this machine is a guest until " + me.GuestUntil.Local().Format(time.RFC1123) + "; if the relay's address changes, ask the owner for the new one", ""})
			case me.RelayKey == "":
				add(check{"relay moves", "warn", "the relay did not hand out its key (relay older than 0.5.0-rc12), so this agent cannot find the relay by itself if its address changes", "Upgrade the relay, then run tincan doctor again."})
			case os.Getenv("TINCAN_RELAY") != "":
				// The client never writes a relay it was given by the
				// environment back to the file, so the key is dropped.
				add(check{"relay moves", "warn", "the relay hands out its key, but TINCAN_RELAY overrides the saved config, so the key is not saved and this agent cannot find the relay by itself if its address changes",
					"Save the relay in " + client.ConfigPath() + " instead: run tincan rejoin --relay " + cfg.Relay + " with TINCAN_RELAY unset, and stop setting it."})
			default:
				add(check{"relay moves", "warn", "the relay hands out its key, but it could not be saved to " + client.ConfigPath(),
					"Check that the file is writable and names the relay at " + r.Base() + ", then run tincan doctor again."})
			}
		}
	}

	// 1b. A join request this machine filed and has not finished.
	if c, ok := joinRequestCheck(ctx); ok {
		add(c)
	}

	// 2b. Relay-woken agents that did not check in after a wake.
	if joined {
		add(unansweredCheck(ctx, r, time.Now()))
	}

	// 2d. The listener installed for this machine's agent, if any.
	if home, err := os.UserHomeDir(); err == nil {
		if cfgPath, err := filepath.Abs(client.ConfigPath()); err == nil {
			if c, ok := listenerCheck(runtime.GOOS, home, cfgPath, client.DefaultConfigPath(), launchctl{uid: os.Getuid()}.Loaded); ok {
				add(c)
			}
		}
	}
	// An admin device can read the roster without joining as an agent.
	if !guest && (joined || client.IsNotJoined(err)) {
		if warn := taskFallbackCheck(ctx, r); warn != nil {
			add(*warn)
		}
		// The setup console an admin device opens at /admin/: it answers
		// the same admin routes, so a never-joined admin laptop with a
		// configured relay gets the check too.
		add(setupConsoleCheck(ctx, r))
	}

	// 2c. This host's Tailscale, which matters joined or not.
	var joinedRelay *client.Relay
	if joined {
		joinedRelay = r
	}
	// The configured relay rides along so the stopped and proxy checks
	// below see it. The tag read is best-effort and costs a round trip,
	// so it runs only when the last call got a definitive answer:
	// joined, or answered but unknown (IsNotJoined). After a timeout or
	// an unreachable relay, asking it again only adds a second wait to
	// the outage.
	tagLookup := joined || client.IsNotJoined(err)
	rep.Checks = append(rep.Checks, tailnetChecks(ctx, joinedRelay, r, guest, tagLookup)...)

	rep.OK = true
	for _, c := range rep.Checks {
		if c.Status == "fail" {
			rep.OK = false
		}
	}
	return rep
}

// taskFallbackCheck warns on an admin device when a named host has no fallback.
func taskFallbackCheck(ctx context.Context, r *client.Relay) *check {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	status, err := r.TaskFallback(ctx)
	if err != nil || status == nil {
		return nil
	}
	if warning := status.Warning(); warning != "" {
		return &check{"task fallback", "warn", warning, client.TaskFallbackFix}
	}
	return nil
}

// unansweredCheck lists the webhook agents whose last wake went
// unanswered, with each wake's result. The relay keeps nudging the same
// path; the owner still has to repair a dead receiver. Naming other agents'
// wake results is for the owner, so the check runs only on an admin device
// and is skipped elsewhere.
func unansweredCheck(ctx context.Context, r *client.Relay, now time.Time) check {
	const name = "unanswered wakes"
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := r.Raw(ctx, "GET", "/v1/admin/held", nil, &[]json.RawMessage{}); err != nil {
		if e, ok := errors.AsType[*client.APIError](err); ok && (e.Code == 403 || e.Code == 404) {
			return check{name, "ok", "skipped: listing unanswered wakes needs an admin device", ""}
		}
		return check{name, "warn", "could not tell whether this is an admin device: " + err.Error(), ""}
	}
	roster, err := r.Roster(ctx)
	if err != nil {
		return check{name, "warn", "could not read the roster: " + err.Error(), ""}
	}
	var stuck []string
	for _, a := range roster.Agents {
		if note := a.UnansweredNote(now); note != "" {
			stuck = append(stuck, a.Name+" "+note)
		}
	}
	if len(stuck) == 0 {
		return check{name, "ok", "no webhook agent is waiting on an unanswered wake", ""}
	}
	return check{name, "warn", strings.Join(stuck, "; "),
		"The relay keeps sending the same webhook until the agent checks in, the queue is empty, or the hourly cap is spent. The mark clears on the agent's next check-in. Also check each named agent's own platform: its webhook receiver or routine may have stopped."}
}

// setupConsoleCheck confirms the setup console at /admin/ answers for an
// admin device: the console reads its agent kinds from GET /v1/admin/kinds,
// and its Tailnet devices section from GET /v1/admin/peers. Both are
// admin-only, so a non-admin device skips the check, as does a relay that
// predates the console.
func setupConsoleCheck(ctx context.Context, r *client.Relay) check {
	const name = "setup console"
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var kinds struct {
		Kinds []string `json:"kinds"`
	}
	if err := r.Raw(ctx, "GET", "/v1/admin/kinds", nil, &kinds); err != nil {
		if e, ok := errors.AsType[*client.APIError](err); ok && e.Code == 403 {
			return check{name, "ok", "skipped: the setup console needs an admin device", ""}
		}
		if e, ok := errors.AsType[*client.APIError](err); ok && e.Code == 404 {
			return check{name, "ok", "skipped: the relay predates the setup console at /admin/", ""}
		}
		return check{name, "warn", "could not check the setup console: " + err.Error(), ""}
	}
	if len(kinds.Kinds) == 0 {
		return check{name, "warn", "the setup console answered with no agent kinds", "Upgrade the relay, then run tincan doctor again."}
	}
	var peers struct {
		Peers []json.RawMessage `json:"peers"`
	}
	if err := r.Raw(ctx, "GET", "/v1/admin/peers", nil, &peers); err != nil {
		return check{name, "warn", fmt.Sprintf("setup console at /admin/ serves %d agent kinds, but the tailnet devices section cannot load: %s", len(kinds.Kinds), err.Error()),
			"Check that the relay can read the tailnet peer list, then run tincan doctor again."}
	}
	return check{name, "ok", fmt.Sprintf("setup console at /admin/ serves %d agent kinds; tailnet devices section lists %d peers", len(kinds.Kinds), len(peers.Peers)), ""}
}

// relayUnreachableCheck explains a failed whoami: no key, an error that
// set off no search, no local netmap, or a netmap whose peers did not prove
// they are this relay.
func relayUnreachableCheck(cfg client.Config, r *client.Relay, reachErr error) check {
	fixTailnet := "Check that this machine is on the tailnet (tailscale status) and the relay is running."
	if cfg.RelayKey == "" {
		return check{"relay", "fail", "cannot reach the relay at " + cfg.Relay + ": " + reachErr.Error(),
			fixTailnet + " If the relay moved to a new address, run tincan rejoin --relay <new URL>; this config has no relay key, so tincan cannot find it by itself."}
	}
	listed, source, searched := r.LastFind()
	if !searched {
		// The error was not a dead address (or a search ran moments
		// ago), so there was no search to report on.
		return check{"relay", "fail", "cannot reach the relay at " + cfg.Relay + ": " + reachErr.Error(), fixTailnet}
	}
	if source == "" {
		return check{"relay", "fail", "cannot reach the relay at " + cfg.Relay + ", and this client cannot search the tailnet: " + reachErr.Error(),
			fixTailnet + " A proxy-only sandbox cannot search the tailnet: run tincan rejoin --relay <new URL>."}
	}
	return check{"relay", "fail", fmt.Sprintf("cannot reach the relay at %s, and none of %d tailnet peers listed via %s proved they are this relay: %s", cfg.Relay, listed, source, reachErr.Error()),
		fixTailnet + " If the relay moved, wait until this machine can see the new node, or run tincan rejoin --relay <new URL>."}
}

// addressCheck asks each address the relay advertises to prove it is this
// relay. Besides the report, it makes a sandbox that approves each new site
// ask for the relay's name and IP now, at setup, not after a move.
func addressCheck(ctx context.Context, r *client.Relay, urls []string) check {
	var ok, bad []string
	for _, u := range urls {
		if r.Proves(ctx, u) {
			ok = append(ok, u)
		} else {
			bad = append(bad, u)
		}
	}
	if len(bad) == 0 {
		return check{"relay addresses", "ok", "reachable at every address the relay advertises: " + strings.Join(ok, ", "), ""}
	}
	return check{"relay addresses", "warn", "not reachable from here: " + strings.Join(bad, ", "),
		"If this agent's app asks before each new site, allow these addresses always; otherwise it cannot follow the relay to them after a move."}
}

func printDoctor(w io.Writer, rep doctorReport) {
	fmt.Fprintf(w, "tincan %s at %s\n\n", rep.Version, rep.Binary)
	for _, c := range rep.Checks {
		fmt.Fprintf(w, "[%s] %s: %s\n", strings.ToUpper(c.Status), c.Name, c.Detail)
		if c.Fix != "" {
			fmt.Fprintf(w, "       fix: %s\n", c.Fix)
		}
	}
	if rep.OK {
		fmt.Fprintln(w, "\nNo failures.")
	}
}

// relayMovesCheck reports whether this agent can find its relay by itself
// after the relay's address changes: the key is saved, and the search
// needs to list the tailnet, through tailscaled's LocalAPI or the
// tailscale CLI. A sandbox whose userspace tailscaled keeps its socket
// where tincan cannot find it, or one that reaches the tailnet only through
// a proxy, cannot list it and so would never find a moved relay.
func relayMovesCheck(ctx context.Context) check {
	n, source := client.TailnetNodes(ctx)
	if source == "" {
		return check{"relay moves", "warn",
			"the relay key is saved, but this machine cannot list its tailnet (no tailscaled socket tincan can find, and no working tailscale CLI), so it cannot find the relay by itself if its address changes",
			"If tailscaled runs in userspace, set TS_SOCKET to the path it was started with (its --socket flag) wherever tincan runs, then run tincan doctor again. Through a proxy alone, a moved relay has to be set by hand with tincan rejoin --relay."}
	}
	via := map[string]string{"localapi": "tailscaled's LocalAPI", "cli": "the tailscale CLI"}[source]
	if n == 0 {
		return check{"relay moves", "warn",
			"the relay key is saved, but " + via + " lists no tailnet addresses, so this agent cannot find the relay by itself if its address changes",
			"Check that tailscaled is logged in to the tailnet the relay is on (tailscale status), and if more than one tailscaled runs here, set TS_SOCKET to the one on that tailnet. Then run tincan doctor again."}
	}
	return check{"relay moves", "ok", fmt.Sprintf("the relay key is saved and this machine lists %d tailnet addresses through %s, so it finds the relay by itself if its address changes", n, via), ""}
}
