package cmd

import (
	"fmt"

	"github.com/alecthomas/kong"
)

// VersionCmd shows version information
type VersionCmd struct{}

// Run prints the application name and version.
func (v *VersionCmd) Run(kctx *kong.Context, version string) error {
	_, err := fmt.Fprintf(kctx.Stdout, "%s %s\n", appName, version)
	return err
}
