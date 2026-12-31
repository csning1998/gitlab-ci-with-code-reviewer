package prexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	defaultTerraformDir = "terraform"
	terraformCmd        = "terraform"
	tfTestHCLSuffix     = ".tftest.hcl"
	tfTestJSONSuffix    = ".tftest.json"
	tfDotDir            = ".terraform"
	tfTestsDirName      = "tests"
)

// TerraformTestOptions configures the test-terraform subcommand.
type TerraformTestOptions struct {
	RepoPath   string
	Dir        string
	AllowEmpty bool
	ReportDir  string
	Stdout     io.Writer
	Stderr     io.Writer
	Exec       ExecFunc
}

// RunTestTerraform discovers Terraform test modules under Dir and runs init and test for each.
func RunTestTerraform(ctx context.Context, opts TerraformTestOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	rootRel := firstNonEmpty(opts.Dir, defaultTerraformDir)
	scanRoot := resolvePathRelativeTo(resolveAbsPath(repoPath), rootRel)
	stdout := resolveWriter(opts.Stdout)

	modules, err := discoverTerraformTestModules(repoPath, scanRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(modules) == 0 {
		if opts.AllowEmpty {
			_, _ = fmt.Fprintf(stdout, "No Terraform test suites found under %s; skipping.\n", rootRel)
			return nil
		}
		return fmt.Errorf("no terraform test suites found under %s", rootRel)
	}
	if err := ensureTerraformPluginCacheDir(); err != nil {
		return err
	}

	reportDir := resolveTerraformReportDir(repoPath, opts.ReportDir)
	if err := os.MkdirAll(reportDir, 0o755); err != nil {
		return fmt.Errorf("create terraform report directory: %w", err)
	}

	var errs []error
	for _, relMod := range modules {
		if err := runTerraformModuleTest(ctx, opts, repoPath, reportDir, relMod); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func discoverTerraformTestModules(repoPath, scanRoot string) ([]string, error) {
	info, err := os.Stat(scanRoot)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("terraform test path %q is not a directory", scanRoot)
	}

	absRepo := resolveAbsPath(repoPath)
	seen := make(map[string]struct{})
	err = filepath.WalkDir(scanRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == tfDotDir {
				return fs.SkipDir
			}
			return nil
		}
		if !isTerraformTestFile(entry.Name()) {
			return nil
		}
		rel, relErr := filepath.Rel(absRepo, resolveTerraformModuleDir(path))
		if relErr != nil {
			return relErr
		}
		seen[filepath.ToSlash(rel)] = struct{}{}
		return nil
	})
	if err != nil {
		return nil, err
	}

	modules := make([]string, 0, len(seen))
	for mod := range seen {
		modules = append(modules, mod)
	}
	slices.Sort(modules)
	return modules, nil
}

func isTerraformTestFile(name string) bool {
	return strings.HasSuffix(name, tfTestHCLSuffix) || strings.HasSuffix(name, tfTestJSONSuffix)
}

func resolveTerraformModuleDir(testFile string) string {
	dir := filepath.Dir(testFile)
	if filepath.Base(dir) == tfTestsDirName {
		return filepath.Dir(dir)
	}
	return dir
}

func resolveTerraformReportDir(repoPath, reportDir string) string {
	if trimmed := strings.TrimSpace(reportDir); trimmed != "" {
		return resolveAbsPath(trimmed)
	}
	base := resolveAbsPath(repoPath)
	if ciDir := strings.TrimSpace(os.Getenv("CI_PROJECT_DIR")); ciDir != "" {
		base = resolveAbsPath(ciDir)
	}
	return filepath.Join(base, "reports", defaultTerraformDir)
}

func terraformReportSlug(relMod string) string {
	if relMod == "" || relMod == "." {
		return "root"
	}
	return strings.ReplaceAll(relMod, "/", "_")
}

func runTerraformModuleTest(ctx context.Context, opts TerraformTestOptions, repoPath, reportDir, relMod string) error {
	modDir := filepath.Join(repoPath, filepath.FromSlash(relMod))
	xmlPath := filepath.Join(reportDir, terraformReportSlug(relMod)+".xml")
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := execFn(ctx, modDir, nil, stdout, stderr, terraformCmd, "init", "-backend=false", "-input=false", "-no-color"); err != nil {
		return fmt.Errorf("%s: %w", relMod, err)
	}
	if err := execFn(ctx, modDir, nil, stdout, stderr, terraformCmd, "test", "-no-color", "-junit-xml="+xmlPath); err != nil {
		return fmt.Errorf("%s: %w", relMod, err)
	}
	return nil
}
