package prexec

import (
	"context"
	"path/filepath"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

func TestRunFmtRust(t *testing.T) {
	repoDir := t.TempDir()
	workDir := filepath.Join(repoDir, "crates/app")
	const (
		branch    = "refactor/rust"
		remoteURL = "https://gitlab.example/g/p.git"
		token     = "job-tok"
		fmtMsg    = "style: cargo fmt"
	)

	t.Setenv(config.JobTokenEnvName, token)
	var calls []recordedCall
	var pushes []recordedPush
	err := RunFmtRust(context.Background(), RustStepOptions{
		RepoPath:     repoDir,
		Dir:          "crates/app",
		SourceBranch: branch,
		RemoteURL:    remoteURL,
		Exec:         newExecRecorder(&calls),
		Push:         newPushRecorder(&pushes),
	})
	wantCalls := []recordedCall{
		{dir: repoDir, name: "rustup", args: []string{"component", "add", "rustfmt"}},
		{dir: workDir, name: "cargo", args: []string{"fmt", "--all"}},
	}
	assertFmtCCppResult(t, err, "", calls, wantCalls)
	assertFmtPythonPush(t, pushes, recordedPush{
		repoPath:  repoDir,
		message:   fmtMsg,
		branch:    branch,
		remoteURL: remoteURL,
		username:  fmtpush.JobTokenUsername,
		password:  token,
	})
}

func TestRunLintBuildAndTestRust(t *testing.T) {
	repoDir := t.TempDir()
	workDir := filepath.Join(repoDir, "crates/app")
	const (
		rustupCmd = "rustup"
		cargoCmd  = "cargo"
	)

	tests := []struct {
		name      string
		dir       string
		clippy    string
		run       func(opts RustStepOptions) error
		wantCalls []recordedCall
	}{
		{
			name: "lint defaults clippy args to -D warnings",
			dir:  "crates/app",
			run:  func(opts RustStepOptions) error { return RunLintRust(context.Background(), opts) },
			wantCalls: []recordedCall{
				{dir: repoDir, name: rustupCmd, args: []string{"component", "add", "clippy"}},
				{dir: workDir, name: cargoCmd, args: []string{"clippy", "--all-targets", "--", "-D", "warnings"}},
			},
		},
		{
			name:   "lint honors custom clippy args",
			dir:    "crates/app",
			clippy: "--all-features -- -D clippy::pedantic",
			run:    func(opts RustStepOptions) error { return RunLintRust(context.Background(), opts) },
			wantCalls: []recordedCall{
				{dir: repoDir, name: rustupCmd, args: []string{"component", "add", "clippy"}},
				{dir: workDir, name: cargoCmd, args: []string{"clippy", "--all-targets", "--all-features", "--", "-D", "clippy::pedantic"}},
			},
		},
		{
			name:      "build runs cargo build --all-targets",
			dir:       "crates/app",
			run:       func(opts RustStepOptions) error { return RunBuildRust(context.Background(), opts) },
			wantCalls: []recordedCall{{dir: workDir, name: cargoCmd, args: []string{"build", "--all-targets"}}},
		},
		{
			name:      "test runs cargo test",
			dir:       "crates/app",
			run:       func(opts RustStepOptions) error { return RunTestRust(context.Background(), opts) },
			wantCalls: []recordedCall{{dir: workDir, name: cargoCmd, args: []string{"test"}}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := tc.run(RustStepOptions{RepoPath: repoDir, Dir: tc.dir, ClippyArgs: tc.clippy, Exec: newExecRecorder(&calls)})
			assertFmtCCppResult(t, err, "", calls, tc.wantCalls)
		})
	}
}

func TestRustSteps_PropagatesExecErrors(t *testing.T) {
	opts := RustStepOptions{
		RepoPath: t.TempDir(),
		Exec:     failingExec("rust boom"),
	}
	assertErrContains(t, RunFmtRust(context.Background(), opts), "rust boom")
	assertErrContains(t, RunLintRust(context.Background(), opts), "rust boom")
	assertErrContains(t, RunBuildRust(context.Background(), opts), "rust boom")
	assertErrContains(t, RunTestRust(context.Background(), opts), "rust boom")
}
