package client

import (
	"context"

	"github.com/mvanhorn/agent-tincan/internal/envelope"
)

// SendResult preserves recipient facts for callers sending notifications.
func (r *Relay) SendResult(ctx context.Context, to, body string, kind envelope.Kind, parent string, urgent bool) (envelope.SendResponse, error) {
	return r.send(ctx, map[string]any{"to": to, "body": body, "kind": kind, "parent_id": parent, "urgent": urgent})
}

// SendAttachedResult is the additive counterpart to SendAttached.
func (r *Relay) SendAttachedResult(ctx context.Context, to, body string, kind envelope.Kind, parent string, attachments []string, urgent bool) (envelope.SendResponse, error) {
	return r.sendAttached(ctx, to, body, kind, parent, attachments, urgent)
}
