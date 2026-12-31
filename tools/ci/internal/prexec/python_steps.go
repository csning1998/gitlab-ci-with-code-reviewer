package prexec

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

const (
	pythonPkgManagerPip   = "pip"
	pythonPkgManagerUV    = "uv"
	pythonInstallCmd      = "install"
	pythonDefaultTest     = "pytest"
	pythonFmtCommitMsg    = "style: ruff format and autofix"
	pythonRuffExcludeFlag = "--exclude"
	pythonCICacheExclude  = ".ci-cache"
)

var pythonTestPackages = []string{"pytest", "pytest-asyncio", "httpx", "requests", "pydantic"}

// PythonStepOptions configures Python formatting, linting, and testing subcommands.
type PythonStepOptions struct {
	RepoPath       string
	PackageManager string
	TestCmd        string
	SourceBranch   string
	RemoteURL      string
	Stdout         io.Writer
	Stderr         io.Writer
	Exec           ExecFunc
	Push           PushFunc
	LookPath       LookPathFunc
}

// RunFmtPython formats Python sources with ruff and pushes changes when configured.
func RunFmtPython(ctx context.Context, opts PythonStepOptions) error {
	pkgMgr, err := resolvePythonPackageManager(opts.PackageManager)
	if err != nil {
		return err
	}
	repoPath := resolveRepoPath(opts.RepoPath)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	execFn := resolveExec(opts.Exec)
	if err := ensurePythonRuff(ctx, repoPath, pkgMgr, stdout, stderr, execFn, resolveLookPath(opts.LookPath)); err != nil {
		return err
	}
	name, prefix := pythonRuffCommand(pkgMgr)
	if err := execFn(ctx, repoPath, nil, stdout, stderr, name, append(prefix, "format", pythonRuffExcludeFlag, pythonCICacheExclude, ".")...); err != nil {
		return err
	}
	// Preserve existing lang-python.yml behavior where ruff autofix warnings do not block formatting pushes.
	_ = execFn(ctx, repoPath, nil, stdout, stderr, name, append(prefix, "check", "--fix", pythonRuffExcludeFlag, pythonCICacheExclude, ".")...)
	return pushFormattingIfConfigured(repoPath, pythonFmtCommitMsg, opts.SourceBranch, opts.RemoteURL, stdout, opts.Push)
}

// RunLintPython checks Python sources with ruff using the configured package manager.
func RunLintPython(ctx context.Context, opts PythonStepOptions) error {
	pkgMgr, err := resolvePythonPackageManager(opts.PackageManager)
	if err != nil {
		return err
	}
	repoPath := resolveRepoPath(opts.RepoPath)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	execFn := resolveExec(opts.Exec)
	if err := ensurePythonRuff(ctx, repoPath, pkgMgr, stdout, stderr, execFn, resolveLookPath(opts.LookPath)); err != nil {
		return err
	}
	name, prefix := pythonRuffCommand(pkgMgr)
	return execFn(ctx, repoPath, nil, stdout, stderr, name, append(prefix, "check", pythonRuffExcludeFlag, pythonCICacheExclude, ".")...)
}

// RunTestPython installs project and test dependencies and runs TestCmd via sh -c.
func RunTestPython(ctx context.Context, opts PythonStepOptions) error {
	pkgMgr, err := resolvePythonPackageManager(opts.PackageManager)
	if err != nil {
		return err
	}
	repoPath := resolveRepoPath(opts.RepoPath)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	execFn := resolveExec(opts.Exec)
	if err := installPythonTestDeps(ctx, repoPath, pkgMgr, stdout, stderr, execFn, resolveLookPath(opts.LookPath)); err != nil {
		return err
	}
	testCmd := firstNonEmpty(opts.TestCmd, pythonDefaultTest)
	return execFn(ctx, repoPath, nil, stdout, stderr, "sh", "-c", testCmd)
}

func resolvePythonPackageManager(raw string) (string, error) {
	pkgMgr := firstNonEmpty(raw, pythonPkgManagerPip)
	if pkgMgr != pythonPkgManagerPip && pkgMgr != pythonPkgManagerUV {
		return "", fmt.Errorf("unsupported package manager %q: want pip or uv", pkgMgr)
	}
	return pkgMgr, nil
}

func ensurePythonRuff(ctx context.Context, repoPath, pkgMgr string, stdout, stderr io.Writer, execFn ExecFunc, lookPath LookPathFunc) error {
	if pkgMgr == pythonPkgManagerUV {
		return ensureUVInstalled(ctx, repoPath, stdout, stderr, execFn, lookPath)
	}
	return execFn(ctx, repoPath, nil, stdout, stderr, pythonPkgManagerPip, pythonInstallCmd, "ruff")
}

func ensureUVInstalled(ctx context.Context, repoPath string, stdout, stderr io.Writer, execFn ExecFunc, lookPath LookPathFunc) error {
	if _, err := lookPath(pythonPkgManagerUV); err == nil {
		return nil
	}
	return execFn(ctx, repoPath, nil, stdout, stderr, pythonPkgManagerPip, pythonInstallCmd, pythonPkgManagerUV)
}

func pythonRuffCommand(pkgMgr string) (string, []string) {
	if pkgMgr == pythonPkgManagerUV {
		return "uvx", []string{"ruff"}
	}
	return "ruff", nil
}

func installPythonTestDeps(ctx context.Context, repoPath, pkgMgr string, stdout, stderr io.Writer, execFn ExecFunc, lookPath LookPathFunc) error {
	if pkgMgr == pythonPkgManagerUV {
		if err := ensureUVInstalled(ctx, repoPath, stdout, stderr, execFn, lookPath); err != nil {
			return err
		}
	}
	name, baseArgs, suffix := pythonPipCommand(pkgMgr)
	if fileExists(filepath.Join(repoPath, "pyproject.toml")) {
		args := append(append([]string{}, baseArgs...), ".")
		args = append(args, suffix...)
		if err := execFn(ctx, repoPath, nil, stdout, stderr, name, args...); err != nil {
			return err
		}
	} else if fileExists(filepath.Join(repoPath, "requirements.txt")) {
		args := append(append([]string{}, baseArgs...), "-r", "requirements.txt")
		args = append(args, suffix...)
		if err := execFn(ctx, repoPath, nil, stdout, stderr, name, args...); err != nil {
			return err
		}
	}
	args := append(append([]string{}, baseArgs...), pythonTestPackages...)
	args = append(args, suffix...)
	return execFn(ctx, repoPath, nil, stdout, stderr, name, args...)
}

func pythonPipCommand(pkgMgr string) (string, []string, []string) {
	if strings.EqualFold(pkgMgr, pythonPkgManagerUV) {
		return pythonPkgManagerUV, []string{pythonPkgManagerPip, pythonInstallCmd}, []string{"--system"}
	}
	return pythonPkgManagerPip, []string{pythonInstallCmd}, nil
}
