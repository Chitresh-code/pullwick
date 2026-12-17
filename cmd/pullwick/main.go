// Command pullwick provides private git hosting from the machines you own, over Cloudflare Tunnel on your domain.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/Chitresh-code/pullwick/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:]); err != nil {
		if !errors.Is(err, cli.ErrUsage) {
			fmt.Fprintln(os.Stderr, "pullwick:", err)
		}
		os.Exit(1)
	}
}
