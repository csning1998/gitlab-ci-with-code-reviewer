package prexec

import (
	"context"
	"path/filepath"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

func TestRunFmtTypeScript(t *testing.T) {
	repoDir := t.TempDir()
	const (
		branch    = "refactor/typescript"
		remoteURL = "https://gitlab.example/g/p.git"
		token     = "job-tok"
		fmtMsg    = "style: prettier fmt"
	)

	t.Setenv(config.JobTokenEnvName, token)
	var calls []recordedCall
	var pushes []recordedPush
	err := RunFmtTypeScript(context.Background(), TypeScriptStepOptions{
		RepoPath:     repoDir,
		SourceBranch: branch,
		RemoteURL:    remoteURL,
		Exec:         newExecRecorder(&calls),
		Push:         newPushRecorder(&pushes),
	})
	wantCalls := []recordedCall{
		{dir: repoDir, name: "bun", args: []string{"install"}},
		{dir: repoDir, name: "bunx", args: []string{"prettier", "--write", "."}},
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

func TestRunLintAndTestTypeScript(t *testing.T) {
	repoDir := t.TempDir()
	const (
		frontendDir = "frontend"
		backendDir  = "backend"
		installCmd  = "install"
		noEmitFlag  = "--noEmit"
	)

	tests := []struct {
		name      string
		dir       string
		target    string
		run       func(opts TypeScriptStepOptions) error
		wantCalls []recordedCall
		wantError string
	}{
		{
			name:   "lint frontend runs vue-tsc",
			dir:    frontendDir,
			target: frontendDir,
			run:    func(opts TypeScriptStepOptions) error { return RunLintTypeScript(context.Background(), opts) },
			wantCalls: []recordedCall{
				{dir: filepath.Join(repoDir, frontendDir), name: "bun", args: []string{installCmd}},
				{dir: filepath.Join(repoDir, frontendDir), name: "bunx", args: []string{"vue-tsc", noEmitFlag}},
			},
		},
		{
			name:   "lint backend runs tsc",
			dir:    backendDir,
			target: backendDir,
			run:    func(opts TypeScriptStepOptions) error { return RunLintTypeScript(context.Background(), opts) },
			wantCalls: []recordedCall{
				{dir: filepath.Join(repoDir, backendDir), name: "bun", args: []string{installCmd}},
				{dir: filepath.Join(repoDir, backendDir), name: "bunx", args: []string{"tsc", noEmitFlag}},
			},
		},
		{
			name:   "lint defaults dir to repo root",
			target: backendDir,
			run:    func(opts TypeScriptStepOptions) error { return RunLintTypeScript(context.Background(), opts) },
			wantCalls: []recordedCall{
				{dir: repoDir, name: "bun", args: []string{installCmd}},
				{dir: repoDir, name: "bunx", args: []string{"tsc", noEmitFlag}},
			},
		},
		{
			name:      "lint rejects unsupported target",
			dir:       "mobile",
			target:    "mobile",
			run:       func(opts TypeScriptStepOptions) error { return RunLintTypeScript(context.Background(), opts) },
			wantError: "unsupported target",
		},
		{
			name: "test installs frozen lockfile and runs workspace tests",
			run:  func(opts TypeScriptStepOptions) error { return RunTestTypeScript(context.Background(), opts) },
			wantCalls: []recordedCall{
				{dir: repoDir, name: "bun", args: []string{installCmd, "--frozen-lockfile"}},
				{dir: repoDir, name: "bun", args: []string{"run", "--filter", "*", "test"}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := tc.run(TypeScriptStepOptions{
				RepoPath: repoDir,
				Dir:      tc.dir,
				Target:   tc.target,
				Exec:     newExecRecorder(&calls),
			})
			assertFmtCCppResult(t, err, tc.wantError, calls, tc.wantCalls)
		})
	}
}

func TestRunLintTypeScript_ToolSelection(t *testing.T) {
	repoDir := t.TempDir()
	const (
		frontendDir = "frontend"
		backendDir  = "backend"
		installCmd  = "install"
		noEmitFlag  = "--noEmit"
	)

	tests := []struct {
		name      string
		dir       string
		target    string
		tool      string
		wantTool  string
		wantError string
	}{
		{name: "explicit vue-tsc overrides backend target", dir: frontendDir, target: backendDir, tool: "vue-tsc", wantTool: "vue-tsc"},
		{name: "explicit tsc overrides frontend target", dir: frontendDir, target: frontendDir, tool: "tsc", wantTool: "tsc"},
		{name: "explicit ngc works without target", dir: frontendDir, tool: "ngc", wantTool: "ngc"},
		{name: "explicit tool is trimmed and lowercased", dir: frontendDir, tool: "  NGC  ", wantTool: "ngc"},
		{name: "explicit unsupported tool returns error", dir: frontendDir, target: frontendDir, tool: "eslint", wantError: "unsupported tool"},
		{name: "empty tool falls back to frontend target", dir: frontendDir, target: frontendDir, wantTool: "vue-tsc"},
		{name: "whitespace tool falls back to backend target", dir: backendDir, target: backendDir, tool: "   ", wantTool: "tsc"},
		{name: "empty tool with unsupported target returns error", dir: "mobile", target: "mobile", wantError: "unsupported target"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunLintTypeScript(context.Background(), TypeScriptStepOptions{
				RepoPath: repoDir,
				Dir:      tc.dir,
				Target:   tc.target,
				Tool:     tc.tool,
				Exec:     newExecRecorder(&calls),
			})
			var wantCalls []recordedCall
			if tc.wantTool != "" {
				workDir := filepath.Join(repoDir, tc.dir)
				wantCalls = []recordedCall{
					{dir: workDir, name: "bun", args: []string{installCmd}},
					{dir: workDir, name: "bunx", args: []string{tc.wantTool, noEmitFlag}},
				}
			}
			assertFmtCCppResult(t, err, tc.wantError, calls, wantCalls)
		})
	}
}

func TestTypeScriptSteps_PropagatesExecErrors(t *testing.T) {
	opts := TypeScriptStepOptions{
		RepoPath: t.TempDir(),
		Target:   "frontend",
		Exec:     failingExec("ts boom"),
	}
	assertErrContains(t, RunFmtTypeScript(context.Background(), opts), "ts boom")
	assertErrContains(t, RunLintTypeScript(context.Background(), opts), "ts boom")
	assertErrContains(t, RunTestTypeScript(context.Background(), opts), "ts boom")
}
