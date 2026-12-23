package prexec

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestResolveExecDefaultAndRunCommand(t *testing.T) {
	execFn := resolveExec(nil)
	t.Run("runs command with extra env and captures stdout", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := execFn(context.Background(), t.TempDir(), []string{"PREXEC_TEST_ENV=ok"}, &stdout, &stderr, "sh", "-c", `printf %s "$PREXEC_TEST_ENV"`)
		if err != nil {
			t.Fatalf("runCommand() error = %v", err)
		}
		if stdout.String() != "ok" {
			t.Errorf("stdout = %q, want %q", stdout.String(), "ok")
		}
	})

	t.Run("wraps non-zero exit error without exposing raw arguments", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		const secretArg = "synthetic-secret-token-value"
		err := execFn(context.Background(), t.TempDir(), nil, &stdout, &stderr, "sh", "-c", "exit 7", "placeholder", "--token="+secretArg)
		assertErrContains(t, err, "sh")
		assertErrContains(t, err, "exit status 7")
		if strings.Contains(err.Error(), secretArg) {
			t.Errorf("error = %q, must not leak raw argument %q", err.Error(), secretArg)
		}
	})
}
