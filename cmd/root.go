// Package cmd wires the kube2cue command-line interface.
package cmd

import (
	"errors"
	"fmt"
	"io"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog/log"

	"github.com/thedataflows/kube2cue/internal/setup"
)

const (
	appName      = "kube2cue"
	appDesc      = "kube2cue generates editable CUE and Timoni modules from rendered Kubernetes resources"
	appEnvPrefix = "K2C"
)

// RootFlags holds global CLI flags.
type RootFlags struct {
	LogLevel      string `help:"Log level (trace,debug,info,warn,error)" enum:"trace,debug,info,warn,error" default:"info" env:"LOG_LEVEL"`
	LogFormat     string `help:"Log format (console,json)" enum:"console,json" default:"console" env:"LOG_FORMAT"`
	PProf         bool   `help:"Enable pprof profiling server" default:"false"`
	PProfListenOn string `help:"Listen address for pprof profiling server" default:"127.0.0.1:6060"`
	NoColor       bool   `help:"Disable colored output" default:"false" env:"NO_COLOR"`
}

// CLI is the root command structure for kube2cue.
type CLI struct {
	RootFlags `kong:"embed"`

	Generate GenerateCmd `cmd:"" default:"withargs" aliases:"convert" help:"Generate CUE from Kubernetes resources (default command)"`
	Version  VersionCmd  `cmd:"" help:"Show version information"`

	helped bool // set by kong.Exit after help output
}

// AfterApply configures logging and pprof after Kong applies the flags.
func (cli *CLI) AfterApply(kctx *kong.Context) error {
	if cli.helped || kctx.Command() == "version" {
		return nil
	}
	if err := setup.Logger(kctx.Stderr, cli.LogLevel, cli.LogFormat, cli.NoColor); err != nil {
		return err
	}
	if cli.PProf {
		setup.PProf(cli.PProfListenOn)
	}
	return nil
}

// Run executes the CLI with the given version. Generated CUE goes to stdout;
// help, diagnostics and logs never do.
func Run(version string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if err := setup.Dotenv(); err != nil {
		fmt.Fprintln(stderr, err)
	}

	var cli CLI
	parser, err := kong.New(
		&cli,
		kong.Name(appName),
		kong.Description(appDesc),
		kong.DefaultEnvars(appEnvPrefix),
		kong.Groups{"helm": "Helm:", "kustomize": "Kustomize:"},
		kong.Writers(stdout, stderr),
		kong.BindTo(stdin, (*io.Reader)(nil)),
		// Help calls Exit(0). Return from Run instead; main then exits 0.
		kong.Exit(func(int) { cli.helped = true }),
	)
	if err != nil {
		return fmt.Errorf("create CLI parser: %w", err)
	}

	kctx, err := parser.Parse(args)
	if cli.helped {
		return nil
	}
	if err != nil {
		// Usage goes to stderr so stdout carries only generated CUE.
		parser.Errorf("%s", err)
		if perr, ok := errors.AsType[*kong.ParseError](err); ok {
			perr.Context.Stdout = stderr
			_ = perr.Context.PrintUsage(true)
		}
		return err
	}

	if kctx.Command() == "version" {
		return kctx.Run(version)
	}
	log.Debug().Str("app", kctx.Model.Name).Str("version", version).Msg("Starting application")
	if err := kctx.Run(version); err != nil {
		parser.Errorf("%s", err)
		return err
	}
	return nil
}
