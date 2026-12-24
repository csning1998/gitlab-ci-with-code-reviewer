package prexec

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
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

func TestRunLintTypeScript_TSConfigs(t *testing.T) {
	repoDir := t.TempDir()
	const (
		frontendDir = "frontend"
		appConfig   = "tsconfig.app.json"
		specConfig  = "tsconfig.spec.json"
	)
	workDir := filepath.Join(repoDir, frontendDir)
	bothConfigs := []string{appConfig, specConfig}

	tests := []struct {
		name        string
		tsConfigs   []string
		wantConfigs []string
		failConfigs []string
	}{
		{name: "empty slice runs single check without -p"},
		{name: "whitespace entries collapse to single check without -p", tsConfigs: []string{"", "   "}},
		{name: "multiple tsconfigs install once and run sequentially with -p", tsConfigs: []string{" " + appConfig + " ", "", specConfig}, wantConfigs: bothConfigs},
		{name: "failure continues remaining tsconfigs and aggregates errors", tsConfigs: bothConfigs, wantConfigs: bothConfigs, failConfigs: bothConfigs},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunLintTypeScript(context.Background(), TypeScriptStepOptions{
				RepoPath:  repoDir,
				Dir:       frontendDir,
				Tool:      "ngc",
				TSConfigs: tc.tsConfigs,
				Exec:      newTSConfigExec(&calls, tc.failConfigs),
			})
			assertTSConfigResult(t, err, tc.failConfigs, calls, buildTSConfigCalls(workDir, tc.wantConfigs))
		})
	}
}

func newTSConfigExec(calls *[]recordedCall, failConfigs []string) ExecFunc {
	recorder := newExecRecorder(calls)
	return func(ctx context.Context, dir string, extraEnv []string, stdout, stderr io.Writer, name string, args ...string) error {
		if err := recorder(ctx, dir, extraEnv, stdout, stderr, name, args...); err != nil {
			return err
		}
		if len(args) >= 3 && args[1] == "-p" && slices.Contains(failConfigs, args[2]) {
			return fmt.Errorf("check failed for %s", args[2])
		}
		return nil
	}
}

func buildTSConfigCalls(workDir string, configs []string) []recordedCall {
	calls := []recordedCall{{dir: workDir, name: "bun", args: []string{"install"}}}
	if len(configs) == 0 {
		return append(calls, recordedCall{dir: workDir, name: "bunx", args: []string{"ngc", "--noEmit"}})
	}
	for _, cfg := range configs {
		calls = append(calls, recordedCall{dir: workDir, name: "bunx", args: []string{"ngc", "-p", cfg, "--noEmit"}})
	}
	return calls
}

func assertTSConfigResult(t *testing.T, err error, failConfigs []string, calls, wantCalls []recordedCall) {
	t.Helper()
	if len(failConfigs) == 0 {
		assertFmtCCppResult(t, err, "", calls, wantCalls)
		return
	}
	if err == nil {
		t.Fatalf("error = nil, want substrings %v", failConfigs)
	}
	for _, cfg := range failConfigs {
		if !strings.Contains(err.Error(), cfg) {
			t.Errorf("error = %q, want substring %q", err.Error(), cfg)
		}
	}
	assertFmtCCppResult(t, nil, "", calls, wantCalls)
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
