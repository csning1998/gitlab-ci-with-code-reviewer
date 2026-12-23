package prexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	jvmToolMaven    = "maven"
	jvmToolGradle   = "gradle"
	jvmFmtCommitMsg = "style: jvm format"
	jvmGradlewRel   = "./gradlew"
)

// JVMStepOptions configures JVM formatting, linting, build, and test subcommands.
type JVMStepOptions struct {
	RepoPath     string
	Dir          string
	BuildTool    string
	Cmd          string
	SourceBranch string
	RemoteURL    string
	Stdout       io.Writer
	Stderr       io.Writer
	Exec         ExecFunc
	Push         PushFunc
}

// RunFmtJVM runs Cmd via sh -c inside Dir and pushes formatting changes when configured.
func RunFmtJVM(ctx context.Context, opts JVMStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	if err := runJVMShellCommand(ctx, repoPath, opts); err != nil {
		return err
	}
	return pushFormattingIfConfigured(repoPath, jvmFmtCommitMsg, opts.SourceBranch, opts.RemoteURL, resolveWriter(opts.Stdout), opts.Push)
}

// RunLintJVM runs Cmd via sh -c inside Dir.
func RunLintJVM(ctx context.Context, opts JVMStepOptions) error {
	return runJVMShellCommand(ctx, resolveRepoPath(opts.RepoPath), opts)
}

// RunBuildJVM builds a Maven or Gradle project inside Dir.
func RunBuildJVM(ctx context.Context, opts JVMStepOptions) error {
	return runJVMTask(ctx, opts, "assemble", []string{"-B", "-DskipTests", "package"})
}

// RunTestJVM tests a Maven or Gradle project inside Dir.
func RunTestJVM(ctx context.Context, opts JVMStepOptions) error {
	return runJVMTask(ctx, opts, "test", []string{"-B", "test"})
}

func runJVMShellCommand(ctx context.Context, repoPath string, opts JVMStepOptions) error {
	cmd := strings.TrimSpace(opts.Cmd)
	if cmd == "" {
		return errors.New("jvm command is required")
	}
	workDir := filepath.Join(repoPath, firstNonEmpty(opts.Dir, "."))
	return resolveExec(opts.Exec)(ctx, workDir, nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr), "sh", "-c", cmd)
}

func runJVMTask(ctx context.Context, opts JVMStepOptions, gradleTask string, mavenArgs []string) error {
	tool, err := resolveJVMBuildTool(opts.BuildTool)
	if err != nil {
		return err
	}
	workDir := filepath.Join(resolveRepoPath(opts.RepoPath), firstNonEmpty(opts.Dir, "."))
	name, args := "mvn", mavenArgs
	if tool == jvmToolGradle {
		name, args = resolveGradleCommand(workDir), []string{gradleTask}
	}
	return resolveExec(opts.Exec)(ctx, workDir, nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr), name, args...)
}

func resolveJVMBuildTool(raw string) (string, error) {
	tool := firstNonEmpty(raw, jvmToolMaven)
	if tool != jvmToolMaven && tool != jvmToolGradle {
		return "", fmt.Errorf("unsupported build tool %q: want maven or gradle", tool)
	}
	return tool, nil
}

func resolveGradleCommand(workDir string) string {
	if isExecutableFile(filepath.Join(workDir, "gradlew")) {
		return jvmGradlewRel
	}
	return jvmToolGradle
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}
