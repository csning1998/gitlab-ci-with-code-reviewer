package prexec

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

func TestRunFmtPython(t *testing.T) {
	repoDir := t.TempDir()
	const (
		branch    = "refactor/python"
		remoteURL = "https://gitlab.example/g/p.git"
		token     = "job-tok"
		fmtMsg    = "style: ruff format and autofix"
	)

	tests := []struct {
		name      string
		pkgMgr    string
		missing   []string
		failCmd   string
		wantCalls []recordedCall
	}{
		{
			name:   "pip installs ruff, formats, ignores autofix exit error, and pushes",
			pkgMgr: "pip",
			wantCalls: []recordedCall{
				{dir: repoDir, name: "pip", args: []string{"install", "ruff"}},
				{dir: repoDir, name: "ruff", args: []string{"format", "--exclude", ".ci-cache", "."}},
				{dir: repoDir, name: "ruff", args: []string{"check", "--fix", "--exclude", ".ci-cache", "."}},
			},
			failCmd: "ruff",
		},
		{
			name:    "uv installs missing uv and runs uvx ruff",
			pkgMgr:  "uv",
			missing: []string{"uv"},
			wantCalls: []recordedCall{
				{dir: repoDir, name: "pip", args: []string{"install", "uv"}},
				{dir: repoDir, name: "uvx", args: []string{"ruff", "format", "--exclude", ".ci-cache", "."}},
				{dir: repoDir, name: "uvx", args: []string{"ruff", "check", "--fix", "--exclude", ".ci-cache", "."}},
			},
		},
		{
			name:   "default package manager uses pip and reuses uv when present",
			pkgMgr: "",
			wantCalls: []recordedCall{
				{dir: repoDir, name: "pip", args: []string{"install", "ruff"}},
				{dir: repoDir, name: "ruff", args: []string{"format", "--exclude", ".ci-cache", "."}},
				{dir: repoDir, name: "ruff", args: []string{"check", "--fix", "--exclude", ".ci-cache", "."}},
			},
		},
		{
			name:   "uv skips pip install when uv already on PATH",
			pkgMgr: "uv",
			wantCalls: []recordedCall{
				{dir: repoDir, name: "uvx", args: []string{"ruff", "format", "--exclude", ".ci-cache", "."}},
				{dir: repoDir, name: "uvx", args: []string{"ruff", "check", "--fix", "--exclude", ".ci-cache", "."}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, token)
			var calls []recordedCall
			var pushes []recordedPush
			err := RunFmtPython(context.Background(), PythonStepOptions{
				RepoPath:       repoDir,
				PackageManager: tc.pkgMgr,
				SourceBranch:   branch,
				RemoteURL:      remoteURL,
				Exec:           newPythonFmtExec(newExecRecorder(&calls), tc.failCmd),
				Push:           newPushRecorder(&pushes),
				LookPath:       stubLookPath(tc.missing...),
			})
			if err != nil {
				t.Fatalf("RunFmtPython() error = %v", err)
			}
			assertCallSequence(t, calls, tc.wantCalls)
			assertFmtPythonPush(t, pushes, recordedPush{
				repoPath:  repoDir,
				message:   fmtMsg,
				branch:    branch,
				remoteURL: remoteURL,
				username:  fmtpush.JobTokenUsername,
				password:  token,
			})
		})
	}
}

func newPythonFmtExec(rec ExecFunc, failCmd string) ExecFunc {
	return func(ctx context.Context, dir string, env []string, stdout, stderr io.Writer, name string, args ...string) error {
		if err := rec(ctx, dir, env, stdout, stderr, name, args...); err != nil {
			return err
		}
		if failCmd != "" && name == failCmd && len(args) > 0 && args[0] == "check" {
			return failingExec("autofix findings")(ctx, dir, env, stdout, stderr, name, args...)
		}
		return nil
	}
}

func assertFmtPythonPush(t *testing.T, pushes []recordedPush, want recordedPush) {
	t.Helper()
	if len(pushes) != 1 || pushes[0] != want {
		t.Errorf("pushes = %+v, want single %q push", pushes, want.message)
	}
}

func TestRunLintPython(t *testing.T) {
	repoDir := t.TempDir()
	tests := []struct {
		name      string
		pkgMgr    string
		missing   []string
		wantCalls []recordedCall
		wantErr   string
	}{
		{
			name:   "pip installs ruff and checks",
			pkgMgr: "pip",
			wantCalls: []recordedCall{
				{dir: repoDir, name: "pip", args: []string{"install", "ruff"}},
				{dir: repoDir, name: "ruff", args: []string{"check", "--exclude", ".ci-cache", "."}},
			},
		},
		{
			name:    "uv installs missing uv and runs uvx ruff check",
			pkgMgr:  "uv",
			missing: []string{"uv"},
			wantCalls: []recordedCall{
				{dir: repoDir, name: "pip", args: []string{"install", "uv"}},
				{dir: repoDir, name: "uvx", args: []string{"ruff", "check", "--exclude", ".ci-cache", "."}},
			},
		},
		{
			name:    "unsupported package manager returns error",
			pkgMgr:  "poetry",
			wantErr: "unsupported package manager",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunLintPython(context.Background(), PythonStepOptions{
				RepoPath:       repoDir,
				PackageManager: tc.pkgMgr,
				Exec:           newExecRecorder(&calls),
				LookPath:       stubLookPath(tc.missing...),
			})
			if tc.wantErr != "" {
				assertErrContains(t, err, tc.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("RunLintPython() error = %v", err)
			}
			assertCallSequence(t, calls, tc.wantCalls)
		})
	}
}

func TestRunTestPython(t *testing.T) {
	pyprojectRepo := t.TempDir()
	writeFixtureFile(t, filepath.Join(pyprojectRepo, "pyproject.toml"), 0o644)

	requirementsRepo := t.TempDir()
	writeFixtureFile(t, filepath.Join(requirementsRepo, "requirements.txt"), 0o644)

	bareRepo := t.TempDir()

	tests := []struct {
		name      string
		repo      string
		pkgMgr    string
		missing   []string
		testCmd   string
		wantCalls []recordedCall
		wantErr   string
	}{
		{
			name:    "uv with pyproject installs package, test deps, and runs compound sh -c command",
			repo:    pyprojectRepo,
			pkgMgr:  "uv",
			missing: []string{"uv"},
			testCmd: "uv pip install pytest-cov --system && pytest --cov=hooks",
			wantCalls: []recordedCall{
				{dir: pyprojectRepo, name: "pip", args: []string{"install", "uv"}},
				{dir: pyprojectRepo, name: "uv", args: []string{"pip", "install", ".", "--system"}},
				{dir: pyprojectRepo, name: "uv", args: []string{"pip", "install", "pytest", "pytest-asyncio", "httpx", "requests", "pydantic", "--system"}},
				{dir: pyprojectRepo, name: "sh", args: []string{"-c", "uv pip install pytest-cov --system && pytest --cov=hooks"}},
			},
		},
		{
			name:   "pip with requirements installs requirements, test deps, and defaults test cmd",
			repo:   requirementsRepo,
			pkgMgr: "pip",
			wantCalls: []recordedCall{
				{dir: requirementsRepo, name: "pip", args: []string{"install", "-r", "requirements.txt"}},
				{dir: requirementsRepo, name: "pip", args: []string{"install", "pytest", "pytest-asyncio", "httpx", "requests", "pydantic"}},
				{dir: requirementsRepo, name: "sh", args: []string{"-c", "pytest"}},
			},
		},
		{
			name:   "pip without manifest installs test deps only",
			repo:   bareRepo,
			pkgMgr: "pip",
			wantCalls: []recordedCall{
				{dir: bareRepo, name: "pip", args: []string{"install", "pytest", "pytest-asyncio", "httpx", "requests", "pydantic"}},
				{dir: bareRepo, name: "sh", args: []string{"-c", "pytest"}},
			},
		},
		{
			name:    "rejects unsupported package manager",
			repo:    bareRepo,
			pkgMgr:  "conda",
			wantErr: "unsupported package manager",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunTestPython(context.Background(), PythonStepOptions{
				RepoPath:       tc.repo,
				PackageManager: tc.pkgMgr,
				TestCmd:        tc.testCmd,
				Exec:           newExecRecorder(&calls),
				LookPath:       stubLookPath(tc.missing...),
			})
			if tc.wantErr != "" {
				assertErrContains(t, err, tc.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("RunTestPython() error = %v", err)
			}
			assertCallSequence(t, calls, tc.wantCalls)
		})
	}
}

func TestPythonSteps_PropagatesExecErrors(t *testing.T) {
	repoDir := t.TempDir()
	opts := PythonStepOptions{
		RepoPath:       repoDir,
		PackageManager: "pip",
		Exec:           failingExec("python boom"),
		LookPath:       stubLookPath("uv"),
	}
	assertErrContains(t, RunFmtPython(context.Background(), opts), "python boom")
	assertErrContains(t, RunLintPython(context.Background(), opts), "python boom")
	assertErrContains(t, RunTestPython(context.Background(), opts), "python boom")

	opts.PackageManager = "uv"
	assertErrContains(t, RunFmtPython(context.Background(), opts), "python boom")
	assertErrContains(t, RunLintPython(context.Background(), opts), "python boom")
	assertErrContains(t, RunTestPython(context.Background(), opts), "python boom")
}
