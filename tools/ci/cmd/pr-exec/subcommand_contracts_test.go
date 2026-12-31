package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"ci-tools/internal/config"
)

type contractErrorCase struct {
	name    string
	args    []string
	wantErr string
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
			name:     "validate-terraform rejects missing dir when allow-empty is false",
			args:     []string{"validate-terraform", "--repo=" + emptyDir, "--dir=missing", "--allow-empty=false"},
			wantCode: 1,
			wantErr:  "no terraform layer",
		},
		{
			name:     "validate-terraform allows missing dir when allow-empty is true",
			args:     []string{"validate-terraform", "--repo=" + emptyDir, "--dir=missing", "--allow-empty=true"},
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
