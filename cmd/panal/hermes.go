package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/protocol"
)

// cmdHermes connects, disconnects or reports Hermes Agent's hooks (in its
// own config.yaml).
func cmdHermes(ctx context.Context, c *client.Client, args []string) error {
	method := map[string]string{"connect": protocol.MethodHermesConnect, "disconnect": protocol.MethodHermesDisconnect,
		"status": protocol.MethodHermesStatus}
	if len(args) != 1 || method[args[0]] == "" {
		return errors.New("usage: panal hermes connect|disconnect|status")
	}
	st, err := c.Hermes(ctx, method[args[0]])
	if err != nil {
		return err
	}
	switch {
	case st.Current:
		fmt.Printf("Hermes is connected to panal (%s).\n", st.ConfigPath)
		if args[0] == "connect" {
			fmt.Println("Hermes asks to approve each hook the first time it runs them.")
		}
	case st.Connected:
		fmt.Printf("Hermes has panal's hooks, out of date (%s): run panal hermes connect.\n", st.ConfigPath)
	default:
		fmt.Printf("Hermes is not connected to panal (%s).\n", st.ConfigPath)
	}
	return nil
}
