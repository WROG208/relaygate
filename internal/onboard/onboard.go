// Package onboard is the registry of agent kinds the relay knows. A kind
// says how an agent runs and wakes; the relay, the policy package and the
// store special-case a few of them. This fork keeps only the kinds its two
// proxy-sandbox agents, the owner's phone and the relay's own machinery
// use; every vendor platform kind (web chats, CLI adapters, hosted
// services) was removed with the features that needed them.
package onboard

import "slices"

// Agent kinds. Kinds share the agent-name shape: lowercase words such as
// proxy-sandbox or vm-webhook.
const (
	// KindVMWebhook is an always-on agent on a VM or host the relay wakes
	// with a webhook POST.
	KindVMWebhook = "vm-webhook"
	// KindProxySandbox is an agent in a sandbox with no inbound
	// connections that dials out through a proxy and wakes by long-poll
	// wait: Muse's shape, and the kind both agents on this team run.
	KindProxySandbox = "proxy-sandbox"
	// KindPhone is the owner's phone, joined from the relay's phone page.
	// A phone asks and is never asked.
	KindPhone = "phone"
	// KindScheduled is the relay's own scheduled-ask sender.
	KindScheduled = "scheduled"
	// KindGeneric is any agent whose runtime the relay does not know.
	KindGeneric = "generic"
)

// Kinds is every kind an invite or join may name.
var Kinds = []string{KindVMWebhook, KindProxySandbox, KindPhone, KindScheduled, KindGeneric}

// KnownKind reports whether kind is one of the registry's kinds. An empty
// kind is always known: it means the runtime is unknown.
func KnownKind(kind string) bool { return kind == "" || slices.Contains(Kinds, kind) }

// RequestableKind reports whether a join request may ask for kind. A
// proxy-sandbox agent cannot be woken by a join request's approval alone,
// so it joins by invite only.
func RequestableKind(kind string) bool { return KnownKind(kind) && kind != KindProxySandbox }

// runtimeNames maps a stock agent name to the kind it implies when
// nothing else says.
var runtimeNames = map[string]string{
	"muse": KindProxySandbox,
}

// RuntimeKind returns the kind a roster name implies when nothing else
// says, "" for a name that is not a stock runtime.
func RuntimeKind(name string) string { return runtimeNames[name] }

// stockGoodAt is the stock good-at line for a kind, shown on the roster
// when the agent has not set its own.
var stockGoodAt = map[string]string{
	KindPhone: "the owner's phone; asks only, never answers",
}

// StockGoodAt returns the stock good-at line for an agent: its stored
// kind's line, or with no stored kind the line of the runtime its name
// is, "" for none.
func StockGoodAt(name, kind string) string {
	if kind == "" {
		kind = runtimeNames[name]
	}
	return stockGoodAt[kind]
}
