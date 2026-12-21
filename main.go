package main

import (
	"os"

	cmd "github.com/thedataflows/kube2cue/cmd"
)

var version = "dev"

func main() {
	if err := cmd.Run(version, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}
