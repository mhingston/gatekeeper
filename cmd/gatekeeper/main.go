package main

import (
	"os"

	"gatekeeper/internal/cli"
)

var version = "dev"

func run(args []string) int {
	cli.Version = version
	return cli.Run(args)
}

func main() {
	os.Exit(run(os.Args[1:]))
}
