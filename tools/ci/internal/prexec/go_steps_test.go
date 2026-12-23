package prexec

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

type recordedPush struct {
	repoPath  string
	message   string
	branch    string
	remoteURL string
	username  string
	password  string
}

func newPushRecorder(pushes *[]recordedPush) PushFunc {
	return func(repoPath, message, branch, remoteURL, username, password string) error {
		*pushes = append(*pushes, recordedPush{
			repoPath:  repoPath,
			message:   message,
			branch:    branch,
			remoteURL: remoteURL,
			username:  username,
			password:  password,
		})
		return nil
	}
}

func stubLookPath(missing ...string) LookPathFunc {
	missSet := make(map[string]bool, len(missing))
	for _, name := range missing {
		missSet[name] = true
	}
	return func(file string) (string, error) {
		if missSet[file] {
			return "", errors.New("not found")
		}
		return "/usr/bin/" + file, nil
	}
}

func TestRunFmtGo(t *testing.T) {
	repoDir := t.TempDir()
	tests := []struct {
		name      string
		fmtPath   string
		branch    string
		remoteURL string
		token     string
		wantPath  string
		wantPush  bool
	}{
		{name: "separate fmt-path pushes when configured", fmtPath: "./tools", branch: "feat/x", remoteURL: "https://gitlab.example/g/p.git", token: "tok", wantPath: "./tools", wantPush: true},
		{name: "defaults fmt-path and skips push without token", fmtPath: "", branch: "feat/x", remoteURL: "https://gitlab.example/g/p.git", token: "", wantPath: "./tools", wantPush: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, tc.token)
			t.Setenv("CI_MERGE_REQUEST_SOURCE_BRANCH_NAME", "")
			t.Setenv("CI_SERVER_HOST", "")
			t.Setenv("CI_PROJECT_PATH", "")
			var calls []recordedCall
			var pushes []recordedPush
			err := RunFmtGo(context.Background(), GoStepOptions{
				RepoPath:     repoDir,
				GoDir:        "tools/ci",
				FmtPath:      tc.fmtPath,
				SourceBranch: tc.branch,
				RemoteURL:    tc.remoteURL,
				Exec:         newExecRecorder(&calls),
				Push:         newPushRecorder(&pushes),
			})
			if err != nil {
				t.Fatalf("RunFmtGo() error = %v", err)
			}
			var wantPush *recordedPush
			if tc.wantPush {
				wantPush = &recordedPush{
					repoPath:  repoDir,
					message:   "style: gofmt",
					branch:    tc.branch,
					remoteURL: tc.remoteURL,
					username:  fmtpush.JobTokenUsername,
					password:  tc.token,
				}
			}
			assertFmtGoOutcome(t, calls, pushes, tc.wantPath, wantPush)
		})
	}
}

func assertFmtGoOutcome(t *testing.T, calls []recordedCall, pushes []recordedPush, wantPath string, wantPush *recordedPush) {
	t.Helper()
	if len(calls) != 1 {
		t.Fatalf("calls count = %d, want 1", len(calls))
	}
	assertCall(t, calls[0], "gofmt", []string{"-w", wantPath})
	if wantPush == nil {
		if len(pushes) != 0 {
			t.Fatalf("pushes = %+v, want none", pushes)
		}
		return
	}
	if len(pushes) != 1 {
		t.Fatalf("pushes count = %d, want 1", len(pushes))
	}
	if pushes[0] != *wantPush {
		t.Errorf("push = %+v, want %+v", pushes[0], *wantPush)
	}
}

func TestRunBuildGoAndLintGo(t *testing.T) {
	repoDir := t.TempDir()
	wantDir := filepath.Join(repoDir, "tools/ci")
	wantGitConfig := []string{"config", "--global", "url.https://gitlab-ci-token:job-tok@gitlab.example/.insteadOf", "https://gitlab.example/"}

	tests := []struct {
		name      string
		missing   []string
		run       func(opts GoStepOptions) error
		wantCalls []recordedCall
	}{
		{
			name:    "build-go installs missing git, configures auth, and builds",
			missing: []string{"git"},
			run:     func(opts GoStepOptions) error { return RunBuildGo(context.Background(), opts) },
			wantCalls: []recordedCall{
				{dir: repoDir, name: "apk", args: []string{"add", "--no-cache", "git"}},
				{dir: repoDir, name: "git", args: wantGitConfig},
				{dir: wantDir, env: []string{"GOPRIVATE=gitlab.example/group/*"}, name: "go", args: []string{"build", "./..."}},
			},
		},
		{
			name: "lint-go skips apk when git exists and passes golangci config",
			run:  func(opts GoStepOptions) error { return RunLintGo(context.Background(), opts) },
			wantCalls: []recordedCall{
				{dir: repoDir, name: "git", args: wantGitConfig},
				{dir: wantDir, env: []string{"GOPRIVATE=gitlab.example/group/*"}, name: "golangci-lint", args: []string{"run", "-c", "../../.gitlab/golangci.yml", "./..."}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, "job-tok")
			t.Setenv("CI_SERVER_HOST", "gitlab.example")
			t.Setenv("CI_PROJECT_ROOT_NAMESPACE", "group")
			t.Setenv("GOPRIVATE", "")
			var calls []recordedCall
			err := tc.run(GoStepOptions{
				RepoPath: repoDir,
				Exec:     newExecRecorder(&calls),
				LookPath: stubLookPath(tc.missing...),
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertCallSequence(t, calls, tc.wantCalls)
		})
	}
}

func TestRunTestGo(t *testing.T) {
	repoDir := t.TempDir()
	wantDir := filepath.Join(repoDir, "tools/ci")
	wantGitConfig := []string{"config", "--global", "url.https://gitlab-ci-token:job-tok@gitlab.example/.insteadOf", "https://gitlab.example/"}

	tests := []struct {
		name      string
		missing   []string
		wantCalls []recordedCall
	}{
		{
			name:    "installs gotestsum when absent",
			missing: []string{"gotestsum"},
			wantCalls: []recordedCall{
				{dir: repoDir, name: "git", args: wantGitConfig},
				{dir: wantDir, env: []string{"GOPRIVATE=gitlab.example/group/*"}, name: "go", args: []string{"install", "gotest.tools/gotestsum@v1.13.0"}},
				{dir: wantDir, env: []string{"GOPRIVATE=gitlab.example/group/*"}, name: "gotestsum", args: []string{"--junitfile", "report.xml", "--", "-coverprofile=coverage.out", "./..."}},
			},
		},
		{
			name: "reuses preinstalled gotestsum",
			wantCalls: []recordedCall{
				{dir: repoDir, name: "git", args: wantGitConfig},
				{dir: wantDir, env: []string{"GOPRIVATE=gitlab.example/group/*"}, name: "gotestsum", args: []string{"--junitfile", "report.xml", "--", "-coverprofile=coverage.out", "./..."}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, "job-tok")
			t.Setenv("CI_SERVER_HOST", "gitlab.example")
			t.Setenv("CI_PROJECT_ROOT_NAMESPACE", "group")
			t.Setenv("GOPRIVATE", "")
			var calls []recordedCall
			err := RunTestGo(context.Background(), GoStepOptions{
				RepoPath: repoDir,
				Exec:     newExecRecorder(&calls),
				LookPath: stubLookPath(tc.missing...),
			})
			if err != nil {
				t.Fatalf("RunTestGo() error = %v", err)
			}
			assertCallSequence(t, calls, tc.wantCalls)
		})
	}
}

func assertCallSequence(t *testing.T, got, want []recordedCall) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("calls = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].dir != want[i].dir || got[i].name != want[i].name || !reflect.DeepEqual(got[i].args, want[i].args) || !reflect.DeepEqual(got[i].env, want[i].env) {
			t.Errorf("call[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}
