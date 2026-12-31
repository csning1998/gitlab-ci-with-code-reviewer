package prexec

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/go-git/go-git/v5"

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
	cachedGOPATH := t.TempDir()
	cachedGotestsum := filepath.Join(cachedGOPATH, "bin", "gotestsum")
	if err := os.MkdirAll(filepath.Dir(cachedGotestsum), 0o700); err != nil {
		t.Fatalf("MkdirAll(%q) failed: %v", filepath.Dir(cachedGotestsum), err)
	}
	if err := os.WriteFile(cachedGotestsum, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatalf("WriteFile(%q) failed: %v", cachedGotestsum, err)
	}
	emptyGOPATH := t.TempDir()
	installedGotestsum := filepath.Join(emptyGOPATH, "bin", "gotestsum")

	tests := []struct {
		name      string
		gopath    string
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
		{
			name:    "reuses cached gotestsum under GOPATH bin",
			gopath:  cachedGOPATH,
			missing: []string{"gotestsum"},
			wantCalls: []recordedCall{
				{dir: repoDir, name: "git", args: wantGitConfig},
				{dir: wantDir, env: []string{"GOPRIVATE=gitlab.example/group/*"}, name: cachedGotestsum, args: []string{"--junitfile", "report.xml", "--", "-coverprofile=coverage.out", "./..."}},
			},
		},
		{
			name:    "runs installed gotestsum under GOPATH bin when PATH lacks GOPATH bin",
			gopath:  emptyGOPATH,
			missing: []string{"gotestsum"},
			wantCalls: []recordedCall{
				{dir: repoDir, name: "git", args: wantGitConfig},
				{dir: wantDir, env: []string{"GOPRIVATE=gitlab.example/group/*"}, name: "go", args: []string{"install", "gotest.tools/gotestsum@v1.13.0"}},
				{dir: wantDir, env: []string{"GOPRIVATE=gitlab.example/group/*"}, name: installedGotestsum, args: []string{"--junitfile", "report.xml", "--", "-coverprofile=coverage.out", "./..."}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, "job-tok")
			t.Setenv("CI_SERVER_HOST", "gitlab.example")
			t.Setenv("CI_PROJECT_ROOT_NAMESPACE", "group")
			t.Setenv("GOPRIVATE", "")
			t.Setenv("GOPATH", tc.gopath)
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

func failingExec(msg string) ExecFunc {
	return func(_ context.Context, _ string, _ []string, _, _ io.Writer, _ string, _ ...string) error {
		return errors.New(msg)
	}
}

func TestGoStepsHelpersAndErrors(t *testing.T) {
	t.Run("resolveRemoteURL resolves env fallback and empty case", func(t *testing.T) {
		t.Setenv("CI_SERVER_HOST", "gitlab.example")
		t.Setenv("CI_PROJECT_PATH", "group/proj")
		if got := resolveRemoteURL(""); got != "https://gitlab.example/group/proj.git" {
			t.Errorf("resolveRemoteURL(\"\") = %q, want env URL", got)
		}
		t.Setenv("CI_PROJECT_PATH", "")
		if got := resolveRemoteURL(""); got != "" {
			t.Errorf("resolveRemoteURL(\"\") = %q, want empty", got)
		}
	})

	t.Run("resolveGoPrivateEnv respects preset GOPRIVATE and empty inputs", func(t *testing.T) {
		t.Setenv("GOPRIVATE", "custom/*")
		if got := resolveGoPrivateEnv("gitlab.example"); got != nil {
			t.Errorf("resolveGoPrivateEnv() = %v, want nil when preset", got)
		}
		t.Setenv("GOPRIVATE", "")
		t.Setenv("CI_PROJECT_ROOT_NAMESPACE", "")
		if got := resolveGoPrivateEnv("gitlab.example"); got != nil {
			t.Errorf("resolveGoPrivateEnv() = %v, want nil without namespace", got)
		}
	})

	t.Run("resolveLookPath returns default exec.LookPath when nil", func(t *testing.T) {
		if _, err := resolveLookPath(nil)("sh"); err != nil {
			t.Errorf("resolveLookPath(nil)(\"sh\") error = %v", err)
		}
	})

	t.Run("pushFormattingIfConfigured skips clean git repo and propagates push error", func(t *testing.T) {
		repoDir := t.TempDir()
		if _, err := git.PlainInit(repoDir, false); err != nil {
			t.Fatalf("git init: %v", err)
		}
		t.Setenv(config.JobTokenEnvName, "job-tok")
		if err := pushFormattingIfConfigured(repoDir, "style: gofmt", "feat/x", "https://gitlab.example/g/p.git", io.Discard, nil); err != nil {
			t.Errorf("clean repo push error = %v", err)
		}
		errPush := func(_, _, _, _, _, _ string) error { return errors.New("push failed") }
		assertErrContains(t, pushFormattingIfConfigured(repoDir, "style: gofmt", "feat/x", "https://gitlab.example/g/p.git", io.Discard, errPush), "push failed")
	})

	t.Run("propagates exec errors across Go subcommands", func(t *testing.T) {
		t.Setenv(config.JobTokenEnvName, "job-tok")
		t.Setenv("CI_SERVER_HOST", "gitlab.example")
		opts := GoStepOptions{RepoPath: t.TempDir(), Exec: failingExec("boom"), LookPath: stubLookPath("git", "gotestsum")}
		assertErrContains(t, RunFmtGo(context.Background(), opts), "boom")
		assertErrContains(t, RunBuildGo(context.Background(), opts), "boom")
		assertErrContains(t, RunLintGo(context.Background(), opts), "boom")
		assertErrContains(t, RunTestGo(context.Background(), opts), "boom")
		opts.LookPath = stubLookPath("gotestsum")
		assertErrContains(t, RunTestGo(context.Background(), opts), "boom")
	})
}
