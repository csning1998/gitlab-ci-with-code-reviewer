package prexec

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const defaultCommitlintConfigPath = "/etc/commitlint/commitlint.config.cjs"

// CoreStepOptions configures core quality and security subcommands.
type CoreStepOptions struct {
	RepoPath         string
	BaseSHA          string
	HeadSHA          string
	CommitlintConfig string
	Stdout           io.Writer
	Stderr           io.Writer
	Exec             ExecFunc
}

// RunLintCommit validates commit messages across the configured SHA range with commitlint.
func RunLintCommit(ctx context.Context, opts CoreStepOptions) error {
	baseSHA, headSHA, err := resolveSHARange(opts.BaseSHA, opts.HeadSHA)
	if err != nil {
		return err
	}
	repoPath := resolveRepoPath(opts.RepoPath)
	cfgPath := resolveCommitlintConfig(repoPath, opts.CommitlintConfig)
	return resolveExec(opts.Exec)(ctx, repoPath, nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		"commitlint", "--config", cfgPath, "--from", baseSHA, "--to", headSHA)
}

// RunLintMarkdown executes mdl against RepoPath.
func RunLintMarkdown(ctx context.Context, opts CoreStepOptions) error {
	return resolveExec(opts.Exec)(ctx, resolveRepoPath(opts.RepoPath), nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		"mdl", ".")
}

// RunLintYAML executes yamllint against RepoPath.
func RunLintYAML(ctx context.Context, opts CoreStepOptions) error {
	return resolveExec(opts.Exec)(ctx, resolveRepoPath(opts.RepoPath), nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		"yamllint", ".")
}

// RunSecurityGitleaks scans the configured SHA range with gitleaks.
func RunSecurityGitleaks(ctx context.Context, opts CoreStepOptions) error {
	baseSHA, headSHA, err := resolveSHARange(opts.BaseSHA, opts.HeadSHA)
	if err != nil {
		return err
	}
	logOpts := "--log-opts=" + baseSHA + ".." + headSHA
	return resolveExec(opts.Exec)(ctx, resolveRepoPath(opts.RepoPath), nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		"gitleaks", "detect", logOpts, "--redact", "-v")
}

func resolveSHARange(baseSHA, headSHA string) (string, string, error) {
	resolvedBase := firstNonEmpty(baseSHA, os.Getenv("CI_MERGE_REQUEST_DIFF_BASE_SHA"))
	if resolvedBase == "" {
		return "", "", errors.New("base-sha is required")
	}
	resolvedHead := firstNonEmpty(headSHA, os.Getenv("CI_COMMIT_SHA"))
	if resolvedHead == "" {
		return "", "", errors.New("head-sha is required")
	}
	return resolvedBase, resolvedHead, nil
}

func resolveCommitlintConfig(repoPath, explicit string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	if _, err := os.Stat(defaultCommitlintConfigPath); err == nil {
		return defaultCommitlintConfigPath
	}
	return filepath.Join(repoPath, "tools", "ci", "commitlint.config.cjs")
}
