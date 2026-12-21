package cmd

import (
	"bufio"
	"errors"
	"io"
	"os"

	"github.com/alecthomas/kong"

	"github.com/thedataflows/kube2cue/internal/input"
	"github.com/thedataflows/kube2cue/internal/output"
	"github.com/thedataflows/kube2cue/pkg/convert"
)

// GenerateCmd converts Kubernetes resources to a CUE package or a Timoni module.
type GenerateCmd struct {
	Timoni                      bool     `help:"Write a Timoni module directory. Requires --output."`
	Output                      string   `short:"o" placeholder:"PATH" help:"Output file or directory. A trailing / creates a new directory. Default: stdout."`
	Values                      []string `short:"f" placeholder:"VALUES" sep:"none" group:"helm" help:"Helm values file. Repeat to apply in order."`
	Name                        string   `default:"release" group:"helm" help:"Helm release name."`
	Namespace                   string   `default:"default" group:"helm" help:"Helm release namespace."`
	KustomizeAllowExternalFiles bool     `group:"kustomize" help:"Let a Kustomization read local files outside its directory. This relaxes the local path restriction. Remote inputs stay rejected."`
	Paths                       []string `arg:"" optional:"" help:"Input files or directories. Use - or no path for stdin."`
}

// Validate rejects flag combinations before any input is read.
func (c *GenerateCmd) Validate() error {
	if c.Timoni && c.Output == "" {
		return errors.New("--timoni requires --output DIR")
	}
	return nil
}

// Run reads the inputs, converts them and publishes the result.
// Without paths it reads stdin only from a pipe or a file. A terminal or an
// empty stream gets the command help on stderr, so stdout carries only CUE.
func (c *GenerateCmd) Run(kctx *kong.Context, stdin io.Reader) error {
	if len(c.Paths) == 0 {
		var ok bool
		if stdin, ok = pendingInput(stdin); !ok {
			kctx.Stdout = kctx.Stderr
			return kctx.PrintUsage(false)
		}
	}
	sources, err := input.Load(c.Paths, stdin, input.Options{
		Values:             c.Values,
		Name:               c.Name,
		Namespace:          c.Namespace,
		AllowExternalFiles: c.KustomizeAllowExternalFiles,
	})
	if err != nil {
		return err
	}
	files, err := convert.Generate(sources, c.Timoni)
	if err != nil {
		return err
	}
	return output.Write(c.Output, c.Timoni, files, kctx.Stdout)
}

// pendingInput reports whether stdin has data. It does not read a terminal or
// other character device. For a stream it peeks one byte and returns a reader
// that still holds that byte.
func pendingInput(stdin io.Reader) (io.Reader, bool) {
	if f, ok := stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return stdin, false
		}
	}
	r := bufio.NewReader(stdin)
	_, err := r.Peek(1)
	return r, !errors.Is(err, io.EOF)
}
