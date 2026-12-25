package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ci-tools/internal/config"
)

var allSubcommands = []string{
	"prepare-bins",
	"build-reviewer-image",
	"security-trivy-image",
	"security-sonarqube",
	"publish-catalog",
	"lint-commit",
	"lint-markdown",
	"lint-yaml",
	"security-gitleaks",
	"fmt-go",
	"build-go",
	"lint-go",
	"test-go",
	"fmt-terraform",
	"security-checkov-terraform",
	"test-terraform",
	"fmt-packer",
	"lint-ansible",
	"security-checkov-ansible",
	"test-ansible",
	"package-tf-module",
	"fmt-c-cpp",
	"lint-c-cpp",
	"build-c-cpp",
	"fmt-jvm",
	"lint-jvm",
	"build-jvm",
	"test-jvm",
	"fmt-rust",
	"lint-rust",
	"build-rust",
	"test-rust",
	"fmt-python",
	"lint-python",
	"test-python",
	"fmt-csharp",
	"lint-csharp",
	"build-csharp",
	"test-csharp",
	"fmt-typescript",
	"lint-typescript",
	"test-typescript",
}

func writeTestFile(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte("fixture\n"), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestRunSubcommand_DispatchAndErrors(t *testing.T) {
	t.Run("missing subcommand returns error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := runSubcommand(context.Background(), nil, &stdout, &stderr); code != 1 {
			t.Errorf("exit code = %d, want 1", code)
		}
		if !strings.Contains(stderr.String(), "subcommand required") {
			t.Errorf("stderr = %q, want substring %q", stderr.String(), "subcommand required")
		}
	})

	t.Run("unknown subcommand returns error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := runSubcommand(context.Background(), []string{"does-not-exist"}, &stdout, &stderr); code != 1 {
			t.Errorf("exit code = %d, want 1", code)
		}
		if !strings.Contains(stderr.String(), "unknown subcommand") {
			t.Errorf("stderr = %q, want substring %q", stderr.String(), "unknown subcommand")
		}
	})

	for _, sub := range allSubcommands {
		t.Run("recognizes "+sub, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runSubcommand(context.Background(), []string{sub, "--unknown-flag"}, &stdout, &stderr); code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
			if !strings.Contains(stderr.String(), "flag provided but not defined") {
				t.Errorf("%s stderr = %q, want flag parse error", sub, stderr.String())
			}
		})
	}
}

func TestRunSubcommand_EndToEnd(t *testing.T) {
	srcDir, outDir, repoDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(srcDir, "pr-exec"), 0o755)
	writeTestFile(t, filepath.Join(repoDir, "tools", "ci", "Dockerfile"), 0o644)
	writeTestFile(t, filepath.Join(repoDir, "main.tf"), 0o644)

	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{
			name:     "prepare-bins copy",
			args:     []string{"prepare-bins", "--mode=copy", "--src-dir=" + srcDir, "--out-dir=" + outDir, "--bins=pr-exec"},
			wantCode: 0,
		},
		{
			name:     "build-reviewer-image local",
			args:     []string{"build-reviewer-image", "--repo=" + repoDir, "--registry-image="},
			wantCode: 0,
			wantOut:  "Dockerfile",
		},
		{
			name:     "security-trivy-image missing image",
			args:     []string{"security-trivy-image", "--registry-image="},
			wantCode: 1,
			wantErr:  "registry-image is required",
		},
		{
			name:     "publish-catalog bare tag",
			args:     []string{"publish-catalog", "--commit-tag=1.8.9"},
			wantCode: 0,
			wantOut:  "1.8.9",
		},
		{
			name:     "lint-commit missing base-sha",
			args:     []string{"lint-commit", "--repo=" + repoDir},
			wantCode: 1,
			wantErr:  "base-sha is required",
		},
		{
			name:     "security-gitleaks missing head-sha",
			args:     []string{"security-gitleaks", "--repo=" + repoDir, "--base-sha=aaa111"},
			wantCode: 1,
			wantErr:  "head-sha is required",
		},
		{
			name:     "package-tf-module archive only",
			args:     []string{"package-tf-module", "--commit-tag=1.2.3", "--tag-prefix=", "--module-dir=" + repoDir, "--module-name=demo", "--module-system=gitlab", "--out-dir=" + outDir},
			wantCode: 0,
			wantOut:  "demo-gitlab-1.2.3.tgz",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI_MERGE_REQUEST_DIFF_BASE_SHA", "")
			t.Setenv("CI_COMMIT_SHA", "")
			t.Setenv("CI_REGISTRY_IMAGE", "")
			t.Setenv("CI_COMMIT_TAG", "")
			var stdout, stderr bytes.Buffer
			got := runSubcommand(context.Background(), tc.args, &stdout, &stderr)
			if got != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stdout=%q stderr=%q)", got, tc.wantCode, stdout.String(), stderr.String())
			}
			if tc.wantOut != "" && !strings.Contains(stdout.String(), tc.wantOut) {
				t.Errorf("stdout = %q, want substring %q", stdout.String(), tc.wantOut)
			}
			if tc.wantErr != "" && !strings.Contains(stderr.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.wantErr)
			}
		})
	}
}

func assertUsageOmitsSecrets(t *testing.T, out string, secrets, flags []string) {
	t.Helper()
	for _, secret := range secrets {
		if strings.Contains(out, secret) {
			t.Errorf("stderr = %q, must not leak env secret %q", out, secret)
		}
	}
	for _, flagName := range flags {
		if !strings.Contains(out, flagName) {
			t.Errorf("stderr = %q, want usage flag %q", out, flagName)
		}
	}
}

func TestRunImageStep_UsageOmitsEnvSecrets(t *testing.T) {
	const (
		regSecret = "synthetic-registry-password"
		jobSecret = "synthetic-job-token"
	)

	tests := []struct {
		name string
		args []string
	}{
		{name: "build-reviewer-image unknown flag", args: []string{"build-reviewer-image", "--unknown-flag"}},
		{name: "build-reviewer-image help flag", args: []string{"build-reviewer-image", "-h"}},
		{name: "security-trivy-image unknown flag", args: []string{"security-trivy-image", "--unknown-flag"}},
		{name: "security-trivy-image help flag", args: []string{"security-trivy-image", "-h"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI_REGISTRY_PASSWORD", regSecret)
			t.Setenv(config.JobTokenEnvName, jobSecret)
			var stdout, stderr bytes.Buffer
			if code := runSubcommand(context.Background(), tc.args, &stdout, &stderr); code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
			assertUsageOmitsSecrets(t, stderr.String(), []string{regSecret, jobSecret}, []string{"-registry-password", "-job-token"})
		})
	}
}

func TestRunCCppStep_Contract(t *testing.T) {
	emptyDir := t.TempDir()
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{name: "fmt-c-cpp runs cleanly on empty dir", args: []string{"fmt-c-cpp", "--repo=" + emptyDir, "--clang-format-style=file"}, wantCode: 0},
		{name: "lint-c-cpp runs cleanly on empty dir", args: []string{"lint-c-cpp", "--repo=" + emptyDir}, wantCode: 0},
		{name: "build-c-cpp fails without Makefile", args: []string{"build-c-cpp", "--repo=" + emptyDir, "--dir=.", "--target=all"}, wantCode: 1, wantErr: "make:"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, "")
			var stdout, stderr bytes.Buffer
			got := runSubcommand(context.Background(), tc.args, &stdout, &stderr)
			if got != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", got, tc.wantCode, stderr.String())
			}
			if tc.wantErr != "" && !strings.Contains(stderr.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.wantErr)
			}
		})
	}
}

func TestRunJVMStep_Contract(t *testing.T) {
	emptyDir := t.TempDir()
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "fmt-jvm rejects empty cmd", args: []string{"fmt-jvm", "--repo=" + emptyDir}, wantErr: "command is required"},
		{name: "lint-jvm rejects empty cmd", args: []string{"lint-jvm", "--repo=" + emptyDir}, wantErr: "command is required"},
		{name: "build-jvm rejects unsupported tool", args: []string{"build-jvm", "--repo=" + emptyDir, "--build-tool=sbt"}, wantErr: "unsupported build tool"},
		{name: "test-jvm rejects unsupported tool", args: []string{"test-jvm", "--repo=" + emptyDir, "--build-tool=ant"}, wantErr: "unsupported build tool"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := runSubcommand(context.Background(), tc.args, &stdout, &stderr); got != 1 {
				t.Fatalf("exit code = %d, want 1 (stderr=%q)", got, stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.wantErr)
			}
		})
	}
}

func TestRunRustStep_Contract(t *testing.T) {
	emptyDir := t.TempDir()
	tests := []struct {
		name string
		args []string
	}{
		{name: "fmt-rust rejects missing rustup or Cargo.toml", args: []string{"fmt-rust", "--repo=" + emptyDir, "--dir=."}},
		{name: "lint-rust rejects missing rustup or Cargo.toml", args: []string{"lint-rust", "--repo=" + emptyDir, "--dir=.", "--clippy-args=-- -D warnings"}},
		{name: "build-rust rejects missing cargo or Cargo.toml", args: []string{"build-rust", "--repo=" + emptyDir, "--dir=."}},
		{name: "test-rust rejects missing cargo or Cargo.toml", args: []string{"test-rust", "--repo=" + emptyDir, "--dir=."}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", "")
			var stdout, stderr bytes.Buffer
			if got := runSubcommand(context.Background(), tc.args, &stdout, &stderr); got != 1 {
				t.Fatalf("exit code = %d, want 1 (stderr=%q)", got, stderr.String())
			}
			if !strings.Contains(stderr.String(), "Error:") {
				t.Errorf("stderr = %q, want Error prefix", stderr.String())
			}
		})
	}
}

type contractErrorCase struct {
	name    string
	args    []string
	wantErr string
}

func TestRunPythonStep_Contract(t *testing.T) {
	emptyDir := t.TempDir()
	assertContractErrors(t, []contractErrorCase{
		{name: "fmt-python rejects unsupported package manager", args: []string{"fmt-python", "--repo=" + emptyDir, "--package-manager=poetry"}, wantErr: "unsupported package manager"},
		{name: "lint-python rejects unsupported package manager", args: []string{"lint-python", "--repo=" + emptyDir, "--package-manager=poetry"}, wantErr: "unsupported package manager"},
		{name: "test-python rejects unsupported package manager", args: []string{"test-python", "--repo=" + emptyDir, "--package-manager=poetry"}, wantErr: "unsupported package manager"},
	})
}

func TestRunCSharpStep_Contract(t *testing.T) {
	emptyDir := t.TempDir()
	assertContractErrors(t, []contractErrorCase{
		{name: "fmt-csharp fails without dotnet on PATH", args: []string{"fmt-csharp", "--repo=" + emptyDir, "--dir=."}, wantErr: "Error:"},
		{name: "lint-csharp fails without dotnet on PATH", args: []string{"lint-csharp", "--repo=" + emptyDir, "--dir=."}, wantErr: "Error:"},
		{name: "build-csharp fails without dotnet on PATH", args: []string{"build-csharp", "--repo=" + emptyDir, "--dir=.", "--configuration=Release"}, wantErr: "Error:"},
		{name: "test-csharp fails without dotnet on PATH", args: []string{"test-csharp", "--repo=" + emptyDir, "--dir=.", "--configuration=Release"}, wantErr: "Error:"},
	})
}

func TestRunTypeScriptStep_Contract(t *testing.T) {
	emptyDir := t.TempDir()
	assertContractErrors(t, []contractErrorCase{
		{name: "fmt-typescript fails without bun on PATH", args: []string{"fmt-typescript", "--repo=" + emptyDir}, wantErr: "bun:"},
		{name: "lint-typescript rejects unsupported target", args: []string{"lint-typescript", "--repo=" + emptyDir, "--target=mobile"}, wantErr: "unsupported target"},
		{name: "lint-typescript rejects missing target", args: []string{"lint-typescript", "--repo=" + emptyDir}, wantErr: "unsupported target"},
		{name: "lint-typescript rejects unsupported tool", args: []string{"lint-typescript", "--repo=" + emptyDir, "--tool=eslint"}, wantErr: "unsupported tool"},
		{name: "lint-typescript accepts tool and tsconfigs flags", args: []string{"lint-typescript", "--repo=" + emptyDir, "--tool=ngc", "--tsconfigs=tsconfig.app.json,tsconfig.spec.json"}, wantErr: "bun:"},
		{name: "test-typescript fails without bun on PATH", args: []string{"test-typescript", "--repo=" + emptyDir}, wantErr: "bun:"},
	})
}

func TestRunIaCTestStep_Contract(t *testing.T) {
	emptyDir := t.TempDir()
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{
			name:     "test-terraform rejects missing dir when allow-empty is false",
			args:     []string{"test-terraform", "--repo=" + emptyDir, "--dir=missing", "--allow-empty=false"},
			wantCode: 1,
			wantErr:  "no terraform test",
		},
		{
			name:     "test-terraform allows missing dir when allow-empty is true",
			args:     []string{"test-terraform", "--repo=" + emptyDir, "--dir=missing", "--allow-empty=true"},
			wantCode: 0,
		},
		{
			name:     "test-ansible rejects missing dir when allow-empty is false",
			args:     []string{"test-ansible", "--repo=" + emptyDir, "--test-dir=missing", "--allow-empty=false"},
			wantCode: 1,
			wantErr:  "no ansible test",
		},
		{
			name:     "test-ansible allows missing dir when allow-empty is true",
			args:     []string{"test-ansible", "--repo=" + emptyDir, "--test-dir=missing", "--allow-empty=true"},
			wantCode: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANSIBLE_CONFIG", "")
			var stdout, stderr bytes.Buffer
			got := runSubcommand(context.Background(), tc.args, &stdout, &stderr)
			if got != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", got, tc.wantCode, stderr.String())
			}
			if tc.wantErr != "" && !strings.Contains(stderr.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.wantErr)
			}
		})
	}
}

func assertContractErrors(t *testing.T, tests []contractErrorCase) {
	t.Helper()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", "")
			var stdout, stderr bytes.Buffer
			if got := runSubcommand(context.Background(), tc.args, &stdout, &stderr); got != 1 {
				t.Fatalf("exit code = %d, want 1 (stderr=%q)", got, stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want substring %q", stderr.String(), tc.wantErr)
			}
		})
	}
}
