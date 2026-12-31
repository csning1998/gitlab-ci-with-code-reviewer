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

	"go.yaml.in/yaml/v4"
)

const (
	defaultAnsibleTestDir    = "ansible/tests"
	defaultAnsibleInstallDir = "/tmp/ansible-collections"
	ansibleGalaxyCmd         = "ansible-galaxy"
	ansiblePlaybookCmd       = "ansible-playbook"
	galaxyFileName           = "galaxy.yml"
)

// AnsibleTestOptions configures the test-ansible subcommand.
type AnsibleTestOptions struct {
	RepoPath              string
	TestDir               string
	CollectionDir         string
	CollectionsInstallDir string
	ConfigPath            string
	AllowEmpty            bool
	Stdout                io.Writer
	Stderr                io.Writer
	Exec                  ExecFunc
}

type galaxyManifest struct {
	Dependencies map[string]string `yaml:"dependencies"`
}

type galaxyRequirement struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

type galaxyRequirementsFile struct {
	Collections []galaxyRequirement `yaml:"collections"`
}

// RunTestAnsible installs declared collection dependencies and runs discovered test playbooks recursively.
func RunTestAnsible(ctx context.Context, opts AnsibleTestOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	absRepo := resolveAbsPath(repoPath)
	testDirRel := firstNonEmpty(opts.TestDir, defaultAnsibleTestDir)
	testDir := resolvePathRelativeTo(absRepo, testDirRel)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)

	playbooks, err := discoverAnsibleTestPlaybooks(testDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(playbooks) == 0 {
		if opts.AllowEmpty {
			_, _ = fmt.Fprintf(stdout, "No Ansible test playbooks found in %s; skipping.\n", testDirRel)
			return nil
		}
		return fmt.Errorf("no ansible test playbooks found in %s", testDirRel)
	}

	if err := installAnsibleCollectionDeps(ctx, opts, repoPath); err != nil {
		return err
	}

	extraEnv := resolveAnsibleConfigEnv(repoPath, strings.TrimSpace(opts.CollectionDir), opts.ConfigPath)
	execFn := resolveExec(opts.Exec)
	var errs []error
	for _, playbook := range playbooks {
		if err := execFn(ctx, repoPath, extraEnv, stdout, stderr, ansiblePlaybookCmd, playbook); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(playbook), err))
		}
	}
	return errors.Join(errs...)
}

func discoverAnsibleTestPlaybooks(testDir string) ([]string, error) {
	info, err := os.Stat(testDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("ansible test path %q is not a directory", testDir)
	}
	var playbooks []string
	err = filepath.WalkDir(testDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != testDir && shouldSkipAnsibleTestDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isAnsibleTestPlaybook(entry.Name()) {
			return nil
		}
		playbooks = append(playbooks, path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(playbooks)
	return playbooks, nil
}

func shouldSkipAnsibleTestDir(name string) bool {
	switch name {
	case "tasks", "integration", "sanity":
		return true
	default:
		return false
	}
}

func isAnsibleTestPlaybook(name string) bool {
	return strings.HasPrefix(name, "test_") && (strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml"))
}

func installAnsibleCollectionDeps(ctx context.Context, opts AnsibleTestOptions, repoPath string) error {
	colDir := strings.TrimSpace(opts.CollectionDir)
	if colDir == "" {
		return nil
	}
	galaxyPath := filepath.Join(resolvePathRelativeTo(resolveAbsPath(repoPath), colDir), galaxyFileName)
	if !fileExists(galaxyPath) {
		return nil
	}
	deps, err := loadGalaxyDependencies(galaxyPath)
	if err != nil || len(deps) == 0 {
		return err
	}
	reqPath, cleanup, err := writeTempRequirements(deps)
	if err != nil {
		return err
	}
	defer cleanup()

	extraEnv := resolveAnsibleConfigEnv(repoPath, colDir, opts.ConfigPath)
	installDir := firstNonEmpty(opts.CollectionsInstallDir, defaultAnsibleInstallDir)
	return resolveExec(opts.Exec)(
		ctx, repoPath, extraEnv, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		ansibleGalaxyCmd, "collection", "install", "-r", reqPath, "-p", installDir,
	)
}

func loadGalaxyDependencies(galaxyPath string) (map[string]string, error) {
	raw, err := os.ReadFile(galaxyPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", galaxyFileName, err)
	}
	var manifest galaxyManifest
	if err := yaml.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("parse %s: %w", galaxyFileName, err)
	}
	return manifest.Dependencies, nil
}

func writeTempRequirements(deps map[string]string) (string, func(), error) {
	names := make([]string, 0, len(deps))
	for name := range deps {
		names = append(names, name)
	}
	slices.Sort(names)

	collections := make([]galaxyRequirement, 0, len(names))
	for _, name := range names {
		collections = append(collections, galaxyRequirement{Name: name, Version: deps[name]})
	}
	payload, err := yaml.Marshal(galaxyRequirementsFile{Collections: collections})
	if err != nil {
		return "", nil, fmt.Errorf("marshal ansible requirements: %w", err)
	}

	tmpDir, err := os.MkdirTemp("", "pr-exec-ansible-*")
	if err != nil {
		return "", nil, fmt.Errorf("create temp requirements directory: %w", err)
	}
	// Best-effort removal of transient requirements directory after ansible-galaxy completes.
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	reqPath := filepath.Join(tmpDir, "requirements.yml")
	if err := os.WriteFile(reqPath, payload, 0o600); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("write temp requirements: %w", err)
	}
	return reqPath, cleanup, nil
}
