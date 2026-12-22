package setup_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thedataflows/kube2cue/internal/setup"
)

func unset(t *testing.T, name string) {
	t.Helper()
	old, ok := os.LookupEnv(name)
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(name, old)
		} else {
			_ = os.Unsetenv(name)
		}
	})
}

func writeDotenv(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDotenvLoadsEachFileIndependently(t *testing.T) {
	for _, tc := range []struct{ file, key string }{
		{".env", "K2C_TEST_DOTENV_ENV"},
		{".local.env", "K2C_TEST_DOTENV_LOCAL"},
		{".dev.env", "K2C_TEST_DOTENV_DEV"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			unset(t, tc.key)
			writeDotenv(t, dir, tc.file, tc.key+"=loaded\n")
			if err := setup.Dotenv(); err != nil {
				t.Fatal(err)
			}
			if got := os.Getenv(tc.key); got != "loaded" {
				t.Fatalf("%s = %q, want loaded", tc.key, got)
			}
		})
	}
}

func TestDotenvPreservesPrecedence(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	unset(t, "K2C_TEST_DOTENV_ORDER")
	unset(t, "K2C_TEST_DOTENV_LATER")
	t.Setenv("K2C_TEST_DOTENV_PROCESS", "process")
	writeDotenv(t, dir, ".env", "K2C_TEST_DOTENV_ORDER=env\nK2C_TEST_DOTENV_PROCESS=file\n")
	writeDotenv(t, dir, ".local.env", "K2C_TEST_DOTENV_ORDER=local\nK2C_TEST_DOTENV_LATER=local\n")
	writeDotenv(t, dir, ".dev.env", "K2C_TEST_DOTENV_ORDER=dev\nK2C_TEST_DOTENV_LATER=dev\n")
	if err := setup.Dotenv(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("K2C_TEST_DOTENV_PROCESS"); got != "process" {
		t.Fatalf("process variable = %q, want process", got)
	}
	if got := os.Getenv("K2C_TEST_DOTENV_ORDER"); got != "env" {
		t.Fatalf("file order = %q, want env", got)
	}
	if got := os.Getenv("K2C_TEST_DOTENV_LATER"); got != "local" {
		t.Fatalf("later files = %q, want local", got)
	}
}

func TestDotenvReportsMalformedFileWithoutValues(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	unset(t, "K2C_TEST_DOTENV_GOOD")
	writeDotenv(t, dir, ".env", "K2C_TEST_DOTENV_BAD=\"secret-value\n")
	writeDotenv(t, dir, ".local.env", "K2C_TEST_DOTENV_GOOD=loaded\n")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	loadErr := setup.Dotenv()
	os.Stderr = old
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	stderr, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if loadErr == nil {
		t.Fatal("want error for a malformed file")
	}
	if len(stderr) != 0 {
		t.Errorf("Dotenv printed the error it returns: %q", stderr)
	}
	if !strings.Contains(loadErr.Error(), ".env") {
		t.Errorf("diagnostic lacks the file name: %q", loadErr)
	}
	if strings.Contains(loadErr.Error(), "secret-value") {
		t.Errorf("diagnostic exposes a value: %q", loadErr)
	}
	if got := os.Getenv("K2C_TEST_DOTENV_GOOD"); got != "loaded" {
		t.Fatalf("later file = %q, want loaded", got)
	}
}
