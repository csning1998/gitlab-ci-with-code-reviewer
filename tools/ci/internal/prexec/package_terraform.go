package prexec

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"ci-tools/internal/config"
)

var semverPrefixPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+`)

// PackageTerraformModuleOptions configures native tarball packaging and optional GitLab Registry upload.
type PackageTerraformModuleOptions struct {
	CommitTag    string
	TagPrefix    string
	ModuleDir    string
	ModuleName   string
	ModuleSystem string
	OutDir       string
	APIURL       string
	ProjectID    string
	JobToken     string
	Upload       bool
	HTTPClient   *http.Client
	Stdout       io.Writer
	Stderr       io.Writer
}

type moduleMetadata struct {
	name    string
	system  string
	version string
}

type uploadTarget struct {
	url   string
	token string
}

// RunPackageTerraformModule validates the release version, writes a .tgz archive, and uploads it when Upload is true.
func RunPackageTerraformModule(ctx context.Context, opts PackageTerraformModuleOptions) (string, error) {
	meta, err := resolveModuleMetadata(opts)
	if err != nil {
		return "", err
	}
	var target uploadTarget
	if opts.Upload {
		target, err = resolveUploadTarget(opts, meta)
		if err != nil {
			return "", err
		}
	}
	outDir := firstNonEmpty(opts.OutDir, os.TempDir())
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", fmt.Errorf("create out-dir %q: %w", outDir, err)
	}
	moduleDir := firstNonEmpty(opts.ModuleDir, ".")
	tarPath := filepath.Join(outDir, fmt.Sprintf("%s-%s-%s.tgz", meta.name, meta.system, meta.version))
	if err := writeTerraformArchive(moduleDir, tarPath); err != nil {
		return "", err
	}
	if opts.Upload {
		if err := uploadTerraformArchive(ctx, opts.HTTPClient, target, tarPath); err != nil {
			return "", err
		}
	}
	return tarPath, nil
}

func resolveModuleMetadata(opts PackageTerraformModuleOptions) (moduleMetadata, error) {
	commitTag := firstNonEmpty(opts.CommitTag, os.Getenv("CI_COMMIT_TAG"))
	tagName := strings.TrimPrefix(commitTag, "refs/tags/")
	version := strings.TrimPrefix(tagName, opts.TagPrefix)
	if !semverPrefixPattern.MatchString(version) {
		return moduleMetadata{}, fmt.Errorf("module version %q derived from %q is not valid semver", version, commitTag)
	}
	normName := strings.NewReplacer(" ", "-", "_", "-").Replace(strings.TrimSpace(opts.ModuleName))
	if normName == "" {
		return moduleMetadata{}, errors.New("module-name is required")
	}
	system := strings.TrimSpace(opts.ModuleSystem)
	if system == "" {
		return moduleMetadata{}, errors.New("module-system is required")
	}
	return moduleMetadata{name: normName, system: system, version: version}, nil
}

func resolveUploadTarget(opts PackageTerraformModuleOptions, meta moduleMetadata) (uploadTarget, error) {
	apiURL := strings.TrimRight(firstNonEmpty(opts.APIURL, os.Getenv("CI_API_V4_URL")), "/")
	projectID := firstNonEmpty(opts.ProjectID, os.Getenv("CI_PROJECT_ID"))
	token := firstNonEmpty(opts.JobToken, os.Getenv(config.JobTokenEnvName))
	if apiURL == "" || projectID == "" || token == "" {
		return uploadTarget{}, errors.New("api-url, project-id, and CI_JOB_TOKEN are required for upload")
	}
	url := fmt.Sprintf("%s/projects/%s/packages/terraform/modules/%s/%s/%s/file",
		apiURL, projectID, meta.name, meta.system, meta.version)
	return uploadTarget{url: url, token: token}, nil
}

func writeTerraformArchive(moduleDir, tarPath string) error {
	outFile, err := os.Create(tarPath)
	if err != nil {
		return fmt.Errorf("create tarball %q: %w", tarPath, err)
	}
	outInfo, err := outFile.Stat()
	if err != nil {
		return errors.Join(fmt.Errorf("stat tarball %q: %w", tarPath, err), outFile.Close())
	}
	gzWriter := gzip.NewWriter(outFile)
	tarWriter := tar.NewWriter(gzWriter)
	walkErr := filepath.WalkDir(moduleDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if isSameOutputFile(outInfo, entry) {
			return nil
		}
		return addArchiveEntry(tarWriter, moduleDir, path, entry)
	})
	closeErr := errors.Join(tarWriter.Close(), gzWriter.Close(), outFile.Close())
	if walkErr != nil {
		return walkErr
	}
	return closeErr
}

func isSameOutputFile(outInfo os.FileInfo, entry fs.DirEntry) bool {
	if entry.IsDir() {
		return false
	}
	info, err := entry.Info()
	if err != nil {
		return false
	}
	return os.SameFile(outInfo, info)
}

func addArchiveEntry(tarWriter *tar.Writer, moduleDir, path string, entry fs.DirEntry) error {
	rel, err := filepath.Rel(moduleDir, path)
	if err != nil || rel == "." {
		return err
	}
	name := entry.Name()
	if entry.IsDir() {
		if name == ".git" || name == ".terraform" {
			return filepath.SkipDir
		}
		return nil
	}
	if isExcludedTerraformFile(name) || !entry.Type().IsRegular() {
		return nil
	}
	info, err := entry.Info()
	if err != nil {
		return err
	}
	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	header.Name = filepath.ToSlash(rel)
	if err := tarWriter.WriteHeader(header); err != nil {
		return err
	}
	return copyFileToTar(tarWriter, path)
}

func isExcludedTerraformFile(name string) bool {
	if strings.HasSuffix(name, ".tfvars") {
		return true
	}
	matched, _ := filepath.Match("*.tfstate*", name)
	return matched
}

func copyFileToTar(tarWriter *tar.Writer, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	_, err = io.Copy(tarWriter, file)
	return err
}

func uploadTerraformArchive(ctx context.Context, client *http.Client, target uploadTarget, tarPath string) error {
	file, err := os.Open(tarPath)
	if err != nil {
		return fmt.Errorf("open tarball %q: %w", tarPath, err)
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat tarball %q: %w", tarPath, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target.url, file)
	if err != nil {
		return fmt.Errorf("create upload request: %w", err)
	}
	req.ContentLength = info.Size()
	req.GetBody = func() (io.ReadCloser, error) {
		return os.Open(tarPath)
	}
	req.Header.Set("JOB-TOKEN", target.token)
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("upload tarball: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("upload failed with HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
