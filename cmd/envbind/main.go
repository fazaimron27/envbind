package main

import (
	"fmt"
	"os"

	"github.com/fazaimron27/envbind/internal/cli"
)

func main() {
	deps, err := cli.DefaultDeps()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(cli.Run(os.Args[1:], deps))
}
