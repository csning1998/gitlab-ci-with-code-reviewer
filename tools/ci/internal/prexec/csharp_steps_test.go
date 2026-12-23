package prexec

import (
	"context"
	"path/filepath"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

func TestRunFmtCSharp(t *testing.T) {
	repoDir := t.TempDir()
	workDir := filepath.Join(repoDir, "src/App")
	const (
		branch    = "refactor/csharp"
		remoteURL = "https://gitlab.example/g/p.git"
		token     = "job-tok"
		fmtMsg    = "style: dotnet format"
	)

	t.Setenv(config.JobTokenEnvName, token)
	var calls []recordedCall
	var pushes []recordedPush
	err := RunFmtCSharp(context.Background(), CSharpStepOptions{
		RepoPath:     repoDir,
		Dir:          "src/App",
		SourceBranch: branch,
		RemoteURL:    remoteURL,
		Exec:         newExecRecorder(&calls),
		Push:         newPushRecorder(&pushes),
	})
	wantCalls := []recordedCall{{dir: workDir, name: "dotnet", args: []string{"format"}}}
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

func TestRunLintBuildAndTestCSharp(t *testing.T) {
	repoDir := t.TempDir()
	workDir := filepath.Join(repoDir, "src/App")
	const dotnetCmd = "dotnet"

	tests := []struct {
		name      string
		dir       string
		cfg       string
		run       func(opts CSharpStepOptions) error
		wantDir   string
		wantArgs  []string
		wantError string
	}{
		{
			name:     "lint verifies formatting without changes",
			dir:      "src/App",
			run:      func(opts CSharpStepOptions) error { return RunLintCSharp(context.Background(), opts) },
			wantDir:  workDir,
			wantArgs: []string{"format", "--verify-no-changes", "--severity", "warn"},
		},
		{
			name:     "build defaults configuration to Release",
			run:      func(opts CSharpStepOptions) error { return RunBuildCSharp(context.Background(), opts) },
			wantDir:  repoDir,
			wantArgs: []string{"build", "--configuration", "Release"},
		},
		{
			name:     "test honors custom configuration and dir",
			dir:      "src/App",
			cfg:      "Debug",
			run:      func(opts CSharpStepOptions) error { return RunTestCSharp(context.Background(), opts) },
			wantDir:  workDir,
			wantArgs: []string{"test", "--configuration", "Debug"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := tc.run(CSharpStepOptions{RepoPath: repoDir, Dir: tc.dir, Configuration: tc.cfg, Exec: newExecRecorder(&calls)})
			assertFmtCCppResult(t, err, tc.wantError, calls, []recordedCall{{dir: tc.wantDir, name: dotnetCmd, args: tc.wantArgs}})
		})
	}
}

func TestCSharpSteps_PropagatesExecErrors(t *testing.T) {
	opts := CSharpStepOptions{
		RepoPath: t.TempDir(),
		Exec:     failingExec("csharp boom"),
	}
	assertErrContains(t, RunFmtCSharp(context.Background(), opts), "csharp boom")
	assertErrContains(t, RunLintCSharp(context.Background(), opts), "csharp boom")
	assertErrContains(t, RunBuildCSharp(context.Background(), opts), "csharp boom")
	assertErrContains(t, RunTestCSharp(context.Background(), opts), "csharp boom")
}
