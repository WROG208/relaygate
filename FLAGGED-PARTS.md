# Flagged parts — Agent Tincan strip-down (branch `sister-relay`)

This file records every part of upstream agent-tincan (mvanhorn/agent-tincan
@ 152b2f5) that was flagged during the security review before the fork was
adopted as the base for a private two-agent relay ("sister relay": agents
`celine` and `vanessa` only). For each item: what it is, where it lived, why
it was flagged, and what the strip-down did about it. Stage 1 (surface cuts)
and Stage 2 (trust default, roster lock, AgentMail removal) dispositions are
recorded per item.

Status words: **cut** (removed in this branch), **kept** (still present,
deliberately), **dormant** (code remains but nothing can reach it; a later
stage must decide whether to remove it).

---

## 1. Full-trust default between joined agents

- **What:** Any agent that joins the team is fully trusted by default: a
  request from a joined teammate is acted on as if the owner asked, with no
  per-request approval unless the owner configures the approval gate
  (approval.json) for chosen agents. The README and trust model say this
  plainly.
- **Where:** `internal/policy` (approval policy), relay send path in
  `internal/relay/server.go`; described in README "Trust model" and
  `docs/trust-model.md`.
- **Why flagged:** For a relay whose whole purpose is letting two AIs task
  each other unattended, "joined = trusted with everything" means a
  tricked or compromised agent gets the other agent's full powers. The
  approval gate exists but is opt-in per sender/target.
- **Stage 1:** **kept, unchanged.** Flipping the default to
  gate-everything is Stage 2's job (it changes behavior, not surface). The
  approval-gate machinery (`internal/policy`, approval.json handling, held
  requests, the phone approval page) is fully preserved.
- **Stage 2: FIXED — the default is flipped.** `policy.Approval.Held` now
  holds every ask unless approval.json explicitly allows that
  sender→target pair: an entry for a target is that target's whole rule,
  and `{"from": []}` is the allowlist entry that holds nothing. A missing
  approval.json means gate-all, not open. A malformed file fails closed:
  `LoadApproval` errors so the relay refuses to start; one appearing at
  runtime holds everything under the last valid copy, or — when no valid
  copy was ever read — surfaces the error so sends are refused (503),
  never delivered. The built-in per-kind holds (council/pass/dot-web/
  duet-web) are gone with their kinds; the guest hold remains, ahead of
  the gate as before. A nil `*Approval` (no policy installed — only tests
  and testrelay) still holds nothing; production always installs one via
  `LoadApproval`. Tests: policy approval suite (missing → held, broken →
  fail closed, reload failure/recovery), relay
  `TestDefaultGateHoldsWithoutApprovalFile` (no file → held, inbox empty,
  owner approve → delivered, reply round-trips) and
  `TestAllowlistedPairSkipsHold`. README "Owner approval" and
  `docs/trust-model.md` describe the new default.
- **Roster lock (Stage 2, related):** the relay takes `--roster
  celine,vanessa`; with it set, `identity.Directory` refuses invite
  creation, invite redemption, and join requests for any name not listed
  (`ErrNotOnRoster`), including codes minted before the roster was set.
  Unset keeps upstream behavior. Already-joined agents are not removed.
  Tests: `internal/identity/roster_test.go`.

## 2. The relay reads all traffic (no end-to-end encryption)

- **What:** The relay terminates every request and reply in plaintext; it
  stores bodies in its SQLite queue and renders previews for held-request
  approval. Whoever controls the relay host sees everything.
- **Where:** `internal/relay`, `internal/store`.
- **Why flagged:** The relay is a single point of total visibility. Fine
  when the relay host is the owner's own always-on box and both agents are
  the owner's; not fine on any shared or third-party host.
- **Stage 1:** **kept** (inherent to the design; the mitigation is hosting:
  Stage 4 deploys the relay on the owner's own hardware only).

## 3. Unattended wake

- **What:** The relay can wake a sleeping agent when a request arrives —
  webhook POST, email, or a `tincan wait` long-poll loop — so asks are
  acted on with nobody watching. Platform wake scripts ran the agent's
  runtime headless, some with approvals off.
- **Where:** `internal/wake`, `internal/relay` wake config, `examples/`
  wake scripts, `tincan listen` machinery in `internal/cli`.
- **Why flagged:** Unattended execution is the risk multiplier for item 1:
  a request that arrives at 3 AM runs at 3 AM.
- **Stage 1:** **kept in narrowed form.** The relay-side waker, the webhook
  and wait methods, and the generic listen/command machinery stay (the
  proxy-sandbox path depends on `tincan wait`). All per-platform wake
  adapters and scripts are **cut** (see item 11).
- **Stage 2:** the email wake method is **cut** with AgentMail (item 18);
  webhook is now the only relay-side wake method.

## 4. `curl | sh` installer and agents.txt onboarding

- **What:** Upstream onboarding was a website (`site/`) serving
  `install.sh` (piped to a shell) and an `agents.txt` file agents were
  told to fetch and follow — remote instructions fetched at join time.
- **Where:** `site/` (install.sh, agents.txt), `tincan onboard`
  (`internal/cli/onboard.go`, `internal/onboard` kit/template machinery).
- **Why flagged:** Pipe-to-shell install plus fetch-and-follow onboarding
  text is exactly the supply-chain shape this fork exists to avoid; the
  onboarding text also steered agents toward every platform adapter.
- **Stage 1:** **cut.** `site/` deleted; `tincan onboard` and
  `tincan connect` commands deleted; `internal/onboard` reduced to the
  small agent-kind registry the relay and policy still need
  (`internal/onboard/onboard.go`). Joining is by invite code through the
  relay only.

## 5. Releases built on the maintainer's personal Mac

- **What:** Upstream's 89 releases were cut on the maintainer's own
  machine (CI does not publish); checksums exist but the build was not
  reproducible from CI.
- **Where:** release tooling in `internal/cli` (release tools command),
  install/upgrade docs.
- **Why flagged:** A personal-machine build pipeline is a trust decision,
  not a verified artifact chain.
- **Stage 1:** **cut** (the release-tools command and the
  download-from-GitHub install path are gone). This fork builds from
  pinned source only; producing our own signed builds is a later-stage
  decision.

## 6. Relay `--dist` binary distribution / agent upgrade channel

- **What:** The relay could serve agent binaries (`GET /v1/dist`,
  `--dist <dir>`, `--release-url`) and agents could self-upgrade from it
  (`tincan upgrade`, `tincan relay-upgrade`, relay self-upgrade via
  `POST /v1/admin/relay/upgrade`). The relay could effectively push code
  to every agent.
- **Where:** `internal/relay/dist.go`, `internal/relay/selfupgrade.go`,
  `internal/client/relayupgrade.go`, `internal/cli/upgrade.go`,
  `internal/cli/relayupgrade.go`, `internal/cli/relay_selfupgrade.go`,
  `internal/cli/releasetools.go`, `RemoveOldBinaries` in `cmd/tincan`.
- **Why flagged:** A relay that can hand agents new binaries is a remote
  code-delivery channel pointed at every machine on the team. For this
  fork that channel must not exist at all.
- **Stage 1:** **cut, completely.** Server routes, client upgrade path,
  CLI commands, the `upgrade_available` hints in whoami/poll/inbox
  responses, and the startup cleanup of old binaries are all removed.
  Agents can never receive binaries from the relay.

## 7. Council

- **What:** A "council" agent that broadcasts one question to every model
  vendor on the team and synthesizes the answers.
- **Where:** `internal/council`, `internal/cli/council.go`, council kind
  handling in relay/policy/store, `docs/adapters/council.md`.
- **Why flagged:** Every council ask ships the owner's question to every
  vendor at once — the widest possible disclosure surface — and the
  council kind bypassed the default hold only by special-casing.
- **Stage 1:** **cut.** Package, command, kind, and all special cases in
  relay/policy removed.

## 8. Pass the conversation

- **What:** "Pass" moved a live conversation from one vendor's chat
  (e.g. a ChatGPT thread) to another agent, carrying the chat contents
  across vendors.
- **Where:** `internal/pass`, pass parsing in the relay
  (`relay.Config.ParsePass`, `PassRef`), held-request pass previews,
  `docs/adapters/pass.md`.
- **Why flagged:** It exists to move conversation contents between
  vendors — the opposite of keeping each sister's traffic inside the
  relay.
- **Stage 1:** **cut.** Package, relay parsing, and CLI rendering removed.
  One remnant is **dormant**: `envelope.PassGroupPrefix`, a group-naming
  prefix woven into store search/SQL; no pass groups can be created now,
  and removing the prefix is a store-schema decision for a later stage.

## 9. History agent + Chrome extension

- **What:** A history agent that reads the owner's past chats across
  vendors, plus a Chrome extension (with native messaging hosts) that
  reports browser state and drives web chats.
- **Where:** `internal/history` (~15.7k lines), `extension/`,
  `internal/cli/history.go`, doctor's native-host checks,
  `docs/adapters/history.md`, `docs/chrome-web-store.md`.
- **Why flagged:** The largest privacy surface in the codebase: one
  component whose job is reading everything the owner ever said to every
  vendor, reachable as a teammate.
- **Stage 1:** **cut.** Both packages, the extension, the commands, and
  the doctor checks are gone. The generic service-install machinery that
  lived inside `internal/history` was extracted to `internal/svcdef`
  first, because kept features (listen install, relay install, the relay
  watchdog) build on it.

## 10. Web agents (chatgpt-web, claude-web, grok-web, gemini-web, perplexity-web, copilot-web, dot-web/duet-web)

- **What:** Agents that operate the owner's logged-in vendor web accounts
  through a browser: they receive asks, type them into the vendor's site,
  and read the replies; they report sign-in/limit status to the relay,
  hand asks back when limited, and asks fail over between them.
- **Where:** web-status endpoints and failover in `internal/relay`
  (`web_status.go`, `failover.go`), `internal/client/web_status.go`,
  room context packing for web members, the gateway
  (`internal/gateway`, `internal/mcpserver` exposure), web adapter docs.
- **Why flagged:** They act inside the owner's personal vendor accounts,
  inherit those sessions' full access, and their limit/failover machinery
  quietly reroutes asks between vendors.
- **Stage 1:** **cut.** Web-status reporting, handback, the failover
  sweep, web room context, and the web kinds are removed. (The generic
  fallback feature — "asks X leaves untaken move to Y" — is a separate,
  owner-configured mechanism and is **kept**.) The MCP server and the
  public MCP/OAuth gateway existed to serve these and other external
  hosts; both are **cut** (see item 13).

## 11. Wake adapters for other platforms

- **What:** Per-platform wake/listen integrations for Codex, Grok, Gemini
  (Antigravity), Copilot, Cursor, Claude Code (channel + session socket),
  Hermes, OpenClaw, the T3 bridge, and the macOS app launcher — scripts
  and config surgery (e.g. writing approval modes into Codex's config)
  that let the relay start those runtimes unattended.
- **Where:** `examples/` wake scripts and adapter example dirs,
  `internal/cli/listen_codex.go` / `listen_agy.go` / `socketwake.go` /
  `claudesock.go` / `window*.go` / `hook.go`, `internal/t3bridge`,
  `internal/macapp`, `cmd/agent-tincan-app`, `internal/wake` script
  tests for those platforms.
- **Why flagged:** Each adapter is another runtime with unattended
  execution rights and its own config-file write access; none of them is
  a Muse proxy sandbox, which is the only agent shape this fork runs.
- **Stage 1:** **cut.** The examples registry now ships no installable
  wake scripts; the listen-install machinery remains but installs only
  what the registry offers (nothing, until a sister-specific wake is
  written), and the name-based install/refresh tests went with the
  scripts. The relay watchdog (`internal/watch`, `tincan relay-watch`)
  is **kept**.

## 12. Guests + A2A publishing

- **What:** Time-boxed guest access (`tincan connect --guest`,
  `tincan invite --guest`): outsiders who may ask listed teammates, with
  terms (ask lists, expiry) enforced by the relay; plus A2A publishing,
  which exposed chosen teammates to A2A clients on the open internet via
  the public gateway.
- **Where:** `internal/cli/connect.go` guest flags, guest invite/connect
  handlers in `internal/relay/guests.go`, `docs/a2a.md`, the gateway.
- **Why flagged:** Any path by which a non-teammate can reach the sisters
  defeats the point of a two-agent private relay; A2A publishing put a
  public card and endpoint on the internet.
- **Stage 1:** **partially cut — read carefully.** The guest *creation
  surface* is cut: no CLI flags, no invite/connect guest handlers, no
  A2A (the gateway is gone). The guest *enforcement plumbing* is
  **dormant, still present**: `internal/relay/guests.go` also carries the
  shared caller-resolution and gate middleware every request passes
  through, and identity/store/policy keep guest-term types. With no way
  to create a guest, no guest can exist; but the dormant tier should be
  removed in a later, dedicated surgery rather than ripped out of the
  request path in Stage 1. Test note: `internal/testrelay`'s `JoinGuest`
  helper now mints the guest invite through the identity directory
  directly (the HTTP endpoint is gone) and redeems it over HTTP as
  before, so the surviving guest-gate tests (health routes, task host,
  task assignment) still exercise the dormant enforcement; the guest
  tier's own end-to-end tests were removed with the creation surface.

## 13. MCP server and public gateway

- **What:** `tincan mcp` exposed the tincan tools to MCP hosts (Claude
  Code, OpenClaw, etc.); the gateway (`--chatgpt-gateway`) put an
  OAuth-protected MCP endpoint on a public hostname for virtual agents.
- **Where:** `internal/mcpserver`, `internal/gateway`,
  `internal/cli/mcp.go`, gateway flags and listeners in the relay
  command.
- **Why flagged:** The sisters talk to the relay through the tincan CLI
  (`ask` / `reply` / `inbox` / `wait`); an MCP endpoint — especially a
  public one — is an additional, unnecessary control surface.
- **Stage 1:** **cut.** The proxy-sandbox CLI path does not depend on
  either package (verified by the build).

## 14. Proxy credentials stored in the join config

- **What:** For Muse-style proxy-only sandboxes, joining stores the
  tunnel-proxy credentials in tincan's own client config so the agent
  can reach the relay through the egress proxy.
- **Where:** `internal/client` config handling; join flow in
  `internal/cli`.
- **Why flagged:** Credentials at rest in a second store, readable by
  anything that can read the agent's config directory.
- **Stage 1:** **still present.** This is how the proxy-sandbox path
  works (it matches this deployment's sandbox design: egress proxy plus
  tunnel proxy on port 3130). Flagged here so the Stage 2/3 identity
  work revisits it — the config file must stay mode-restricted and the
  credential scope minimal.
- **Stage 3:** **file permissions verified live; directory gap found and
  patched.** On relay host and second host test joins, the written client config
  was mode 0600 in every case (`SaveConfigTo` →
  `internal/client/attachfiles.go: writePrivate`, temp file + Chmod 0600
  + rename). The config *directory*, however, was only 0700 when tincan
  created it: `SaveConfigTo` used `MkdirAll(dir, 0700)`, which leaves a
  pre-existing directory's permissions untouched (observed: a
  pre-created clients dir stayed 775). Patched in the working tree:
  `SaveConfigTo` (`internal/client/config.go`) now chmods an existing
  directory to 0700 on save, mirroring `ensurePrivateDir`. Verified
  live on second host: a pre-existing 775 directory was tightened to 700 by a
  re-join with the patched client, config file 600. Still open for
  Stage 4: the credential *contents* question (a saved proxy password
  vs `--proxy-credentials-from-env`) — note the Stage 3 test found this
  VM's tunnel proxy (port 3130) only establishes CONNECT to port 22,
  so a Muse sandbox cannot reach a relay on a tailnet port through it
  at all in the current deployment (see item 19).
- **Stage 3 completion (Dec 3, 2026): credential-contents question
  RESOLVED for this deployment.** Celine's production join from this VM
  used `--proxy http://hatch-egress-proxy:3130
  --proxy-credentials-from-env`: the saved config
  (`~/.config/tincan/celine.json`, mode 0600, directory 0700) contains
  only the proxy URL and the `proxy_credentials_from_env` flag — **no
  proxy password is stored at rest**; each command takes the current
  password from the environment. The earlier "CONNECT to port 22 only"
  conclusion was superseded by the completion run (see item 19): the
  failures were the then-missing Headscale ACL grant and a no-listener
  probe artifact, not a proxy port restriction.

## 15. Auto-rebind of rebuilt machines

- **What:** A rebuilt machine (new Tailscale node, same machine name or
  a `-1` suffix) is re-admitted as its old agent automatically on first
  contact, inheriting the old agent's identity and queued requests.
- **Where:** relay join/rebind path in `internal/relay/server.go`,
  `tincan rejoin` in `internal/cli/rejoin.go`; `--no-auto-rebind` turns
  it off.
- **Why flagged:** Name-based re-admission is identity by assertion: a
  new node that can claim the name inherits the agent. Upstream's guards
  (same Tailscale login, old node offline, untagged node) reduce but do
  not remove the concern, and Headscale's WhoIs behavior is untested.
- **Stage 1:** **kept, unchanged.** Stage 3 (Headscale identity check)
  must verify what a rebind actually proves on our Headscale before the
  relay is trusted; `--no-auto-rebind` is available if it falls short.
- **Stage 3:** **restart behavior verified; the rebind path itself not
  exercisable in this environment.** Test relays on relay host and second host
  were restarted mid-test (same state dir): all joined agents resumed
  calling with no new invite and no re-join, under both the default and
  `--no-auto-rebind`, because bindings persist in the relay DB and the
  nodes' identities never changed. The hash-chained audit log recorded
  the full lifecycle (joined / held / approved / delivered / claimed /
  replied) and **zero `rebind` events** on both relays. A true rebind
  needs a *new* tailnet node (new StableID) presenting an existing
  machine name; manufacturing one would mean enrolling a new node into
  Alex's production Headscale under an existing name, which was out of
  scope for this stage. So: what a rebind proves under Headscale is
  still unverified — the guards in `ResolveCaller`/`readmit` are as
  shipped upstream. Recommendation carried to Stage 4: run production
  with `--no-auto-rebind` until a rebind is deliberately tested, since
  the sisters' machines are stable and a rebuilt machine can simply be
  re-invited by the owner.
- **Stage 3 completion (Dec 3, 2026): recommendation ADOPTED.** The
  production relay on relay host runs with `--no-auto-rebind`. Restart
  persistence was re-verified with a live joined agent: the relay
  service was restarted twice and celine's client (`agents`, `inbox`,
  `ask`) worked immediately afterwards with no re-join and no rebind
  event (her node identity never changed; audit shows only the
  original `joined` event). A true rebind remains deliberately
  untested; a rebuilt agent machine gets a fresh owner-minted invite
  instead.

## 16. Notes teammate

- **What:** A notes agent (Apple Notes / Bear backends) that other agents
  could ask to save and retrieve notes; requests to it got a special
  30-day TTL.
- **Where:** `internal/notes`, the notes kind, `relay.Config.NotesRequestTTL`
  and the `--notes-ttl` flag, task-filing's quiet-task classification.
- **Why flagged:** Not needed by the sisters, and its special TTL and
  quiet-filing rules were invisible exceptions in the relay's core paths.
- **Stage 1:** **cut.** `requestTTL` is now uniform; the notes kind is
  unknown to the registry.

## 17. Negative finding: no phone-home or telemetry

- **What was checked:** A full-text sweep of the upstream tree for
  outbound calls, analytics, and telemetry endpoints, and a read of the
  join/relay/wake paths.
- **Result:** Nothing found. The only outbound traffic is the relay's own
  (tailnet), configured webhooks, push notifications for the phone
  approval page (webpush, owner-configured), and the update/dist
  channels described in items 5–6 (now cut). The `tincan` binary does
  not report usage anywhere.

## 18. AgentMail: third-party email wake and reply channel

- **What:** Upstream could wake an agent by email through AgentMail
  (api.agentmail.to, a third-party service): count-only wake emails, an
  opt-in `include_requests` mode that emailed each open ask's full text
  off the tailnet, and a relay poll of the AgentMail inbox that recorded
  verified emailed replies as the agent's answers (HMAC reply tags under
  an `email-tag-key` file).
- **Where:** `internal/wake/agentmail.go`, `internal/wake/requestmail.go`,
  the `email` wake method and `Options.AgentMailAPI/OpenAsks/RequestTag`,
  `internal/relay/emailreplies.go` + `emailtag.go`, `internal/store`
  email-reply bookkeeping (`ReplyByEmail`, the `email_replies` table),
  and the relay's `--reply-grace`/email-poll wiring in `internal/cli`.
- **Why flagged:** A hard dependency on an outside email service for a
  private two-agent relay: request text leaves the tailnet, replies are
  attributed by email headers and tags instead of Tailscale identity, and
  the sisters have their own mail. Nothing kept depends on it — webhook
  and wait wakes cover the deployment.
- **Stage 2: CUT, completely** (not gated behind an opt-in; nothing was
  load-bearing). Removed: the AgentMail client and request-mail sender,
  the `email` wake method and its config fields (`email_to`,
  `agentmail_inbox`, `agentmail_key`, `include_requests`), the relay's
  inbox polling and reply-by-email path (`recordReply` is API-only now),
  the store's email-reply functions and migration, the `email-tag-key`
  file handling, and `Config.EmailPollEvery`. A wake.json still naming
  method `email` is now rejected as an unknown method, so an old config
  fails loudly at startup rather than silently not waking. Existing
  databases keep their (now unused) `email_replies` table; nothing reads
  or writes it. Docs updated: README, `docs/trust-model.md` (the Email
  replies section is now a removal note), `docs/protocol.md`. Historical
  mentions remain only in `docs/plans/` (dated upstream planning files).

## 19. WhoIs identity under Headscale (Stage 3 test result)

- **What was tested:** Whether the relay's identity path —
  `internal/identity/whois.go: LocalResolver.WhoIs`, i.e. the
  `tailscale.com/client/local` LocalAPI `WhoIs` call against the host's
  Headscale-fed tailscaled — correctly attributes connections when the
  control server is Alex's Headscale (droplet), not public Tailscale.
  Temporary test relays ran on relay host (<relay-tailnet-ip>:47899)
  and second host (<test-relay-tailnet-ip>:47899) with `--roster celine,vanessa`
  and scratch state dirs; everything was torn down afterwards.
- **Verdict: WhoIs WORKS under Headscale.** Joins were recorded in the
  relay DB with the WhoIs-resolved identity: on relay host, agents `celine`
  and `vanessa` bound to the relay host node
   (Headscale node IDs are small integers, unlike
  public Tailscale's opaque StableIDs — the code treats them as opaque
  strings, so this is compatible). The `tailscale whois` CLI against
  the same LocalAPI likewise resolved a peer (an agent node
  <agent-tailnet-ip>) to its machine name and owning user. The full Stage 2
  flow (ask → held by default → owner approve via local admin socket →
  delivered → claimed → reply round-trip) ran end-to-end on the relay host
  relay, and the roster lock refused an off-list invite
  (`mallory: the name is not on this relay's roster`, HTTP 400).
  Callers are only ever attributed to agents bound to the node WhoIs
  resolves (`internal/identity/directory.go: ResolveCaller` — a claimed
  name not bound to the caller's node is refused with `ErrNotJoined`,
  covered by the identity package tests); no bearer-token replacement
  is needed.
- **The real blocker is reachability, not identity.** Alex's Headscale
  policy is least-privilege per flow, so most node pairs cannot open
  arbitrary TCP connections to each other at all:
  - relay host and second host are mutually *invisible*: neither appears in the
    other's `tailscale status` netmap, `tailscale ping` reports
    "no matching peer", and ICMP is 100% loss. A client on second host
    cannot reach a relay on relay host (and vice versa) without a new
    policy grant.
  - The droplet sees second host and exchanges traffic with it, and
    `tailscale ping` succeeds, but TCP connects from the droplet to
    second host ports 22 and 47899 time out (dropped by the packet filter);
    from second host and third host, only port 22 to the droplet connects —
    port 47899 is dropped, not refused. The grants are port-scoped.
  - This VM's tunnel proxy (the Muse sandbox path, port 3130) only
    establishes CONNECT to port 22; a proxy-sandbox join to a relay on
    a tailnet high port fails with EOF before reaching the relay.
- **Stage 4 decision for Alex:** pick the relay's home port and add
  explicit Headscale policy grants for exactly the flows the sisters
  need (agent nodes → relay host:port, and each Muse sandbox's egress
  path), or place the relay where existing grants already reach. No
  code change in tincan can substitute for those grants; identity is
  ready when the network is.
- **Stage 3 completion (Dec 3, 2026): decision made and executed.**
  Alex chose the ACL-grant option. Production relay runs on relay host,
  `--listen <relay-tailnet-ip> --port 8471` (8471 chosen deliberately; the code
  default is `--port 80`), roster `celine,vanessa`, no approval.json
  (hold-all), `--no-auto-rebind`, as the systemd user service
  `tincan-relay.service` (linger enabled), state dir
  `/opt/relaygate/state`. Headscale policy change followed the
  established flow — backup
  (`/etc/headscale/policy.hujson.bak-2026-12-03-pre-relaygate-acl`),
  `headscale policy check` on a candidate, swap, SIGHUP reload,
  verify: exactly one grant appended (22 → 23),
  `Headscale grant: agent node → relay node, tcp:8471.`
  ` — the agent node (Celine's VM) to relay host's relay
  port only. No routes were touched. Relay host's netmap packet filter
  confirms the rule. **Correction to the earlier test conclusion:**
  the tunnel proxy does not restrict CONNECT to port 22 — with the
  grant in place, celine's proxied join to <relay-tailnet-ip>:8471 succeeded
  end-to-end and the relay recorded the binding purely from WhoIs:
  `celine` → kind
  `proxy-sandbox` (audit seq 1, `joined`). The live cross-node claim
  question is thereby answered for the real path: a caller is
  attributed to the agent bound to its WhoIs node, nothing else.
  Production roster refusal re-verified (`mallory` → HTTP 400).
  **Still open:** Vanessa has no node on this Headscale yet — when
  her sandbox joins the tailnet, it needs its own matching grant
  (her node → <relay-tailnet-ip> tcp:8471) before her invite can be redeemed.
  Also open: the phone approval page serves admin devices only and no
  `--admin` machine is configured, so approvals currently run through
  the relay's local admin socket on relay host; naming an admin device
  (e.g. Alex's desktop node) is an owner decision.

## Kept deliberately (not flagged, or flagged and accepted)

- `internal/relay`, `internal/store` (SQLite queue), `internal/identity`,
  `internal/policy` and the approval gate — the core the fork builds on.
- Audit log / trace (`tincan trace`, `tincan audit`) — kept and relied
  on for Stage 2's trust work.
- The phone approval page (`internal/phone`, relay push) — kept; it is
  how held requests reach the owner.
- Rooms, tasks, leases, schedules, attachments, fallback chains — kept;
  they are generic team machinery the sisters may use.
- `internal/identity/virtual.go` (virtual/gateway agent addresses) is
  **dormant** after the gateway cut; it is part of the kept identity
  package and its tests pass. Removal decision deferred with item 12.
