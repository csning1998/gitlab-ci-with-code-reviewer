// Package prexec implements deterministic pipeline subcommands for pr-exec.
package prexec

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// ExecFunc executes an external command in dir with optional extra environment entries.
type ExecFunc func(ctx context.Context, dir string, extraEnv []string, stdout, stderr io.Writer, name string, args ...string) error

func resolveExec(fn ExecFunc) ExecFunc {
	if fn != nil {
		return fn
	}
	return runCommand
}

func resolveWriter(w io.Writer) io.Writer {
	if w != nil {
		return w
	}
	return io.Discard
}

func resolveRepoPath(path string) string {
	if strings.TrimSpace(path) == "" {
		return "."
	}
	return path
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func runCommand(ctx context.Context, dir string, extraEnv []string, stdout, stderr io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}
