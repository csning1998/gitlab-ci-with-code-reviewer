package prexec

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ci-tools/internal/config"
)

type recordedCall struct {
	dir  string
	env  []string
	name string
	args []string
}

func newExecRecorder(calls *[]recordedCall) ExecFunc {
	return func(_ context.Context, dir string, extraEnv []string, _, _ io.Writer, name string, args ...string) error {
		*calls = append(*calls, recordedCall{
			dir:  dir,
			env:  append([]string(nil), extraEnv...),
			name: name,
			args: append([]string(nil), args...),
		})
		return nil
	}
}

func writeFixtureFile(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte("fixture\n"), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func assertErrContains(t *testing.T, err error, wantSubstr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want substring %q", wantSubstr)
	}
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Errorf("error = %q, want substring %q", err.Error(), wantSubstr)
	}
}

func assertCall(t *testing.T, got recordedCall, wantName string, wantArgs []string) {
	t.Helper()
	if got.name != wantName || !reflect.DeepEqual(got.args, wantArgs) {
		t.Errorf("call = %s %v, want %s %v", got.name, got.args, wantName, wantArgs)
	}
}

func TestResolveImageTag(t *testing.T) {
	tests := []struct {
		name      string
		commitTag string
		want      string
	}{
		{name: "bare semver tag", commitTag: "1.8.9", want: "1.8.9"},
		{name: "trimmed semver tag", commitTag: " 1.9.0 ", want: "1.9.0"},
		{name: "empty tag uses edge", commitTag: "", want: "edge"},
		{name: "whitespace tag uses edge", commitTag: "   ", want: "edge"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveImageTag(tc.commitTag); got != tc.want {
				t.Errorf("ResolveImageTag(%q) = %q, want %q", tc.commitTag, got, tc.want)
			}
		})
	}
}

func TestRunPrepareBins_Copy(t *testing.T) {
	tests := []struct {
		name     string
		binaries []string
		want     []string
	}{
		{name: "selected binaries", binaries: []string{"pr-exec"}, want: []string{"pr-exec"}},
		{name: "default binaries", binaries: nil, want: DefaultCIBinaries},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srcDir, outDir := t.TempDir(), t.TempDir()
			for _, bin := range tc.want {
				writeFixtureFile(t, filepath.Join(srcDir, bin), 0o755)
			}
			err := RunPrepareBins(context.Background(), PrepareBinsOptions{
				Mode:     "copy",
				SrcDir:   srcDir,
				OutDir:   outDir,
				Binaries: tc.binaries,
			})
			if err != nil {
				t.Fatalf("RunPrepareBins(copy) error = %v", err)
			}
			assertCopiedExecutables(t, outDir, tc.want)
		})
	}
}

func assertCopiedExecutables(t *testing.T, outDir string, bins []string) {
	t.Helper()
	for _, bin := range bins {
		info, err := os.Stat(filepath.Join(outDir, bin))
		if err != nil {
			t.Fatalf("copied binary %s missing: %v", bin, err)
		}
		if info.Mode()&0o111 == 0 {
			t.Errorf("copied binary %s mode = %v, want executable bit set", bin, info.Mode())
		}
	}
}

func TestRunPrepareBins_BuildAndErrors(t *testing.T) {
	t.Run("build mode compiles binary and copies commitlint config", func(t *testing.T) {
		modDir, outDir := t.TempDir(), t.TempDir()
		writeFixtureFile(t, filepath.Join(modDir, "commitlint.config.cjs"), 0o644)

		var calls []recordedCall
		err := RunPrepareBins(context.Background(), PrepareBinsOptions{
			Mode:        "build",
			GoModuleDir: modDir,
			OutDir:      outDir,
			Binaries:    []string{"pr-exec"},
			Exec:        newExecRecorder(&calls),
		})
		if err != nil {
			t.Fatalf("RunPrepareBins(build) error = %v", err)
		}
		wantArgs := []string{"build", "-trimpath", "-ldflags=-s -w", "-o", filepath.Join(outDir, "pr-exec"), "./cmd/pr-exec"}
		if len(calls) != 1 {
			t.Fatalf("calls count = %d, want 1", len(calls))
		}
		assertCall(t, calls[0], "go", wantArgs)
		if _, statErr := os.Stat(filepath.Join(outDir, "commitlint.config.cjs")); statErr != nil {
			t.Fatalf("commitlint.config.cjs not copied: %v", statErr)
		}
	})

	errCases := []struct {
		name string
		opts PrepareBinsOptions
		want string
	}{
		{name: "empty out-dir", opts: PrepareBinsOptions{Mode: "copy"}, want: "out-dir is required"},
		{name: "unsupported mode", opts: PrepareBinsOptions{Mode: "archive", OutDir: t.TempDir()}, want: "copy or build"},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			assertErrContains(t, RunPrepareBins(context.Background(), tc.opts), tc.want)
		})
	}
}

func TestRunBuildReviewerImage(t *testing.T) {
	t.Run("local mode checks Dockerfile presence", func(t *testing.T) {
		repoDir := t.TempDir()
		writeFixtureFile(t, filepath.Join(repoDir, "tools", "ci", "Dockerfile"), 0o644)
		var stdout bytes.Buffer
		if err := RunBuildReviewerImage(context.Background(), ImageStepOptions{RepoPath: repoDir, Stdout: &stdout}); err != nil {
			t.Fatalf("RunBuildReviewerImage(local) error = %v", err)
		}
	})

	t.Run("local mode reports missing Dockerfile", func(t *testing.T) {
		err := RunBuildReviewerImage(context.Background(), ImageStepOptions{RepoPath: t.TempDir()})
		assertErrContains(t, err, "Dockerfile")
	})

	buildCases := []struct {
		name      string
		commitTag string
		wantRef   string
	}{
		{name: "release tag builds and pushes versioned image", commitTag: "1.8.9", wantRef: "registry.gitlab.com/lab/reviewer:1.8.9"},
		{name: "empty tag builds and pushes edge image", commitTag: "", wantRef: "registry.gitlab.com/lab/reviewer:edge"},
	}

	for _, tc := range buildCases {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunBuildReviewerImage(context.Background(), ImageStepOptions{
				RepoPath:         t.TempDir(),
				Registry:         "registry.gitlab.com",
				RegistryUser:     "gitlab-ci-token",
				RegistryPassword: "secret",
				RegistryImage:    "registry.gitlab.com/lab/reviewer",
				CommitTag:        tc.commitTag,
				JobToken:         "job-tok",
				Exec:             newExecRecorder(&calls),
			})
			if err != nil {
				t.Fatalf("RunBuildReviewerImage(buildah) error = %v", err)
			}
			assertBuildahCalls(t, calls, "registry.gitlab.com/lab/reviewer", tc.wantRef)
		})
	}
}

func assertBuildahCalls(t *testing.T, calls []recordedCall, image, wantRef string) {
	t.Helper()
	assertBuildahCallsWithSecrets(t, calls, image, wantRef, "secret", "job-tok")
}

func assertBuildahCallsWithSecrets(t *testing.T, calls []recordedCall, image, wantRef, wantPass, wantJobToken string) {
	t.Helper()
	if len(calls) != 4 {
		t.Fatalf("calls = %+v, want 4 buildah calls", calls)
	}
	assertCall(t, calls[0], "buildah", []string{"login", "-u", "gitlab-ci-token", "-p", wantPass, "registry.gitlab.com"})
	assertCall(t, calls[1], "buildah", []string{"build", "--build-arg", "CI_JOB_TOKEN=" + wantJobToken, "-t", image + ":build", "-f", "tools/ci/Dockerfile", "tools/ci"})
	assertCall(t, calls[2], "buildah", []string{"tag", image + ":build", wantRef})
	assertCall(t, calls[3], "buildah", []string{"push", wantRef})
}

func TestRunBuildReviewerImage_SecretFallbacks(t *testing.T) {
	tests := []struct {
		name     string
		optPass  string
		optToken string
		wantPass string
		wantTok  string
	}{
		{name: "falls back to env secrets when omitted", wantPass: "env-reg-pass", wantTok: "env-job-tok"},
		{name: "explicit options override env secrets", optPass: "opt-reg-pass", optToken: "opt-job-tok", wantPass: "opt-reg-pass", wantTok: "opt-job-tok"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI_REGISTRY_PASSWORD", "env-reg-pass")
			t.Setenv(config.JobTokenEnvName, "env-job-tok")
			var calls []recordedCall
			err := RunBuildReviewerImage(context.Background(), ImageStepOptions{
				RepoPath:         t.TempDir(),
				Registry:         "registry.gitlab.com",
				RegistryUser:     "gitlab-ci-token",
				RegistryPassword: tc.optPass,
				RegistryImage:    "registry.gitlab.com/lab/reviewer",
				JobToken:         tc.optToken,
				Exec:             newExecRecorder(&calls),
			})
			if err != nil {
				t.Fatalf("RunBuildReviewerImage() error = %v", err)
			}
			assertBuildahCallsWithSecrets(t, calls, "registry.gitlab.com/lab/reviewer", "registry.gitlab.com/lab/reviewer:edge", tc.wantPass, tc.wantTok)
		})
	}
}

func TestRunSecurityTrivyImage(t *testing.T) {
	tests := []struct {
		name      string
		image     string
		commitTag string
		wantRef   string
		wantErr   string
	}{
		{name: "versioned tag", image: "registry.gitlab.com/lab/reviewer", commitTag: "1.8.9", wantRef: "registry.gitlab.com/lab/reviewer:1.8.9"},
		{name: "default edge tag", image: "registry.gitlab.com/lab/reviewer", commitTag: "", wantRef: "registry.gitlab.com/lab/reviewer:edge"},
		{name: "missing image", image: "", commitTag: "1.8.9", wantErr: "registry-image is required"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			err := RunSecurityTrivyImage(context.Background(), ImageStepOptions{
				RegistryImage: tc.image,
				CommitTag:     tc.commitTag,
				Exec:          newExecRecorder(&calls),
			})
			if tc.wantErr != "" {
				assertErrContains(t, err, tc.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("RunSecurityTrivyImage() error = %v", err)
			}
			if len(calls) != 1 {
				t.Fatalf("calls count = %d, want 1", len(calls))
			}
			assertCall(t, calls[0], "trivy", []string{"image", "--exit-code", "1", "--severity", "CRITICAL,HIGH", tc.wantRef})
		})
	}
}

func TestRunSecuritySonarQube(t *testing.T) {
	repoDir := t.TempDir()
	covFile := filepath.Join(repoDir, "coverage.out")
	relCovPath := filepath.Join("tools", "ci", "coverage.out")
	writeFixtureFile(t, covFile, 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, relCovPath), 0o644)

	tests := []struct {
		name       string
		envKey     string
		envSlug    string
		projectKey string
		covPath    string
		wantKey    string
		wantCov    bool
	}{
		{name: "explicit key and existing absolute coverage", projectKey: "explicit-key", covPath: covFile, wantKey: "explicit-key", wantCov: true},
		{name: "relative coverage path resolved under repoPath", projectKey: "explicit-key", covPath: relCovPath, wantKey: "explicit-key", wantCov: true},
		{name: "missing relative coverage omits property", projectKey: "explicit-key", covPath: filepath.Join("tools", "ci", "missing.out"), wantKey: "explicit-key", wantCov: false},
		{name: "missing coverage omits property", projectKey: "explicit-key", covPath: filepath.Join(repoDir, "missing.out"), wantKey: "explicit-key", wantCov: false},
		{name: "falls back to SONAR_PROJECT_KEY", envKey: "env-sonar-key", envSlug: "slug-key", wantKey: "env-sonar-key", wantCov: false},
		{name: "falls back to CI_PROJECT_PATH_SLUG", envSlug: "slug-key", wantKey: "slug-key", wantCov: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SONAR_PROJECT_KEY", tc.envKey)
			t.Setenv("CI_PROJECT_PATH_SLUG", tc.envSlug)
			var calls []recordedCall
			err := RunSecuritySonarQube(context.Background(), SonarOptions{
				RepoPath:     repoDir,
				HostURL:      "http://127.0.0.1:19000",
				Token:        "tok",
				ProjectKey:   tc.projectKey,
				CoveragePath: tc.covPath,
				Exec:         newExecRecorder(&calls),
			})
			if err != nil {
				t.Fatalf("RunSecuritySonarQube() error = %v", err)
			}
			assertSonarArgs(t, calls, tc.wantKey, tc.covPath, tc.wantCov)
		})
	}
}

func assertSonarArgs(t *testing.T, calls []recordedCall, wantKey, covPath string, wantCov bool) {
	t.Helper()
	if len(calls) != 1 || calls[0].name != "sonar-scanner" {
		t.Fatalf("calls = %+v, want 1 sonar-scanner call", calls)
	}
	joined := strings.Join(calls[0].args, " ")
	for _, want := range []string{
		"-Dsonar.host.url=http://127.0.0.1:19000",
		"-Dsonar.token=tok",
		"-Dsonar.projectKey=" + wantKey,
		"-Dsonar.qualitygate.wait=true",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args = %q, want substring %q", joined, want)
		}
	}
	hasCov := strings.Contains(joined, "-Dsonar.go.coverage.reportPaths="+covPath)
	if hasCov != wantCov {
		t.Errorf("hasCoverage = %v, want %v (args = %q)", hasCov, wantCov, joined)
	}
}

func TestRunPublishCatalog(t *testing.T) {
	tests := []struct {
		name      string
		commitTag string
		wantOut   string
		wantErr   string
	}{
		{name: "bare release tag logs publication", commitTag: "1.8.9", wantOut: "1.8.9"},
		{name: "empty tag returns error", commitTag: "", wantErr: "commit tag is required"},
		{name: "whitespace tag returns error", commitTag: "   ", wantErr: "commit tag is required"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			err := RunPublishCatalog(tc.commitTag, &stdout)
			if tc.wantErr != "" {
				assertErrContains(t, err, tc.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("RunPublishCatalog(%q) error = %v", tc.commitTag, err)
			}
			if !strings.Contains(stdout.String(), tc.wantOut) {
				t.Errorf("stdout = %q, want substring %q", stdout.String(), tc.wantOut)
			}
		})
	}
}

func TestPipelineStepsErrors(t *testing.T) {
	t.Run("copy mode reports missing source binary", func(t *testing.T) {
		err := RunPrepareBins(context.Background(), PrepareBinsOptions{
			Mode:     "copy",
			SrcDir:   t.TempDir(),
			OutDir:   t.TempDir(),
			Binaries: []string{"missing-bin"},
		})
		assertErrContains(t, err, "missing-bin")
	})

	t.Run("build mode and buildah push propagate exec error", func(t *testing.T) {
		fail := func(_ context.Context, _ string, _ []string, _, _ io.Writer, _ string, _ ...string) error {
			return errors.New("exec boom")
		}
		errBuild := RunPrepareBins(context.Background(), PrepareBinsOptions{
			Mode:        "build",
			GoModuleDir: t.TempDir(),
			OutDir:      t.TempDir(),
			Binaries:    []string{"pr-exec"},
			Exec:        fail,
		})
		assertErrContains(t, errBuild, "exec boom")

		errImage := RunBuildReviewerImage(context.Background(), ImageStepOptions{
			RepoPath:      t.TempDir(),
			RegistryImage: "registry.gitlab.com/lab/reviewer",
			Exec:          fail,
		})
		assertErrContains(t, errImage, "exec boom")
	})
}
