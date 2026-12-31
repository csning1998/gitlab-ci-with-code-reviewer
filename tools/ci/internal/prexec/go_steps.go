package prexec

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

const (
	defaultGoDir          = "tools/ci"
	defaultGoFmtPath      = "./tools"
	defaultGolangciConfig = "../../.gitlab/golangci.yml"
	allPackagesPattern    = "./..."
	gotestsumBinName      = "gotestsum"
	gotestsumModule       = "gotest.tools/gotestsum@v1.13.0"
)

// PushFunc commits and pushes formatting edits produced by a fmt subcommand.
type PushFunc func(repoPath, message, branch, remoteURL, username, password string) error

// LookPathFunc resolves an executable name on PATH.
type LookPathFunc func(file string) (string, error)

// GoStepOptions configures Go toolchain subcommands.
type GoStepOptions struct {
	RepoPath       string
	GoDir          string
	FmtPath        string
	GolangciConfig string
	SourceBranch   string
	RemoteURL      string
	Stdout         io.Writer
	Stderr         io.Writer
	Exec           ExecFunc
	Push           PushFunc
	LookPath       LookPathFunc
}

// RunFmtGo formats Go sources under FmtPath and pushes changes when GitLab push settings are present.
func RunFmtGo(ctx context.Context, opts GoStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	fmtPath := firstNonEmpty(opts.FmtPath, defaultGoFmtPath)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := resolveExec(opts.Exec)(ctx, repoPath, nil, stdout, stderr, "gofmt", "-w", fmtPath); err != nil {
		return err
	}
	return pushFormattingIfConfigured(repoPath, "style: gofmt", opts.SourceBranch, opts.RemoteURL, stdout, opts.Push)
}

// RunBuildGo prepares private module access and runs go build ./... inside GoDir.
func RunBuildGo(ctx context.Context, opts GoStepOptions) error {
	workDir, extraEnv, err := prepareGoCommand(ctx, opts)
	if err != nil {
		return err
	}
	return resolveExec(opts.Exec)(ctx, workDir, extraEnv, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr), "go", "build", allPackagesPattern)
}

// RunLintGo prepares private module access and runs golangci-lint with GolangciConfig inside GoDir.
func RunLintGo(ctx context.Context, opts GoStepOptions) error {
	workDir, extraEnv, err := prepareGoCommand(ctx, opts)
	if err != nil {
		return err
	}
	cfgPath := firstNonEmpty(opts.GolangciConfig, defaultGolangciConfig)
	return resolveExec(opts.Exec)(ctx, workDir, extraEnv, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		"golangci-lint", "run", "-c", cfgPath, allPackagesPattern)
}

// RunTestGo prepares private module access, ensures gotestsum exists, and runs coverage tests inside GoDir.
func RunTestGo(ctx context.Context, opts GoStepOptions) error {
	workDir, extraEnv, err := prepareGoCommand(ctx, opts)
	if err != nil {
		return err
	}
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	gotestsumCmd, found := resolveGotestsumCommand(resolveLookPath(opts.LookPath))
	if !found {
		if err := execFn(ctx, workDir, extraEnv, stdout, stderr, "go", "install", gotestsumModule); err != nil {
			return err
		}
		gotestsumCmd = resolveInstalledGotestsumPath()
	}
	return execFn(ctx, workDir, extraEnv, stdout, stderr,
		gotestsumCmd, "--junitfile", "report.xml", "--", "-coverprofile=coverage.out", allPackagesPattern)
}

func resolveInstalledGotestsumPath() string {
	if gopath := strings.TrimSpace(os.Getenv("GOPATH")); gopath != "" {
		return filepath.Join(gopath, "bin", gotestsumBinName)
	}
	return gotestsumBinName
}

func resolveGotestsumCommand(lookPath LookPathFunc) (string, bool) {
	if _, err := lookPath(gotestsumBinName); err == nil {
		return gotestsumBinName, true
	}
	gopath := strings.TrimSpace(os.Getenv("GOPATH"))
	if gopath == "" {
		return gotestsumBinName, false
	}
	candidate := filepath.Join(gopath, "bin", gotestsumBinName)
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
		return candidate, true
	}
	return gotestsumBinName, false
}

func prepareGoCommand(ctx context.Context, opts GoStepOptions) (string, []string, error) {
	repoPath := resolveRepoPath(opts.RepoPath)
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if _, err := resolveLookPath(opts.LookPath)("git"); err != nil {
		if installErr := execFn(ctx, repoPath, nil, stdout, stderr, "apk", "add", "--no-cache", "git"); installErr != nil {
			return "", nil, installErr
		}
	}
	token := strings.TrimSpace(os.Getenv(config.JobTokenEnvName))
	host := strings.TrimSpace(os.Getenv("CI_SERVER_HOST"))
	if token != "" && host != "" {
		rewritten := fmt.Sprintf("url.https://%s:%s@%s/.insteadOf", fmtpush.JobTokenUsername, token, host)
		if err := execFn(ctx, repoPath, nil, stdout, stderr, "git", "config", "--global", rewritten, "https://"+host+"/"); err != nil {
			return "", nil, err
		}
	}
	goDir := firstNonEmpty(opts.GoDir, defaultGoDir)
	return filepath.Join(repoPath, goDir), resolveGoPrivateEnv(host), nil
}

func resolveGoPrivateEnv(host string) []string {
	if strings.TrimSpace(os.Getenv("GOPRIVATE")) != "" {
		return nil
	}
	rootNamespace := strings.TrimSpace(os.Getenv("CI_PROJECT_ROOT_NAMESPACE"))
	if host == "" || rootNamespace == "" {
		return nil
	}
	return []string{fmt.Sprintf("GOPRIVATE=%s/%s/*", host, rootNamespace)}
}

func resolveLookPath(fn LookPathFunc) LookPathFunc {
	if fn != nil {
		return fn
	}
	return exec.LookPath
}

func resolveRemoteURL(explicit string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	host := strings.TrimSpace(os.Getenv("CI_SERVER_HOST"))
	projectPath := strings.TrimSpace(os.Getenv("CI_PROJECT_PATH"))
	if host == "" || projectPath == "" {
		return ""
	}
	return fmt.Sprintf("https://%s/%s.git", host, projectPath)
}

func pushFormattingIfConfigured(repoPath, message, sourceBranch, remoteURL string, stdout io.Writer, pushFn PushFunc) error {
	branch := firstNonEmpty(sourceBranch, os.Getenv("CI_MERGE_REQUEST_SOURCE_BRANCH_NAME"))
	remote := resolveRemoteURL(remoteURL)
	token := strings.TrimSpace(os.Getenv(config.JobTokenEnvName))
	if branch == "" || remote == "" || token == "" {
		return nil
	}
	if pushFn != nil {
		if err := pushFn(repoPath, message, branch, remote, fmtpush.JobTokenUsername, token); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "Pushed formatting commit %q to %s.\n", message, branch)
		return nil
	}
	changed, err := fmtpush.DetectWorktreeModifications(repoPath)
	if err != nil || !changed {
		return err
	}
	if err := fmtpush.CommitAndPush(repoPath, message, branch, remote, fmtpush.JobTokenUsername, token); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Pushed formatting commit %q to %s.\n", message, branch)
	return nil
}
