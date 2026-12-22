package cmd

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/thedataflows/kube2cue/internal/input"
	"github.com/thedataflows/kube2cue/internal/output"
	"github.com/thedataflows/kube2cue/pkg/convert"
)

// GenerateCmd converts Kubernetes resources to a CUE package or a Timoni module.
type GenerateCmd struct {
	Timoni                 bool     `help:"Write a Timoni module. Cannot be used with --layout=single."`
	OutputEmptyValues      bool     `help:"Include empty strings, nulls, empty lists and empty maps in editable defaults."`
	Layout                 string   `enum:"single,structured,per-object" default:"per-object" help:"Output layout: ${enum}. All layouts except single require a new output directory."`
	Output                 string   `short:"o" placeholder:"PATH" help:"Output file or directory. A trailing / creates a new directory. With --layout=single, omit --output for stdout."`
	HelmValues             []string `short:"v" placeholder:"VALUES" sep:"none" group:"helm" help:"Helm values file. Repeat to apply in order."`
	HelmName               string   `default:"release" group:"helm" help:"Helm release name."`
	HelmNamespace          string   `default:"default" group:"helm" help:"Helm release namespace."`
	KustomizeAllowExternal bool     `group:"kustomize" help:"Let a Kustomization read local files outside its directory. This relaxes the local path restriction. Remote inputs stay rejected."`
	Paths                  []string `arg:"" optional:"" help:"Input files or directories. Use - or no path for stdin."`
}

// Run reads the inputs, converts them and publishes the result.
// Without paths it reads stdin only from a pipe or a file. A terminal or an
// empty stream gets the command help on stderr, so stdout carries only CUE.
func (c *GenerateCmd) Run(kctx *kong.Context, stdin io.Reader) error {
	single := c.Layout == "single"
	if c.Timoni && single {
		return errors.New("--layout=single cannot be used with --timoni")
	}
	if !single && (c.Output == "-" || strings.HasSuffix(c.Output, ".cue")) {
		return errors.New("--output must be a directory; append / for a directory ending in .cue")
	}
	if len(c.Paths) == 0 {
		var ok bool
		if stdin, ok = pendingInput(stdin); !ok {
			kctx.Stdout = kctx.Stderr
			return kctx.PrintUsage(false)
		}
	}
	if !single && c.Output == "" {
		return errors.New("structured and per-object layouts require --output DIR")
	}
	sources, err := input.Load(c.Paths, stdin, input.Options{
		Values:             c.HelmValues,
		Name:               c.HelmName,
		Namespace:          c.HelmNamespace,
		AllowExternalFiles: c.KustomizeAllowExternal,
	})
	if err != nil {
		return err
	}
	opts := convert.Options{Timoni: c.Timoni, Layout: c.Layout, OutputEmptyValues: c.OutputEmptyValues}
	files, err := opts.Generate(sources)
	if err != nil {
		return err
	}
	return output.Write(c.Output, files, kctx.Stdout)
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
