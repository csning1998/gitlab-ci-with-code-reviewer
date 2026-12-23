package prexec

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRunLintCommit(t *testing.T) {
	repoDir := t.TempDir()
	explicitCfg := filepath.Join(repoDir, "custom-commitlint.cjs")
	writeFixtureFile(t, explicitCfg, 0o644)
	repoCfg := filepath.Join(repoDir, "tools", "ci", "commitlint.config.cjs")
	writeFixtureFile(t, repoCfg, 0o644)
	fallbackCfg := repoCfg
	if _, err := os.Stat("/etc/commitlint/commitlint.config.cjs"); err == nil {
		fallbackCfg = "/etc/commitlint/commitlint.config.cjs"
	}

	tests := []struct {
		name      string
		envBase   string
		envHead   string
		opts      CoreStepOptions
		wantCfg   string
		wantBase  string
		wantHead  string
		wantError string
	}{
		{
			name:     "explicit flags and config path",
			opts:     CoreStepOptions{RepoPath: repoDir, BaseSHA: "aaa111", HeadSHA: "bbb222", CommitlintConfig: explicitCfg},
			wantCfg:  explicitCfg,
			wantBase: "aaa111",
			wantHead: "bbb222",
		},
		{
			name:     "falls back to GitLab env SHAs and default config",
			envBase:  "envbase",
			envHead:  "envhead",
			opts:     CoreStepOptions{RepoPath: repoDir},
			wantCfg:  fallbackCfg,
			wantBase: "envbase",
			wantHead: "envhead",
		},
		{
			name:      "missing base SHA returns error",
			envHead:   "envhead",
			opts:      CoreStepOptions{RepoPath: repoDir},
			wantError: "base-sha is required",
		},
		{
			name:      "missing head SHA returns error",
			envBase:   "envbase",
			opts:      CoreStepOptions{RepoPath: repoDir},
			wantError: "head-sha is required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI_MERGE_REQUEST_DIFF_BASE_SHA", tc.envBase)
			t.Setenv("CI_COMMIT_SHA", tc.envHead)
			var calls []recordedCall
			tc.opts.Exec = newExecRecorder(&calls)
			err := RunLintCommit(context.Background(), tc.opts)
			if tc.wantError != "" {
				assertErrContains(t, err, tc.wantError)
				return
			}
			if err != nil {
				t.Fatalf("RunLintCommit() error = %v", err)
			}
			if len(calls) != 1 {
				t.Fatalf("calls count = %d, want 1", len(calls))
			}
			assertCall(t, calls[0], "commitlint", []string{"--config", tc.wantCfg, "--from", tc.wantBase, "--to", tc.wantHead})
		})
	}
}

func TestRunLintMarkdownAndYAML(t *testing.T) {
	repoDir := t.TempDir()
	tests := []struct {
		name     string
		run      func(opts CoreStepOptions) error
		wantName string
		wantArgs []string
	}{
		{name: "markdown lint runs mdl", run: func(opts CoreStepOptions) error { return RunLintMarkdown(context.Background(), opts) }, wantName: "mdl", wantArgs: []string{"."}},
		{name: "yaml lint runs yamllint", run: func(opts CoreStepOptions) error { return RunLintYAML(context.Background(), opts) }, wantName: "yamllint", wantArgs: []string{"."}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := tc.run(CoreStepOptions{RepoPath: repoDir, Exec: newExecRecorder(&calls)})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(calls) != 1 {
				t.Fatalf("calls count = %d, want 1", len(calls))
			}
			if calls[0].dir != repoDir {
				t.Errorf("call dir = %q, want %q", calls[0].dir, repoDir)
			}
			assertCall(t, calls[0], tc.wantName, tc.wantArgs)
		})
	}
}

func TestRunSecurityGitleaks(t *testing.T) {
	repoDir := t.TempDir()
	tests := []struct {
		name      string
		envBase   string
		envHead   string
		opts      CoreStepOptions
		wantRange string
		wantError string
	}{
		{
			name:      "explicit SHA range",
			opts:      CoreStepOptions{RepoPath: repoDir, BaseSHA: "aaa111", HeadSHA: "bbb222"},
			wantRange: "--log-opts=aaa111..bbb222",
		},
		{
			name:      "GitLab env SHA range",
			envBase:   "envbase",
			envHead:   "envhead",
			opts:      CoreStepOptions{RepoPath: repoDir},
			wantRange: "--log-opts=envbase..envhead",
		},
		{
			name:      "missing base SHA returns error",
			envHead:   "envhead",
			opts:      CoreStepOptions{RepoPath: repoDir},
			wantError: "base-sha is required",
		},
		{
			name:      "missing head SHA returns error",
			envBase:   "envbase",
			opts:      CoreStepOptions{RepoPath: repoDir},
			wantError: "head-sha is required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI_MERGE_REQUEST_DIFF_BASE_SHA", tc.envBase)
			t.Setenv("CI_COMMIT_SHA", tc.envHead)
			var calls []recordedCall
			tc.opts.Exec = newExecRecorder(&calls)
			err := RunSecurityGitleaks(context.Background(), tc.opts)
			if tc.wantError != "" {
				assertErrContains(t, err, tc.wantError)
				return
			}
			if err != nil {
				t.Fatalf("RunSecurityGitleaks() error = %v", err)
			}
			if len(calls) != 1 {
				t.Fatalf("calls count = %d, want 1", len(calls))
			}
			assertCall(t, calls[0], "gitleaks", []string{"detect", tc.wantRange, "--redact", "-v"})
		})
	}
}
