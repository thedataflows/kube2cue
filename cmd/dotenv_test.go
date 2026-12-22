package cmd_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/thedataflows/kube2cue/cmd"
)

func TestRun_MalformedDotenvReportsOnceToCallerStderr(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeTree(t, dir, map[string]string{".env": "K2C_TEST_DOTENV_BAD=\"secret-value\n"})
	var stdout, stderr bytes.Buffer
	if err := cmd.Run("1.2.3", []string{"version"}, strings.NewReader(""), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(stderr.String(), "load .env:"); got != 1 {
		t.Errorf("diagnostic count = %d in %q, want 1", got, stderr.String())
	}
	if strings.Contains(stderr.String()+stdout.String(), "secret-value") {
		t.Errorf("output exposes a value: %q %q", stdout.String(), stderr.String())
	}
}
