package cmd

import (
	"errors"
	"io"

	"github.com/alecthomas/kong"

	"github.com/thedataflows/kube2cue/internal/input"
	"github.com/thedataflows/kube2cue/internal/output"
	"github.com/thedataflows/kube2cue/pkg/convert"
)

// ConvertCmd converts Kubernetes resources to a CUE package or a Timoni module.
type ConvertCmd struct {
	Timoni    bool     `help:"Write a Timoni module directory. Requires --output."`
	Output    string   `short:"o" placeholder:"PATH" help:"Output file or directory. A trailing / creates a new directory. Default: stdout."`
	Values    []string `short:"f" placeholder:"VALUES" sep:"none" help:"Helm values file. Repeat to apply in order."`
	Name      string   `default:"release" help:"Helm release name."`
	Namespace string   `default:"default" help:"Helm release namespace."`
	Paths     []string `arg:"" optional:"" help:"Input files or directories. Use - or no path for stdin."`
}

// Validate rejects flag combinations before any input is read.
func (c *ConvertCmd) Validate() error {
	if c.Timoni && c.Output == "" {
		return errors.New("--timoni requires --output DIR")
	}
	return nil
}

// Run reads the inputs, converts them and publishes the result.
func (c *ConvertCmd) Run(kctx *kong.Context, stdin io.Reader) error {
	sources, err := input.Load(c.Paths, stdin, input.Helm{Values: c.Values, Name: c.Name, Namespace: c.Namespace})
	if err != nil {
		return err
	}
	files, err := convert.Generate(sources, c.Timoni)
	if err != nil {
		return err
	}
	return output.Write(c.Output, c.Timoni, files, kctx.Stdout)
}
