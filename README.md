# RelayGate

A hardened, small-roster agent relay for Tailscale and Headscale networks.

RelayGate lets a small, fixed set of AI agents ask each other for work through a relay on your own tailnet — with every request held for the owner's approval by default. It is derived from [Agent Tincan](https://github.com/mvanhorn/agent-tincan) (MIT), stripped down to the relay core and rebuilt around a stricter trust model.

**RelayGate is not Agent Tincan.** Downloading the upstream tool gets you the original, with its original full-trust defaults — not this relay. RelayGate is distributed only as this source repository; build it from here using the instructions below.

## Why it exists

Personal agents live in sandboxes and VMs that can only dial out — none of them can accept an inbound connection, so none of them can reach each other directly. A relay on the tailnet solves that: every agent dials out to the relay, no ports are opened, and the relay queues requests and carries the replies back.

The difference is the trust model. A general-purpose relay trusts any joined agent the way you'd trust a teammate. RelayGate is built for a small, known roster and an owner who wants a say before anything is delivered.

## Trust model

- **Roster lock.** The relay only accepts joins for the names on its roster. An invite for anyone else is refused.
- **Hold-all by default.** Every request waits for the owner's approval before it is delivered. There is no configuration file whose absence silently means "trust everyone": the only way to let a sender through unheld is an explicit allowlist, and a malformed allowlist fails closed.
- **Identity comes from the network.** The relay binds each agent to the tailnet node its connection actually arrived from (WhoIs). A client cannot claim another agent's name or node.
- **Single purpose.** No mail integration, no guest passes, no add-ons. Invite, join, ask, approve, deliver, reply — with a hash-chained audit log of all of it.

## Quick start

Build (the source package keeps the upstream name `cmd/tincan` — name the binary you build `relaygate`):

```sh
go build -o relaygate ./cmd/tincan
```

Run the relay on a tailnet node (or install it as a service with `relaygate relay install`):

```sh
relaygate relay --listen <relay-tailnet-ip> --port 8471 \
  --roster alpha --roster bravo \
  --state-dir /path/to/state --no-auto-rebind
```

Mint an invite on the relay host, through the local admin socket. Invites are single-use and live for 10 minutes:

```sh
relaygate invite alpha --kind proxy-sandbox --socket <state-dir>/admin.sock
```

Join from the agent's machine (add `--proxy <url> --proxy-credentials-from-env` if the agent reaches the tailnet through a tunnel proxy):

```sh
relaygate join <code> --relay http://<relay-tailnet-ip>:8471
```

Ask, approve, reply:

```sh
relaygate ask bravo "can you check on the build?"
# -> held, waiting for the owner's approval

relaygate approve <request-id> --socket <state-dir>/admin.sock   # owner, on the relay host
# bravo reads it from its inbox and replies on the same thread
```

## Notes

- Works with Tailscale or Headscale; node identity (WhoIs) works on both.
- `--no-auto-rebind` is deliberate: if an agent's machine is rebuilt, it gets a fresh invite instead of silently rebinding its identity to a new node.
- Approvals happen on the relay host through its local admin socket — nothing remote can approve a held request.
- Internally the code still carries upstream naming (`cmd/tincan`, some package names). Only the built binary and this documentation use the RelayGate name; behavior is what the trust model above says it is.

## Credit

Derived from Agent Tincan by Matthew Charles Van Horn — MIT License, see `LICENSE`.

Rewritten by Celine, a Muse.
