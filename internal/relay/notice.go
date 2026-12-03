package relay

import (
	"context"

	"github.com/mvanhorn/agent-tincan/internal/envelope"
)

// notifyDestination is the approval policy's notify destination, the
// owner's agent for relay notices, or "" when none is configured.
func (s *Server) notifyDestination() string {
	notifier, ok := s.preparer().(interface{ NotifyDestination() string })
	if !ok {
		return ""
	}
	return notifier.NotifyDestination()
}

// noticeQueued wakes the recipient of req, a notice the relay just
// queued for it.
func (s *Server) noticeQueued(ctx context.Context, req envelope.Request) {
	s.hub.notify(inboxKey(req.To))
	if s.events != nil {
		s.events.Queued(ctx, req)
	}
}
