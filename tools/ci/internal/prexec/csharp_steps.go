package prexec

import (
	"context"
	"io"
	"path/filepath"
)

const (
	csharpDotnetCmd        = "dotnet"
	csharpFormatCmd        = "format"
	csharpConfigFlag       = "--configuration"
	csharpDefaultConfig    = "Release"
	csharpFmtCommitMessage = "style: dotnet format"
)

// CSharpStepOptions configures C# formatting, linting, build, and test subcommands.
type CSharpStepOptions struct {
	RepoPath      string
	Dir           string
	Configuration string
	SourceBranch  string
	RemoteURL     string
	Stdout        io.Writer
	Stderr        io.Writer
	Exec          ExecFunc
	Push          PushFunc
}

// RunFmtCSharp runs dotnet format inside Dir and pushes formatting changes when configured.
func RunFmtCSharp(ctx context.Context, opts CSharpStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	workDir := filepath.Join(repoPath, firstNonEmpty(opts.Dir, "."))
	stdout := resolveWriter(opts.Stdout)
	if err := resolveExec(opts.Exec)(ctx, workDir, nil, stdout, resolveWriter(opts.Stderr), csharpDotnetCmd, csharpFormatCmd); err != nil {
		return err
	}
	return pushFormattingIfConfigured(repoPath, csharpFmtCommitMessage, opts.SourceBranch, opts.RemoteURL, stdout, opts.Push)
}

// RunLintCSharp verifies formatting with dotnet format inside Dir.
func RunLintCSharp(ctx context.Context, opts CSharpStepOptions) error {
	workDir := filepath.Join(resolveRepoPath(opts.RepoPath), firstNonEmpty(opts.Dir, "."))
	return resolveExec(opts.Exec)(ctx, workDir, nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		csharpDotnetCmd, csharpFormatCmd, "--verify-no-changes", "--severity", "warn")
}

// RunBuildCSharp builds the .NET solution or project inside Dir.
func RunBuildCSharp(ctx context.Context, opts CSharpStepOptions) error {
	return runCSharpConfigCommand(ctx, opts, "build")
}

// RunTestCSharp runs dotnet test inside Dir.
func RunTestCSharp(ctx context.Context, opts CSharpStepOptions) error {
	return runCSharpConfigCommand(ctx, opts, "test")
}

func runCSharpConfigCommand(ctx context.Context, opts CSharpStepOptions, subcmd string) error {
	workDir := filepath.Join(resolveRepoPath(opts.RepoPath), firstNonEmpty(opts.Dir, "."))
	cfg := firstNonEmpty(opts.Configuration, csharpDefaultConfig)
	return resolveExec(opts.Exec)(ctx, workDir, nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		csharpDotnetCmd, subcmd, csharpConfigFlag, cfg)
}
