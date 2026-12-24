package prexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

const (
	tsBunCmd         = "bun"
	tsBunxCmd        = "bunx"
	tsInstallCmd     = "install"
	tsFmtCommitMsg   = "style: prettier fmt"
	tsTargetFrontend = "frontend"
	tsTargetBackend  = "backend"
	tsVueTscTool     = "vue-tsc"
	tsTscTool        = "tsc"
	tsNgcTool        = "ngc"
	tsNoEmitFlag     = "--noEmit"
	tsFrozenLockFlag = "--frozen-lockfile"
)

// TypeScriptStepOptions configures TypeScript formatting, linting, and test subcommands.
type TypeScriptStepOptions struct {
	RepoPath     string
	Dir          string
	Target       string
	Tool         string
	TSConfigs    []string
	SourceBranch string
	RemoteURL    string
	Stdout       io.Writer
	Stderr       io.Writer
	Exec         ExecFunc
	Push         PushFunc
}

// RunFmtTypeScript installs dependencies, runs prettier, and pushes formatting changes when configured.
func RunFmtTypeScript(ctx context.Context, opts TypeScriptStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := execFn(ctx, repoPath, nil, stdout, stderr, tsBunCmd, tsInstallCmd); err != nil {
		return err
	}
	if err := execFn(ctx, repoPath, nil, stdout, stderr, tsBunxCmd, "prettier", "--write", "."); err != nil {
		return err
	}
	return pushFormattingIfConfigured(repoPath, tsFmtCommitMsg, opts.SourceBranch, opts.RemoteURL, stdout, opts.Push)
}

// RunLintTypeScript installs dependencies and runs the resolved TypeScript checker inside Dir.
// When TSConfigs is non-empty, each trimmed entry runs sequentially with -p and failures are joined.
func RunLintTypeScript(ctx context.Context, opts TypeScriptStepOptions) error {
	tool, err := resolveTypeScriptLintTool(opts.Target, opts.Tool)
	if err != nil {
		return err
	}
	workDir := filepath.Join(resolveRepoPath(opts.RepoPath), firstNonEmpty(opts.Dir, "."))
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := execFn(ctx, workDir, nil, stdout, stderr, tsBunCmd, tsInstallCmd); err != nil {
		return err
	}
	configs := normalizeTSConfigs(opts.TSConfigs)
	if len(configs) == 0 {
		return execFn(ctx, workDir, nil, stdout, stderr, tsBunxCmd, tool, tsNoEmitFlag)
	}
	var errs []error
	for _, cfg := range configs {
		if err := execFn(ctx, workDir, nil, stdout, stderr, tsBunxCmd, tool, "-p", cfg, tsNoEmitFlag); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", cfg, err))
		}
	}
	return errors.Join(errs...)
}

func normalizeTSConfigs(configs []string) []string {
	var out []string
	for _, cfg := range configs {
		if trimmed := strings.TrimSpace(cfg); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// RunTestTypeScript installs frozen dependencies and runs workspace tests.
func RunTestTypeScript(ctx context.Context, opts TypeScriptStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := execFn(ctx, repoPath, nil, stdout, stderr, tsBunCmd, tsInstallCmd, tsFrozenLockFlag); err != nil {
		return err
	}
	return execFn(ctx, repoPath, nil, stdout, stderr, tsBunCmd, "run", "--filter", "*", "test")
}

func resolveTypeScriptLintTool(target, tool string) (string, error) {
	if normalized := strings.ToLower(strings.TrimSpace(tool)); normalized != "" {
		switch normalized {
		case tsVueTscTool, tsTscTool, tsNgcTool:
			return normalized, nil
		default:
			return "", fmt.Errorf("unsupported tool %q: expected vue-tsc, tsc, or ngc", tool)
		}
	}
	switch strings.ToLower(strings.TrimSpace(target)) {
	case tsTargetFrontend:
		return tsVueTscTool, nil
	case tsTargetBackend:
		return tsTscTool, nil
	default:
		return "", fmt.Errorf("unsupported target %q: expected frontend or backend", target)
	}
}
