package prexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"ci-tools/internal/config"
)

const buildSubcommand = "build"

// DefaultCIBinaries lists all compiled Go CI binaries distributed by the repository.
var DefaultCIBinaries = []string{
	"auto-tag",
	"fmt-commit-pusher",
	"mr-gate",
	"mr-labeler",
	"pr-exec",
	"review",
	"verify-tag-token",
}

// PrepareBinsOptions configures copying or compiling CI binaries into OutDir.
type PrepareBinsOptions struct {
	Mode        string
	SrcDir      string
	GoModuleDir string
	OutDir      string
	Binaries    []string
	Stdout      io.Writer
	Stderr      io.Writer
	Exec        ExecFunc
}

// ImageStepOptions configures reviewer image build and Trivy scan steps.
type ImageStepOptions struct {
	RepoPath         string
	Registry         string
	RegistryUser     string
	RegistryPassword string
	RegistryImage    string
	CommitTag        string
	JobToken         string
	Stdout           io.Writer
	Stderr           io.Writer
	Exec             ExecFunc
}

// SonarOptions configures SonarQube scanner execution.
type SonarOptions struct {
	RepoPath     string
	HostURL      string
	Token        string
	ProjectKey   string
	CoveragePath string
	Stdout       io.Writer
	Stderr       io.Writer
	Exec         ExecFunc
}

// ResolveImageTag returns commitTag when non-empty and edge otherwise.
func ResolveImageTag(commitTag string) string {
	if trimmed := strings.TrimSpace(commitTag); trimmed != "" {
		return trimmed
	}
	return "edge"
}

// RunPrepareBins exports or builds CI binaries into OutDir.
func RunPrepareBins(ctx context.Context, opts PrepareBinsOptions) error {
	outDir := strings.TrimSpace(opts.OutDir)
	if outDir == "" {
		return errors.New("out-dir is required")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create out-dir %q: %w", outDir, err)
	}
	bins := opts.Binaries
	if len(bins) == 0 {
		bins = DefaultCIBinaries
	}
	switch strings.TrimSpace(opts.Mode) {
	case "copy":
		return copyBinaries(opts.SrcDir, outDir, bins)
	case buildSubcommand:
		return buildBinaries(ctx, opts, outDir, bins)
	default:
		return fmt.Errorf("unsupported prepare-bins mode %q: want copy or build", opts.Mode)
	}
}

func copyBinaries(srcDir, outDir string, bins []string) error {
	srcDir = firstNonEmpty(srcDir, "/usr/local/bin")
	for _, bin := range bins {
		if err := copyFile(filepath.Join(srcDir, bin), filepath.Join(outDir, bin), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func buildBinaries(ctx context.Context, opts PrepareBinsOptions, outDir string, bins []string) error {
	modDir := firstNonEmpty(opts.GoModuleDir, "tools/ci")
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return fmt.Errorf("resolve out-dir: %w", err)
	}
	execFn := resolveExec(opts.Exec)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	env := []string{"CGO_ENABLED=0", "GOTOOLCHAIN=auto"}
	for _, bin := range bins {
		dest := filepath.Join(absOut, bin)
		if err := execFn(ctx, modDir, env, stdout, stderr, "go", buildSubcommand, "-trimpath", "-ldflags=-s -w", "-o", dest, "./cmd/"+bin); err != nil {
			return fmt.Errorf("build %s: %w", bin, err)
		}
	}
	cfgSrc := filepath.Join(modDir, "commitlint.config.cjs")
	if _, statErr := os.Stat(cfgSrc); statErr == nil {
		return copyFile(cfgSrc, filepath.Join(absOut, "commitlint.config.cjs"), 0o644)
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read %q: %w", src, err)
	}
	if err := os.WriteFile(dst, data, mode); err != nil {
		return fmt.Errorf("write %q: %w", dst, err)
	}
	return nil
}

// RunBuildReviewerImage builds and pushes the reviewer image with buildah or checks Dockerfile presence.
func RunBuildReviewerImage(ctx context.Context, opts ImageStepOptions) error {
	repoPath := resolveRepoPath(opts.RepoPath)
	stdout, stderr := resolveWriter(opts.Stdout), resolveWriter(opts.Stderr)
	image := strings.TrimSpace(opts.RegistryImage)
	if image == "" {
		dockerfilePath := filepath.Join(repoPath, "tools", "ci", "Dockerfile")
		if _, err := os.Stat(dockerfilePath); err != nil {
			return fmt.Errorf("check reviewer Dockerfile at %q: %w", dockerfilePath, err)
		}
		_, _ = fmt.Fprintln(stdout, "registry-image is empty; verified Dockerfile presence in local mode.")
		return nil
	}
	return executeBuildahPush(ctx, opts, repoPath, image, stdout, stderr)
}

func executeBuildahPush(ctx context.Context, opts ImageStepOptions, repoPath, image string, stdout, stderr io.Writer) error {
	execFn := resolveExec(opts.Exec)
	targetRef := image + ":" + ResolveImageTag(opts.CommitTag)
	buildRef := image + ":build"
	registryPassword := firstNonEmpty(opts.RegistryPassword, os.Getenv("CI_REGISTRY_PASSWORD"))
	jobToken := firstNonEmpty(opts.JobToken, os.Getenv(config.JobTokenEnvName))
	commands := [][]string{
		{"login", "-u", opts.RegistryUser, "-p", registryPassword, opts.Registry},
		{buildSubcommand, "--build-arg", "CI_JOB_TOKEN=" + jobToken, "-t", buildRef, "-f", "tools/ci/Dockerfile", "tools/ci"},
		{"tag", buildRef, targetRef},
		{"push", targetRef},
	}
	for _, args := range commands {
		if err := execFn(ctx, repoPath, nil, stdout, stderr, "buildah", args...); err != nil {
			return err
		}
	}
	return nil
}

// RunSecurityTrivyImage scans the published reviewer container image with Trivy.
func RunSecurityTrivyImage(ctx context.Context, opts ImageStepOptions) error {
	image := strings.TrimSpace(opts.RegistryImage)
	if image == "" {
		return errors.New("registry-image is required for trivy image scan")
	}
	imageRef := image + ":" + ResolveImageTag(opts.CommitTag)
	return resolveExec(opts.Exec)(ctx, resolveRepoPath(opts.RepoPath), nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr),
		"trivy", "image", "--exit-code", "1", "--severity", "CRITICAL,HIGH", imageRef)
}

// RunSecuritySonarQube executes sonar-scanner with optional Go coverage report arguments.
func RunSecuritySonarQube(ctx context.Context, opts SonarOptions) error {
	hostURL := firstNonEmpty(opts.HostURL, os.Getenv("SONAR_HOST_URL"))
	token := firstNonEmpty(opts.Token, os.Getenv("SONAR_TOKEN"))
	projectKey := firstNonEmpty(opts.ProjectKey, os.Getenv("SONAR_PROJECT_KEY"), os.Getenv("CI_PROJECT_PATH_SLUG"))
	args := []string{
		"-Dsonar.host.url=" + hostURL,
		"-Dsonar.token=" + token,
		"-Dsonar.projectKey=" + projectKey,
		"-Dsonar.qualitygate.wait=true",
		"-Dsonar.tests=.",
		"-Dsonar.test.inclusions=**/*_test.go",
	}
	repoPath := resolveRepoPath(opts.RepoPath)
	if covPath := strings.TrimSpace(opts.CoveragePath); covPath != "" {
		if _, err := os.Stat(resolvePathRelativeTo(repoPath, covPath)); err == nil {
			args = append(args, "-Dsonar.go.coverage.reportPaths="+covPath)
		}
	}
	return resolveExec(opts.Exec)(ctx, repoPath, nil, resolveWriter(opts.Stdout), resolveWriter(opts.Stderr), "sonar-scanner", args...)
}

// RunPublishCatalog validates a bare release tag and logs catalog publication.
func RunPublishCatalog(commitTag string, stdout io.Writer) error {
	tag := strings.TrimSpace(commitTag)
	if tag == "" {
		return errors.New("commit tag is required")
	}
	_, _ = fmt.Fprintf(resolveWriter(stdout), "Publishing templates/ components for %s.\n", tag)
	return nil
}
