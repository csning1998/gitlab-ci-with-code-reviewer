package prexec

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

func setupCCppFixture(t *testing.T) string {
	t.Helper()
	repoDir := t.TempDir()
	writeFixtureFile(t, filepath.Join(repoDir, "src", "main.c"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "include", "main.h"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "src", "util.cpp"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "include", "util.hpp"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "README.md"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, ".git", "ignored.c"), 0o644)
	return repoDir
}

func TestRunFmtCCpp(t *testing.T) {
	repoDir := setupCCppFixture(t)
	emptyDir := t.TempDir()
	wantFiles := []string{"include/main.h", "include/util.hpp", "src/main.c", "src/util.cpp"}
	const (
		branch    = "refactor/ccpp"
		remoteURL = "https://gitlab.example/g/p.git"
		token     = "job-tok"
		fmtMsg    = "style: clang-format"
	)

	tests := []struct {
		name      string
		repo      string
		style     string
		missing   []string
		wantCalls []recordedCall
		wantErr   string
		wantPush  bool
	}{
		{
			name:     "reuses preinstalled clang-format with default file style and pushes",
			repo:     repoDir,
			wantPush: true,
			wantCalls: []recordedCall{
				{dir: repoDir, name: "clang-format", args: append([]string{"--style=file", "-i"}, wantFiles...)},
			},
		},
		{
			name:     "installs clang-format via apt-get when absent and honors custom style",
			repo:     repoDir,
			style:    "Google",
			missing:  []string{"clang-format"},
			wantPush: true,
			wantCalls: []recordedCall{
				{dir: repoDir, name: "apt-get", args: []string{"update"}},
				{dir: repoDir, name: "apt-get", args: []string{"install", "-y", "--no-install-recommends", "clang-format"}},
				{dir: repoDir, name: "clang-format", args: append([]string{"--style=Google", "-i"}, wantFiles...)},
			},
		},
		{
			name:    "fails when clang-format and apt-get are both unavailable",
			repo:    repoDir,
			missing: []string{"clang-format", "apt-get"},
			wantErr: "apt-get",
		},
		{
			name:      "skips clang-format when no C/C++ sources exist",
			repo:      emptyDir,
			wantPush:  true,
			wantCalls: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, token)
			var calls []recordedCall
			var pushes []recordedPush
			err := RunFmtCCpp(context.Background(), CCppStepOptions{
				RepoPath:         tc.repo,
				ClangFormatStyle: tc.style,
				SourceBranch:     branch,
				RemoteURL:        remoteURL,
				Exec:             newExecRecorder(&calls),
				Push:             newPushRecorder(&pushes),
				LookPath:         stubLookPath(tc.missing...),
			})
			assertFmtCCppResult(t, err, tc.wantErr, calls, tc.wantCalls)
			if tc.wantPush {
				assertFmtPythonPush(t, pushes, recordedPush{
					repoPath:  tc.repo,
					message:   fmtMsg,
					branch:    branch,
					remoteURL: remoteURL,
					username:  fmtpush.JobTokenUsername,
					password:  token,
				})
			}
		})
	}
}

func assertFmtCCppResult(t *testing.T, err error, wantErr string, calls, wantCalls []recordedCall) {
	t.Helper()
	if wantErr != "" {
		assertErrContains(t, err, wantErr)
		return
	}
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertCallSequence(t, calls, wantCalls)
}

func TestRunLintCCpp(t *testing.T) {
	repoDir := setupCCppFixture(t)
	wantFiles := []string{"include/main.h", "include/util.hpp", "src/main.c", "src/util.cpp"}
	const (
		pip3Name   = "pip3"
		cpplintCmd = "cpplint"
	)

	tests := []struct {
		name           string
		missing        []string
		failFirstPip   bool
		wantCalls      []recordedCall
		wantErr        string
		expectEmptyDir bool
	}{
		{
			name: "reuses preinstalled cpplint",
			wantCalls: []recordedCall{
				{dir: repoDir, name: cpplintCmd, args: wantFiles},
			},
		},
		{
			name:         "installs cpplint with break-system-packages fallback",
			missing:      []string{cpplintCmd},
			failFirstPip: true,
			wantCalls: []recordedCall{
				{dir: repoDir, name: "apt-get", args: []string{"update"}},
				{dir: repoDir, name: "apt-get", args: []string{"install", "-y", "--no-install-recommends", "python3-pip"}},
				{dir: repoDir, name: pip3Name, args: []string{"install", "--no-cache-dir", cpplintCmd}},
				{dir: repoDir, name: pip3Name, args: []string{"install", "--no-cache-dir", "--break-system-packages", cpplintCmd}},
				{dir: repoDir, name: cpplintCmd, args: wantFiles},
			},
		},
		{
			name:    "fails when cpplint and apt-get are both unavailable",
			missing: []string{cpplintCmd, "apt-get"},
			wantErr: "apt-get",
		},
		{
			name:           "skips cpplint when no C/C++ files exist",
			expectEmptyDir: true,
			wantCalls:      nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			target := repoDir
			if tc.expectEmptyDir {
				target = t.TempDir()
			}
			var calls []recordedCall
			err := RunLintCCpp(context.Background(), CCppStepOptions{
				RepoPath: target,
				Exec:     newCCppLintExec(newExecRecorder(&calls), tc.failFirstPip),
				LookPath: stubLookPath(tc.missing...),
			})
			assertFmtCCppResult(t, err, tc.wantErr, calls, tc.wantCalls)
		})
	}
}

func newCCppLintExec(rec ExecFunc, failFirstPip bool) ExecFunc {
	failed := false
	return func(ctx context.Context, dir string, env []string, stdout, stderr io.Writer, name string, args ...string) error {
		if err := rec(ctx, dir, env, stdout, stderr, name, args...); err != nil {
			return err
		}
		if failFirstPip && !failed && name == "pip3" {
			failed = true
			return failingExec("externally-managed-environment")(ctx, dir, env, stdout, stderr, name, args...)
		}
		return nil
	}
}

func TestRunBuildCCpp(t *testing.T) {
	repoDir := t.TempDir()
	tests := []struct {
		name     string
		dir      string
		target   string
		wantDir  string
		wantArgs []string
	}{
		{name: "defaults dir and make target", wantDir: repoDir, wantArgs: []string{"all"}},
		{name: "honors custom dir and target", dir: "workspace", target: "release", wantDir: filepath.Join(repoDir, "workspace"), wantArgs: []string{"release"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunBuildCCpp(context.Background(), CCppStepOptions{
				RepoPath:    repoDir,
				Dir:         tc.dir,
				BuildTarget: tc.target,
				Exec:        newExecRecorder(&calls),
			})
			assertFmtCCppResult(t, err, "", calls, []recordedCall{{dir: tc.wantDir, name: "make", args: tc.wantArgs}})
		})
	}
}

func TestCCppSteps_PropagatesExecErrors(t *testing.T) {
	repoDir := setupCCppFixture(t)
	opts := CCppStepOptions{
		RepoPath: repoDir,
		Exec:     failingExec("ccpp boom"),
		LookPath: stubLookPath("clang-format", "cpplint"),
	}
	assertErrContains(t, RunFmtCCpp(context.Background(), opts), "ccpp boom")
	assertErrContains(t, RunLintCCpp(context.Background(), opts), "ccpp boom")
	assertErrContains(t, RunBuildCCpp(context.Background(), opts), "ccpp boom")
}
