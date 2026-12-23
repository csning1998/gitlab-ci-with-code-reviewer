package prexec

import (
	"context"
	"io"
	"path/filepath"
	"strings"
)

const (
	rustCargoCmd          = "cargo"
	rustRustupCmd         = "rustup"
	rustComponentCmd      = "component"
	rustAddCmd            = "add"
	rustAllTargetsFlag    = "--all-targets"
	rustDefaultClippyArgs = "-- -D warnings"
	rustFmtCommitMsg      = "style: cargo fmt"
)

// RustStepOptions configures Rust formatting, linting, build, and test subcommands.
type RustStepOptions struct {
	RepoPath     string
	Dir          string
	ClippyArgs   string
	SourceBranch string
	RemoteURL    string
	Stdout       io.Writer
	Stderr       io.Writer
	Exec         ExecFunc
	Push         PushFunc
}

// RunFmtRust installs rustfmt, formats Cargo workspace sources inside Dir, and pushes changes.
func RunFmtRust(ctx context.Context, opts RustStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	workDir := filepath.Join(repoPath, firstNonEmpty(opts.Dir, "."))
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := execFn(ctx, repoPath, nil, stdout, stderr, rustRustupCmd, rustComponentCmd, rustAddCmd, "rustfmt"); err != nil {
		return err
	}
	if err := execFn(ctx, workDir, nil, stdout, stderr, rustCargoCmd, "fmt", "--all"); err != nil {
		return err
	}
	return pushFormattingIfConfigured(repoPath, rustFmtCommitMsg, opts.SourceBranch, opts.RemoteURL, stdout, opts.Push)
}

// RunLintRust installs clippy and lints all targets inside Dir with ClippyArgs.
func RunLintRust(ctx context.Context, opts RustStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	workDir := filepath.Join(repoPath, firstNonEmpty(opts.Dir, "."))
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := execFn(ctx, repoPath, nil, stdout, stderr, rustRustupCmd, rustComponentCmd, rustAddCmd, "clippy"); err != nil {
		return err
	}
	clippyArgs := firstNonEmpty(opts.ClippyArgs, rustDefaultClippyArgs)
	args := append([]string{"clippy", rustAllTargetsFlag}, strings.Fields(clippyArgs)...)
	return execFn(ctx, workDir, nil, stdout, stderr, rustCargoCmd, args...)
}

// RunBuildRust builds all Cargo targets inside Dir.
func RunBuildRust(ctx context.Context, opts RustStepOptions) error {
	workDir := filepath.Join(resolveRepoPath(opts.RepoPath), firstNonEmpty(opts.Dir, "."))
	return resolveExec(opts.Exec)(ctx, workDir, nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr), rustCargoCmd, "build", rustAllTargetsFlag)
}

// RunTestRust runs cargo test inside Dir.
func RunTestRust(ctx context.Context, opts RustStepOptions) error {
	workDir := filepath.Join(resolveRepoPath(opts.RepoPath), firstNonEmpty(opts.Dir, "."))
	return resolveExec(opts.Exec)(ctx, workDir, nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr), rustCargoCmd, "test")
}
