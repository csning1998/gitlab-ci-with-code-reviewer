package prexec

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

func TestRunFmtTerraformAndPacker(t *testing.T) {
	repoDir := t.TempDir()
	tests := []struct {
		name     string
		run      func(opts IaCStepOptions) error
		wantName string
		wantArgs []string
		wantMsg  string
	}{
		{
			name:     "terraform fmt pushes changes",
			run:      func(opts IaCStepOptions) error { return RunFmtTerraform(context.Background(), opts) },
			wantName: "terraform",
			wantArgs: []string{"fmt", "-recursive"},
			wantMsg:  "style: terraform fmt",
		},
		{
			name:     "packer fmt uses default dir and pushes changes",
			run:      func(opts IaCStepOptions) error { return RunFmtPacker(context.Background(), opts) },
			wantName: "packer",
			wantArgs: []string{"fmt", "-recursive", "packer/"},
			wantMsg:  "style: packer fmt",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, "job-tok")
			var calls []recordedCall
			var pushes []recordedPush
			err := tc.run(IaCStepOptions{
				RepoPath:     repoDir,
				SourceBranch: "refactor/iac",
				RemoteURL:    "https://gitlab.example/g/p.git",
				Exec:         newExecRecorder(&calls),
				Push:         newPushRecorder(&pushes),
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertFmtIaCOutcome(t, calls, pushes, repoDir, tc.wantName, tc.wantArgs, tc.wantMsg)
		})
	}
}

func assertFmtIaCOutcome(t *testing.T, calls []recordedCall, pushes []recordedPush, repoDir, wantName string, wantArgs []string, wantMsg string) {
	t.Helper()
	if len(calls) != 1 {
		t.Fatalf("calls count = %d, want 1", len(calls))
	}
	assertCall(t, calls[0], wantName, wantArgs)
	if len(pushes) != 1 {
		t.Fatalf("pushes count = %d, want 1", len(pushes))
	}
	wantPush := recordedPush{
		repoPath:  repoDir,
		message:   wantMsg,
		branch:    "refactor/iac",
		remoteURL: "https://gitlab.example/g/p.git",
		username:  fmtpush.JobTokenUsername,
		password:  "job-tok",
	}
	if pushes[0] != wantPush {
		t.Errorf("push = %+v, want %+v", pushes[0], wantPush)
	}
}

func TestRunSecurityCheckov(t *testing.T) {
	repoDir := t.TempDir()
	tests := []struct {
		name     string
		run      func(execFn ExecFunc) error
		wantArgs []string
	}{
		{
			name: "terraform checkov with skip list",
			run: func(execFn ExecFunc) error {
				return RunSecurityCheckovTerraform(context.Background(), IaCStepOptions{
					RepoPath: repoDir, Dir: "terraform/", CheckovSkip: "CKV_GIT_1,CKV_TF_1", Exec: execFn,
				})
			},
			wantArgs: []string{"--directory", "terraform/", "--framework", "terraform", "--compact", "--quiet", "--skip-check", "CKV_GIT_1,CKV_TF_1"},
		},
		{
			name: "terraform checkov omits skip when empty",
			run: func(execFn ExecFunc) error {
				return RunSecurityCheckovTerraform(context.Background(), IaCStepOptions{RepoPath: repoDir, Exec: execFn})
			},
			wantArgs: []string{"--directory", "terraform/", "--framework", "terraform", "--compact", "--quiet"},
		},
		{
			name: "ansible checkov uses soft-fail",
			run: func(execFn ExecFunc) error {
				return RunSecurityCheckovAnsible(context.Background(), IaCStepOptions{RepoPath: repoDir, Exec: execFn})
			},
			wantArgs: []string{"--directory", "ansible", "--framework", "ansible", "--compact", "--quiet", "--soft-fail"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			if err := tc.run(newExecRecorder(&calls)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(calls) != 1 {
				t.Fatalf("calls count = %d, want 1", len(calls))
			}
			assertCall(t, calls[0], "checkov", tc.wantArgs)
		})
	}
}

func TestRunLintAnsible(t *testing.T) {
	nestedRepo := t.TempDir()
	nestedCfg := filepath.Join(nestedRepo, "ansible", "ansible.cfg")
	writeFixtureFile(t, nestedCfg, 0o644)
	rootFallbackCfg := filepath.Join(nestedRepo, "ansible.cfg")
	writeFixtureFile(t, rootFallbackCfg, 0o644)

	rootOnlyRepo := t.TempDir()
	rootOnlyCfg := filepath.Join(rootOnlyRepo, "ansible.cfg")
	writeFixtureFile(t, rootOnlyCfg, 0o644)
	lintCfg := filepath.Join(rootOnlyRepo, ".ansible-lint")
	writeFixtureFile(t, lintCfg, 0o644)

	tests := []struct {
		name           string
		repo           string
		envAnsibleCfg  string
		configPath     string
		lintConfigPath string
		wantEnv        []string
		wantArgs       []string
	}{
		{
			name:          "preserves pre-set ANSIBLE_CONFIG env",
			repo:          nestedRepo,
			envAnsibleCfg: "/custom/ansible.cfg",
			configPath:    "ansible.cfg",
			wantEnv:       nil,
			wantArgs:      nil,
		},
		{
			name:       "prefers ansible_dir cfg over root config-path",
			repo:       nestedRepo,
			configPath: "ansible.cfg",
			wantEnv:    []string{"ANSIBLE_CONFIG=" + nestedCfg},
			wantArgs:   nil,
		},
		{
			name:           "falls back to config-path and passes lint config",
			repo:           rootOnlyRepo,
			configPath:     "ansible.cfg",
			lintConfigPath: ".ansible-lint",
			wantEnv:        []string{"ANSIBLE_CONFIG=" + rootOnlyCfg},
			wantArgs:       []string{"-c", lintCfg},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANSIBLE_CONFIG", tc.envAnsibleCfg)
			var calls []recordedCall
			err := RunLintAnsible(context.Background(), IaCStepOptions{
				RepoPath:       tc.repo,
				ConfigPath:     tc.configPath,
				LintConfigPath: tc.lintConfigPath,
				Exec:           newExecRecorder(&calls),
			})
			if err != nil {
				t.Fatalf("RunLintAnsible() error = %v", err)
			}
			assertAnsibleLintCall(t, calls, filepath.Join(tc.repo, "ansible"), tc.wantEnv, tc.wantArgs)
		})
	}
}

func assertAnsibleLintCall(t *testing.T, calls []recordedCall, wantDir string, wantEnv, wantArgs []string) {
	t.Helper()
	if len(calls) != 1 {
		t.Fatalf("calls count = %d, want 1", len(calls))
	}
	got := calls[0]
	if got.dir != wantDir || !reflect.DeepEqual(got.env, wantEnv) {
		t.Errorf("call dir/env = (%q, %v), want (%q, %v)", got.dir, got.env, wantDir, wantEnv)
	}
	assertCall(t, got, "ansible-lint", wantArgs)
}

func TestIaCStepsErrorsAndPathHelpers(t *testing.T) {
	t.Run("propagates fmt errors", func(t *testing.T) {
		opts := IaCStepOptions{RepoPath: t.TempDir(), Exec: failingExec("fmt boom")}
		assertErrContains(t, RunFmtTerraform(context.Background(), opts), "fmt boom")
		assertErrContains(t, RunFmtPacker(context.Background(), opts), "fmt boom")
	})

	t.Run("returns nil when no ansible config exists", func(t *testing.T) {
		t.Setenv("ANSIBLE_CONFIG", "")
		if got := resolveAnsibleConfigEnv(t.TempDir(), "ansible", "missing.cfg"); got != nil {
			t.Errorf("resolveAnsibleConfigEnv() = %v, want nil", got)
		}
	})

	t.Run("preserves absolute lint config path", func(t *testing.T) {
		if got := resolvePathRelativeTo("/repo", "/abs/.ansible-lint"); got != "/abs/.ansible-lint" {
			t.Errorf("resolvePathRelativeTo() = %q, want %q", got, "/abs/.ansible-lint")
		}
	})
}
