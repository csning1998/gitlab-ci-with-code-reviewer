package prexec

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func setupTerraformValidateFixture(t *testing.T) string {
	t.Helper()
	repoDir := t.TempDir()
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "layers", "alpha", "main.tf"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "layers", "beta", "versions.tf"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "layers", "alpha", "tests", "mock.tf"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "layers", "alpha", ".terraform", "modules", "dep", "main.tf"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "terraform", "layers", "empty", "README.md"), 0o644)
	return repoDir
}

func buildTerraformValidateCalls(repoDir string, layers ...string) []recordedCall {
	var calls []recordedCall
	for _, layer := range layers {
		layerDir := filepath.Join(repoDir, filepath.FromSlash(layer))
		calls = append(calls,
			recordedCall{dir: layerDir, name: "terraform", args: []string{"init", "-backend=false", "-input=false", "-no-color"}},
			recordedCall{dir: layerDir, name: "terraform", args: []string{"validate", "-no-color"}},
		)
	}
	return calls
}

func TestRunValidateTerraform(t *testing.T) {
	fixtureRepo := setupTerraformValidateFixture(t)
	emptyRepo := t.TempDir()
	writeFixtureFile(t, filepath.Join(emptyRepo, "terraform", "layers", "README.md"), 0o644)

	tests := []struct {
		name       string
		repo       string
		dir        string
		allowEmpty bool
		wantCalls  []recordedCall
		wantErr    string
	}{
		{
			name:      "discovers layer dirs skipping dot terraform and tests",
			repo:      fixtureRepo,
			dir:       "terraform/layers",
			wantCalls: buildTerraformValidateCalls(fixtureRepo, "terraform/layers/alpha", "terraform/layers/beta"),
		},
		{
			name:      "defaults dir to terraform/layers",
			repo:      fixtureRepo,
			wantCalls: buildTerraformValidateCalls(fixtureRepo, "terraform/layers/alpha", "terraform/layers/beta"),
		},
		{
			name:       "allows empty when dir is missing",
			repo:       emptyRepo,
			dir:        "missing",
			allowEmpty: true,
		},
		{
			name:       "allows empty when no tf files exist",
			repo:       emptyRepo,
			dir:        "terraform/layers",
			allowEmpty: true,
		},
		{
			name:    "rejects missing dir when allow empty is false",
			repo:    emptyRepo,
			dir:     "missing",
			wantErr: "no terraform layer",
		},
		{
			name:    "rejects empty dir when allow empty is false",
			repo:    emptyRepo,
			dir:     "terraform/layers",
			wantErr: "no terraform layer",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunValidateTerraform(context.Background(), TerraformValidateOptions{
				RepoPath:   tc.repo,
				Dir:        tc.dir,
				AllowEmpty: tc.allowEmpty,
				Exec:       newExecRecorder(&calls),
			})
			if tc.wantErr != "" {
				assertErrContains(t, err, tc.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertCallSequence(t, calls, tc.wantCalls)
		})
	}
}

func TestRunValidateTerraform_ContinuesPastFailures(t *testing.T) {
	repoDir := setupTerraformValidateFixture(t)
	alphaDir := filepath.Join(repoDir, "terraform", "layers", "alpha")

	tests := []struct {
		name      string
		failCmd   string
		failMsg   string
		wantCalls []recordedCall
		wantErrs  []string
	}{
		{
			name:    "joins validate failure and continues to next layer",
			failCmd: "validate",
			failMsg: "alpha validate boom",
			wantCalls: buildTerraformValidateCalls(repoDir,
				"terraform/layers/alpha", "terraform/layers/beta"),
			wantErrs: []string{"terraform/layers/alpha", "alpha validate boom"},
		},
		{
			name:    "skips validate on init failure and continues to next layer",
			failCmd: "init",
			failMsg: "alpha init boom",
			wantCalls: append(
				[]recordedCall{{dir: alphaDir, name: "terraform", args: []string{"init", "-backend=false", "-input=false", "-no-color"}}},
				buildTerraformValidateCalls(repoDir, "terraform/layers/beta")...,
			),
			wantErrs: []string{"terraform/layers/alpha", "alpha init boom"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunValidateTerraform(context.Background(), TerraformValidateOptions{
				RepoPath: repoDir,
				Dir:      "terraform/layers",
				Exec:     newFailingTerraformExec(newExecRecorder(&calls), alphaDir, tc.failCmd, tc.failMsg),
			})
			for _, want := range tc.wantErrs {
				assertErrContains(t, err, want)
			}
			assertCallSequence(t, calls, tc.wantCalls)
		})
	}
}

func TestRunValidateTerraform_CreatesPluginCacheDir(t *testing.T) {
	repoDir := setupTerraformValidateFixture(t)
	cacheDir := filepath.Join(t.TempDir(), "nested", "plugins")
	t.Setenv("TF_PLUGIN_CACHE_DIR", cacheDir)

	var calls []recordedCall
	if err := RunValidateTerraform(context.Background(), TerraformValidateOptions{
		RepoPath: repoDir,
		Dir:      "terraform/layers",
		Exec:     newExecRecorder(&calls),
	}); err != nil {
		t.Fatalf("RunValidateTerraform() error = %v", err)
	}
	info, err := os.Stat(cacheDir)
	if err != nil || !info.IsDir() {
		t.Fatalf("TF_PLUGIN_CACHE_DIR %q not created as directory (err=%v)", cacheDir, err)
	}

	t.Setenv("TF_PLUGIN_CACHE_DIR", "")
	if err := RunValidateTerraform(context.Background(), TerraformValidateOptions{
		RepoPath: repoDir,
		Dir:      "terraform/layers",
		Exec:     newExecRecorder(&calls),
	}); err != nil {
		t.Fatalf("RunValidateTerraform() with empty TF_PLUGIN_CACHE_DIR error = %v", err)
	}
}
