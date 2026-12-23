package prexec

import (
	"bytes"
	"context"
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

	t.Run("wraps non-zero exit error with command context", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := execFn(context.Background(), t.TempDir(), nil, &stdout, &stderr, "sh", "-c", "exit 7")
		assertErrContains(t, err, "sh -c exit 7")
	})
}
