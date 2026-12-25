package prexec

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const defaultAnsibleDir = "ansible"

// IaCStepOptions configures Terraform, Packer, and Ansible pipeline subcommands.
type IaCStepOptions struct {
	RepoPath       string
	Dir            string
	ConfigPath     string
	LintConfigPath string
	CheckovSkip    string
	SourceBranch   string
	RemoteURL      string
	Stdout         io.Writer
	Stderr         io.Writer
	Exec           ExecFunc
	Push           PushFunc
}

// RunFmtTerraform formats Terraform files recursively and pushes changes when configured.
func RunFmtTerraform(ctx context.Context, opts IaCStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := resolveExec(opts.Exec)(ctx, repoPath, nil, stdout, stderr, "terraform", "fmt", "-recursive"); err != nil {
		return err
	}
	return pushFormattingIfConfigured(repoPath, "style: terraform fmt", opts.SourceBranch, opts.RemoteURL, stdout, opts.Push)
}

// RunSecurityCheckovTerraform scans Dir with Checkov using the terraform framework.
func RunSecurityCheckovTerraform(ctx context.Context, opts IaCStepOptions) error {
	dir := firstNonEmpty(opts.Dir, "terraform/")
	args := []string{"--directory", dir, "--framework", "terraform", "--compact", "--quiet"}
	if skip := strings.TrimSpace(opts.CheckovSkip); skip != "" {
		args = append(args, "--skip-check", skip)
	}
	return resolveExec(opts.Exec)(ctx, resolveRepoPath(opts.RepoPath), nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr), "checkov", args...)
}

// RunFmtPacker formats Packer files under Dir recursively and pushes changes when configured.
func RunFmtPacker(ctx context.Context, opts IaCStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	dir := firstNonEmpty(opts.Dir, "packer/")
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := resolveExec(opts.Exec)(ctx, repoPath, nil, stdout, stderr, "packer", "fmt", "-recursive", dir); err != nil {
		return err
	}
	return pushFormattingIfConfigured(repoPath, "style: packer fmt", opts.SourceBranch, opts.RemoteURL, stdout, opts.Push)
}

// RunLintAnsible runs ansible-lint inside Dir with ANSIBLE_CONFIG resolution for runner checkouts.
func RunLintAnsible(ctx context.Context, opts IaCStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	dir := firstNonEmpty(opts.Dir, defaultAnsibleDir)
	workDir := filepath.Join(repoPath, dir)
	extraEnv := resolveAnsibleConfigEnv(repoPath, dir, opts.ConfigPath)
	var args []string
	if lintCfg := strings.TrimSpace(opts.LintConfigPath); lintCfg != "" {
		absRepo := resolveAbsPath(repoPath)
		args = []string{"-c", resolvePathRelativeTo(absRepo, lintCfg)}
	}
	return resolveExec(opts.Exec)(ctx, workDir, extraEnv, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr), "ansible-lint", args...)
}

// RunSecurityCheckovAnsible scans Dir with Checkov using the ansible framework and --soft-fail.
func RunSecurityCheckovAnsible(ctx context.Context, opts IaCStepOptions) error {
	dir := firstNonEmpty(opts.Dir, defaultAnsibleDir)
	return resolveExec(opts.Exec)(ctx, resolveRepoPath(opts.RepoPath), nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		"checkov", "--directory", dir, "--framework", defaultAnsibleDir, "--compact", "--quiet", "--soft-fail")
}

func resolveAnsibleConfigEnv(repoPath, dir, configPath string) []string {
	if strings.TrimSpace(os.Getenv("ANSIBLE_CONFIG")) != "" {
		return nil
	}
	absRepo := resolveAbsPath(repoPath)
	nested := filepath.Join(resolvePathRelativeTo(absRepo, dir), "ansible.cfg")
	if fileExists(nested) {
		return []string{"ANSIBLE_CONFIG=" + nested}
	}
	if trimmed := strings.TrimSpace(configPath); trimmed != "" {
		candidate := resolvePathRelativeTo(absRepo, trimmed)
		if fileExists(candidate) {
			return []string{"ANSIBLE_CONFIG=" + candidate}
		}
	}
	return nil
}

func resolveAbsPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

func resolvePathRelativeTo(base, target string) string {
	if filepath.IsAbs(target) {
		return target
	}
	return filepath.Join(base, target)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
