package cli

import (
	"strings"

	"github.com/mvanhorn/agent-tincan/internal/onboard"
	"github.com/spf13/cobra"
)

// kindCmd and goodAtCmd maintain the roster facts the relay keeps about
// each agent: its runtime kind and the line saying what it is good at.

func kindCmd() *cobra.Command {
	var relayURL, socket string
	cmd := &cobra.Command{
		Use:   "kind <name> <kind>",
		Short: "Set an agent's kind (admin devices only)",
		Long: `Record which runtime an agent is, so the relay and its teammates know
what shape of teammate it is. Pass "" as the kind to clear it.

Kinds: ` + strings.Join(onboard.Kinds, ", "),
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := adminRelay(socket, relayURL)
			if err != nil {
				return err
			}
			if err := r.SetKind(cmd.Context(), args[0], args[1]); err != nil {
				return olderRelayKind(err, args[0], args[1], false)
			}
			if args[1] == "" {
				cmd.Printf("Cleared the kind of %q.\n", args[0])
				return nil
			}
			cmd.Printf("%q is now kind %s.\n", args[0], args[1])
			return nil
		},
	}
	cmd.Flags().StringVar(&relayURL, "relay", "", "relay URL (default: saved config)")
	cmd.Flags().StringVar(&socket, "socket", "", "relay admin socket (when running on the relay host)")
	return cmd
}

func goodAtCmd() *cobra.Command {
	var relayURL, socket string
	cmd := &cobra.Command{
		Use:   "good-at <name> <line>",
		Short: "Set the line saying what an agent is good at (admin devices only)",
		Long: `Record one short line saying what an agent is good at, shown on its entry in
"tincan agents" so teammates can pick the right one.
Pass "" as the line to clear it. Kinds with a stock line then show their
default line.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := adminRelay(socket, relayURL)
			if err != nil {
				return err
			}
			stored, err := r.SetGoodAt(cmd.Context(), args[0], args[1])
			if err != nil {
				return olderRelayGoodAt(err)
			}
			if stored == "" {
				cmd.Printf("Cleared the good-at line of %q.\n", args[0])
				return nil
			}
			cmd.Printf("%q is now good at: %s\n", args[0], stored)
			return nil
		},
	}
	cmd.Flags().StringVar(&relayURL, "relay", "", "relay URL (default: saved config)")
	cmd.Flags().StringVar(&socket, "socket", "", "relay admin socket (when running on the relay host)")
	return cmd
}
