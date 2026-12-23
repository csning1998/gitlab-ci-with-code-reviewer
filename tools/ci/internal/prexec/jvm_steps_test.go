package prexec

import (
	"context"
	"path/filepath"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/fmtpush"
)

func TestRunFmtAndLintJVM(t *testing.T) {
	repoDir := t.TempDir()
	workDir := filepath.Join(repoDir, "service")
	const (
		branch    = "refactor/jvm"
		remoteURL = "https://gitlab.example/g/p.git"
		token     = "job-tok"
		fmtMsg    = "style: jvm format"
	)

	tests := []struct {
		name      string
		isFmt     bool
		cmd       string
		wantCalls []recordedCall
		wantErr   string
	}{
		{
			name:      "fmt runs compound shell command and pushes",
			isFmt:     true,
			cmd:       "mvn -B spotless:apply && echo done",
			wantCalls: []recordedCall{{dir: workDir, name: "sh", args: []string{"-c", "mvn -B spotless:apply && echo done"}}},
		},
		{
			name:    "fmt rejects empty command",
			isFmt:   true,
			wantErr: "command is required",
		},
		{
			name:      "lint runs shell command inside dir",
			cmd:       "./gradlew ktlintCheck",
			wantCalls: []recordedCall{{dir: workDir, name: "sh", args: []string{"-c", "./gradlew ktlintCheck"}}},
		},
		{
			name:    "lint rejects empty command",
			wantErr: "command is required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.JobTokenEnvName, token)
			var calls []recordedCall
			var pushes []recordedPush
			opts := JVMStepOptions{
				RepoPath:     repoDir,
				Dir:          "service",
				Cmd:          tc.cmd,
				SourceBranch: branch,
				RemoteURL:    remoteURL,
				Exec:         newExecRecorder(&calls),
				Push:         newPushRecorder(&pushes),
			}
			err := invokeJVMFmtOrLint(tc.isFmt, opts)
			assertFmtCCppResult(t, err, tc.wantErr, calls, tc.wantCalls)
			if tc.isFmt && tc.wantErr == "" {
				assertFmtPythonPush(t, pushes, recordedPush{
					repoPath:  repoDir,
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

func invokeJVMFmtOrLint(isFmt bool, opts JVMStepOptions) error {
	if isFmt {
		return RunFmtJVM(context.Background(), opts)
	}
	return RunLintJVM(context.Background(), opts)
}

func TestRunBuildAndTestJVM(t *testing.T) {
	wrapperRepo := t.TempDir()
	writeFixtureFile(t, filepath.Join(wrapperRepo, "app", "gradlew"), 0o755)

	nonExecRepo := t.TempDir()
	writeFixtureFile(t, filepath.Join(nonExecRepo, "app", "gradlew"), 0o644)

	bareRepo := t.TempDir()
	const (
		gradleTool = "gradle"
		mavenTool  = "maven"
		mavenCmd   = "mvn"
	)

	tests := []struct {
		name      string
		repo      string
		dir       string
		tool      string
		isTest    bool
		wantCalls []recordedCall
		wantErr   string
	}{
		{
			name:      "default build uses maven package",
			repo:      bareRepo,
			wantCalls: []recordedCall{{dir: bareRepo, name: mavenCmd, args: []string{"-B", "-DskipTests", "package"}}},
		},
		{
			name:      "maven test runs mvn test",
			repo:      bareRepo,
			tool:      mavenTool,
			isTest:    true,
			wantCalls: []recordedCall{{dir: bareRepo, name: mavenCmd, args: []string{"-B", "test"}}},
		},
		{
			name:      "gradle build prefers executable gradlew",
			repo:      wrapperRepo,
			dir:       "app",
			tool:      gradleTool,
			wantCalls: []recordedCall{{dir: filepath.Join(wrapperRepo, "app"), name: "./gradlew", args: []string{"assemble"}}},
		},
		{
			name:      "gradle test falls back when gradlew is not executable",
			repo:      nonExecRepo,
			dir:       "app",
			tool:      gradleTool,
			isTest:    true,
			wantCalls: []recordedCall{{dir: filepath.Join(nonExecRepo, "app"), name: gradleTool, args: []string{"test"}}},
		},
		{
			name:    "rejects unsupported build tool",
			repo:    bareRepo,
			tool:    "sbt",
			wantErr: "unsupported build tool",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []recordedCall
			opts := JVMStepOptions{RepoPath: tc.repo, Dir: tc.dir, BuildTool: tc.tool, Exec: newExecRecorder(&calls)}
			err := invokeJVMBuildOrTest(tc.isTest, opts)
			assertFmtCCppResult(t, err, tc.wantErr, calls, tc.wantCalls)
		})
	}
}

func invokeJVMBuildOrTest(isTest bool, opts JVMStepOptions) error {
	if isTest {
		return RunTestJVM(context.Background(), opts)
	}
	return RunBuildJVM(context.Background(), opts)
}

func TestJVMSteps_PropagatesExecErrors(t *testing.T) {
	opts := JVMStepOptions{
		RepoPath: t.TempDir(),
		Cmd:      "mvn -B verify",
		Exec:     failingExec("jvm boom"),
	}
	assertErrContains(t, RunFmtJVM(context.Background(), opts), "jvm boom")
	assertErrContains(t, RunLintJVM(context.Background(), opts), "jvm boom")
	assertErrContains(t, RunBuildJVM(context.Background(), opts), "jvm boom")
	assertErrContains(t, RunTestJVM(context.Background(), opts), "jvm boom")
}
