package prexec

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTerraformTestFixture(t *testing.T) string {
	t.Helper()
	repoDir := t.TempDir()
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "modules", "alpha", "tests", "basic.tftest.hcl"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "modules", "alpha", "tests", "extra.tftest.hcl"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "modules", "beta", "unit.tftest.json"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "modules", "alpha", ".terraform", "modules", "dep", "tests", "ignored.tftest.hcl"), 0o644)
	return repoDir
}

func buildTerraformModuleCalls(repoDir, reportDir string, modules ...string) []recordedCall {
	var calls []recordedCall
	for _, mod := range modules {
		modDir := filepath.Join(repoDir, filepath.FromSlash(mod))
		slug := strings.ReplaceAll(mod, "/", "_")
		xmlPath := filepath.Join(reportDir, slug+".xml")
		calls = append(calls,
			recordedCall{dir: modDir, name: "terraform", args: []string{"init", "-backend=false", "-input=false", "-no-color"}},
			recordedCall{dir: modDir, name: "terraform", args: []string{"test", "-no-color", "-junit-xml=" + xmlPath}},
		)
	}
	return calls
}

func TestRunTestTerraform(t *testing.T) {
	ciDir := t.TempDir()
	fixtureRepo := setupTerraformTestFixture(t)
	customReportDir := filepath.Join(t.TempDir(), "nested", "reports")
	noTestsRepo := t.TempDir()
	writeFixtureFile(t, filepath.Join(noTestsRepo, "terraform", "main.tf"), 0o644)

	tests := []struct {
		name       string
		repo       string
		dir        string
		reportDir  string
		ciProjDir  string
		allowEmpty bool
		wantReport string
		wantCalls  []recordedCall
		wantErr    string
		checkMkdir bool
	}{
		{
			name:       "discovers tests parent and direct dirs skipping dot terraform",
			repo:       fixtureRepo,
			dir:        "terraform",
			reportDir:  customReportDir,
			wantReport: customReportDir,
			wantCalls:  buildTerraformModuleCalls(fixtureRepo, customReportDir, "terraform/modules/alpha", "terraform/modules/beta"),
			checkMkdir: true,
		},
		{
			name:       "defaults dir to terraform and report dir to CI_PROJECT_DIR",
			repo:       fixtureRepo,
			ciProjDir:  ciDir,
			wantReport: filepath.Join(ciDir, "reports", "terraform"),
			wantCalls:  buildTerraformModuleCalls(fixtureRepo, filepath.Join(ciDir, "reports", "terraform"), "terraform/modules/alpha", "terraform/modules/beta"),
		},
		{
			name:       "falls back report dir to repo path when CI_PROJECT_DIR unset",
			repo:       fixtureRepo,
			wantReport: filepath.Join(fixtureRepo, "reports", "terraform"),
			wantCalls:  buildTerraformModuleCalls(fixtureRepo, filepath.Join(fixtureRepo, "reports", "terraform"), "terraform/modules/alpha", "terraform/modules/beta"),
		},
		{
			name:       "allows empty when dir is missing",
			repo:       noTestsRepo,
			dir:        "missing",
			allowEmpty: true,
		},
		{
			name:       "allows empty when no test files exist",
			repo:       noTestsRepo,
			dir:        "terraform",
			allowEmpty: true,
		},
		{
			name:    "rejects missing dir when allow empty is false",
			repo:    noTestsRepo,
			dir:     "missing",
			wantErr: "no terraform test",
		},
		{
			name:    "rejects empty suite when allow empty is false",
			repo:    noTestsRepo,
			dir:     "terraform",
			wantErr: "no terraform test",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI_PROJECT_DIR", tc.ciProjDir)
			var calls []recordedCall
			err := RunTestTerraform(context.Background(), TerraformTestOptions{
				RepoPath:   tc.repo,
				Dir:        tc.dir,
				AllowEmpty: tc.allowEmpty,
				ReportDir:  tc.reportDir,
				Exec:       newExecRecorder(&calls),
			})
			assertTerraformTestOutcome(t, err, tc.wantErr, calls, tc.wantCalls, tc.checkMkdir, tc.wantReport)
		})
	}
}

func assertTerraformTestOutcome(t *testing.T, err error, wantErr string, calls, wantCalls []recordedCall, checkMkdir bool, reportDir string) {
	t.Helper()
	if wantErr != "" {
		assertErrContains(t, err, wantErr)
		return
	}
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertCallSequence(t, calls, wantCalls)
	if checkMkdir {
		info, statErr := os.Stat(reportDir)
		if statErr != nil || !info.IsDir() {
			t.Fatalf("reportDir %q not created as directory (err=%v)", reportDir, statErr)
		}
	}
}

func TestRunTestTerraform_ContinuesPastFailures(t *testing.T) {
	repoDir := setupTerraformTestFixture(t)
	reportDir := filepath.Join(t.TempDir(), "reports")
	alphaDir := filepath.Join(repoDir, "terraform", "modules", "alpha")

	tests := []struct {
		name      string
		failCmd   string
		failMsg   string
		wantCalls []recordedCall
		wantErrs  []string
	}{
		{
			name:    "joins test failure and continues to next module",
			failCmd: "test",
			failMsg: "alpha test boom",
			wantCalls: buildTerraformModuleCalls(repoDir, reportDir,
				"terraform/modules/alpha", "terraform/modules/beta"),
			wantErrs: []string{"terraform/modules/alpha", "alpha test boom"},
		},
		{
			name:    "skips test on init failure and continues to next module",
			failCmd: "init",
			failMsg: "alpha init boom",
			wantCalls: append(
				[]recordedCall{{dir: alphaDir, name: "terraform", args: []string{"init", "-backend=false", "-input=false", "-no-color"}}},
				buildTerraformModuleCalls(repoDir, reportDir, "terraform/modules/beta")...,
			),
			wantErrs: []string{"terraform/modules/alpha", "alpha init boom"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunTestTerraform(context.Background(), TerraformTestOptions{
				RepoPath:  repoDir,
				Dir:       "terraform",
				ReportDir: reportDir,
				Exec:      newFailingTerraformExec(newExecRecorder(&calls), alphaDir, tc.failCmd, tc.failMsg),
			})
			for _, want := range tc.wantErrs {
				assertErrContains(t, err, want)
			}
			assertCallSequence(t, calls, tc.wantCalls)
		})
	}
}

func TestRunTestTerraform_CreatesPluginCacheDir(t *testing.T) {
	repoDir := setupTerraformTestFixture(t)
	cacheDir := filepath.Join(t.TempDir(), "nested", "plugins")
	t.Setenv("TF_PLUGIN_CACHE_DIR", cacheDir)

	var calls []recordedCall
	if err := RunTestTerraform(context.Background(), TerraformTestOptions{
		RepoPath:  repoDir,
		Dir:       "terraform",
		ReportDir: filepath.Join(t.TempDir(), "reports"),
		Exec:      newExecRecorder(&calls),
	}); err != nil {
		t.Fatalf("RunTestTerraform() error = %v", err)
	}
	info, err := os.Stat(cacheDir)
	if err != nil || !info.IsDir() {
		t.Fatalf("TF_PLUGIN_CACHE_DIR %q not created as directory (err=%v)", cacheDir, err)
	}

	t.Setenv("TF_PLUGIN_CACHE_DIR", "")
	if err := RunTestTerraform(context.Background(), TerraformTestOptions{
		RepoPath:  repoDir,
		Dir:       "terraform",
		ReportDir: filepath.Join(t.TempDir(), "reports"),
		Exec:      newExecRecorder(&calls),
	}); err != nil {
		t.Fatalf("RunTestTerraform() with empty TF_PLUGIN_CACHE_DIR error = %v", err)
	}
}

func newFailingTerraformExec(rec ExecFunc, targetDir, failSubcmd, msg string) ExecFunc {
	return func(ctx context.Context, dir string, env []string, stdout, stderr io.Writer, name string, args ...string) error {
		if err := rec(ctx, dir, env, stdout, stderr, name, args...); err != nil {
			return err
		}
		if dir == targetDir && len(args) > 0 && args[0] == failSubcmd {
			return errors.New(msg)
		}
		return nil
	}
}
