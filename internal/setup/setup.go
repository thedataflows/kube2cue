// Package setup prepares the process before a command runs: environment
// files, the global logger and the pprof server.
package setup

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	_ "net/http/pprof" // registers /debug/pprof handlers
	"runtime"
	"time"

	"github.com/joho/godotenv"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Dotenv loads .env, .local.env and .dev.env when they exist.
// Variables already set in the environment win.
func Dotenv() error {
	var errs []error
	for _, name := range []string{".env", ".local.env", ".dev.env"} {
		err := godotenv.Load(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("load %s: invalid or unreadable environment file", name))
		}
	}
	return errors.Join(errs...)
}

// Logger sets the global log level and writes logs to w
// as console text or JSON.
func Logger(w io.Writer, level, format string, noColor bool) error {
	lvl, err := zerolog.ParseLevel(level)
	if err != nil {
		return fmt.Errorf("parse log level %q: %w", level, err)
	}
	switch format {
	case "console":
		w = zerolog.ConsoleWriter{Out: w, TimeFormat: time.RFC3339, NoColor: noColor}
	case "json":
	default:
		return fmt.Errorf("invalid log format %q", format)
	}
	zerolog.SetGlobalLevel(lvl)
	log.Logger = log.Logger.Level(lvl).Output(w)
	return nil
}

// PProf serves the pprof handlers on addr in the background.
func PProf(addr string) {
	log.Info().Str("listen", addr).Msg("Starting pprof profiling server")
	runtime.SetBlockProfileRate(1)
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil {
			log.Error().Err(err).Str("listen", addr).Msg("pprof profiling server stopped")
		}
	}()
}
