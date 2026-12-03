package cli

// socketShared names the per-agent record shared by an agent's windows
// on one machine; socketlock_unix.go and socketlock_other.go lock it.
type socketShared struct {
	dir, agent string
}
