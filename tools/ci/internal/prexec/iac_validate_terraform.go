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
	defaultTerraformValidateDir = "terraform/layers"
	tfFileSuffix                = ".tf"
)

// TerraformValidateOptions configures the validate-terraform subcommand.
type TerraformValidateOptions struct {
	RepoPath   string
	Dir        string
	AllowEmpty bool
	Stdout     io.Writer
	Stderr     io.Writer
	Exec       ExecFunc
}

// RunValidateTerraform discovers Terraform layer directories under Dir and runs init and validate for each.
func RunValidateTerraform(ctx context.Context, opts TerraformValidateOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	rootRel := firstNonEmpty(opts.Dir, defaultTerraformValidateDir)
	scanRoot := resolvePathRelativeTo(resolveAbsPath(repoPath), rootRel)
	stdout := resolveWriter(opts.Stdout)

	layers, err := discoverTerraformDirs(repoPath, scanRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(layers) == 0 {
		if opts.AllowEmpty {
			_, _ = fmt.Fprintf(stdout, "No Terraform layer directories found under %s; skipping.\n", rootRel)
			return nil
		}
		return fmt.Errorf("no terraform layer directories found under %s", rootRel)
	}
	if err := ensureTerraformPluginCacheDir(); err != nil {
		return err
	}

	var errs []error
	for _, relLayer := range layers {
		if err := runTerraformLayerValidate(ctx, opts, repoPath, relLayer); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func discoverTerraformDirs(repoPath, scanRoot string) ([]string, error) {
	info, err := os.Stat(scanRoot)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("terraform validate path %q is not a directory", scanRoot)
	}

	absRepo := resolveAbsPath(repoPath)
	seen := make(map[string]struct{})
	err = filepath.WalkDir(scanRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		return visitTerraformDir(absRepo, path, entry, walkErr, seen)
	})
	if err != nil {
		return nil, err
	}

	dirs := make([]string, 0, len(seen))
	for dir := range seen {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	return dirs, nil
}

func visitTerraformDir(absRepo, path string, entry fs.DirEntry, walkErr error, seen map[string]struct{}) error {
	if walkErr != nil {
		return walkErr
	}
	if entry.IsDir() {
		if entry.Name() == tfDotDir || entry.Name() == tfTestsDirName {
			return fs.SkipDir
		}
		return nil
	}
	if !strings.HasSuffix(entry.Name(), tfFileSuffix) {
		return nil
	}
	rel, err := filepath.Rel(absRepo, filepath.Dir(path))
	if err != nil {
		return err
	}
	seen[filepath.ToSlash(rel)] = struct{}{}
	return nil
}

func ensureTerraformPluginCacheDir() error {
	cacheDir := strings.TrimSpace(os.Getenv("TF_PLUGIN_CACHE_DIR"))
	if cacheDir == "" {
		return nil
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return fmt.Errorf("create terraform plugin cache directory %q: %w", cacheDir, err)
	}
	return nil
}

func runTerraformLayerValidate(ctx context.Context, opts TerraformValidateOptions, repoPath, relLayer string) error {
	layerDir := filepath.Join(repoPath, filepath.FromSlash(relLayer))
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	if err := execFn(ctx, layerDir, nil, stdout, stderr, terraformCmd, "init", "-backend=false", "-input=false", "-no-color"); err != nil {
		return fmt.Errorf("%s: %w", relLayer, err)
	}
	if err := execFn(ctx, layerDir, nil, stdout, stderr, terraformCmd, "validate", "-no-color"); err != nil {
		return fmt.Errorf("%s: %w", relLayer, err)
	}
	return nil
}
