package prexec

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ci-tools/internal/config"
)

func createTerraformModuleFixture(t *testing.T, dir string) {
	t.Helper()
	files := []string{
		"main.tf",
		"sub/outputs.tf",
		".git/HEAD",
		".terraform/lock.hcl",
		"terraform.tfstate",
		"terraform.tfstate.backup",
		"secret.tfvars",
	}
	for _, rel := range files {
		writeFixtureFile(t, filepath.Join(dir, rel), 0o644)
	}
}

func readTarGzEntries(t *testing.T, tarPath string) []string {
	t.Helper()
	file, err := os.Open(tarPath)
	if err != nil {
		t.Fatalf("open tarball: %v", err)
	}
	defer func() { _ = file.Close() }()

	gzReader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("open gzip: %v", err)
	}
	defer func() { _ = gzReader.Close() }()

	return collectTarNames(t, tar.NewReader(gzReader))
}

func collectTarNames(t *testing.T, tr *tar.Reader) []string {
	t.Helper()
	var names []string
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read tar entry: %v", err)
		}
		names = append(names, hdr.Name)
	}
	return names
}

func TestRunPackageTerraformModule_ArchiveExclusions(t *testing.T) {
	modDir, outDir := t.TempDir(), t.TempDir()
	createTerraformModuleFixture(t, modDir)

	tarPath, err := RunPackageTerraformModule(context.Background(), PackageTerraformModuleOptions{
		CommitTag:    "mod-prefix-1.2.3",
		TagPrefix:    "mod-prefix-",
		ModuleDir:    modDir,
		ModuleName:   "my_tf module",
		ModuleSystem: "gitlab",
		OutDir:       outDir,
	})
	if err != nil {
		t.Fatalf("RunPackageTerraformModule() error = %v", err)
	}
	wantPath := filepath.Join(outDir, "my-tf-module-gitlab-1.2.3.tgz")
	if tarPath != wantPath {
		t.Errorf("tarPath = %q, want %q", tarPath, wantPath)
	}
	entries := readTarGzEntries(t, tarPath)
	if !slices.Contains(entries, "main.tf") || !slices.Contains(entries, "sub/outputs.tf") {
		t.Errorf("entries = %v, want main.tf and sub/outputs.tf", entries)
	}
	for _, forbidden := range []string{".git", ".terraform", "tfstate", ".tfvars"} {
		for _, entry := range entries {
			if strings.Contains(entry, forbidden) {
				t.Errorf("entry %q matched excluded pattern %q", entry, forbidden)
			}
		}
	}
}

func TestRunPackageTerraformModule_Upload(t *testing.T) {
	modDir := t.TempDir()
	createTerraformModuleFixture(t, modDir)

	var gotMethod, gotPath, gotToken string
	var gotBodyLen int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotToken = r.Header.Get("JOB-TOKEN")
		body, _ := io.ReadAll(r.Body)
		gotBodyLen = len(body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	t.Setenv("CI_COMMIT_TAG", "v2.0.1")
	t.Setenv("CI_API_V4_URL", srv.URL+"/api/v4")
	t.Setenv("CI_PROJECT_ID", "42")
	t.Setenv(config.JobTokenEnvName, "job-tok")

	tarPath, err := RunPackageTerraformModule(context.Background(), PackageTerraformModuleOptions{
		TagPrefix:    "v",
		ModuleDir:    modDir,
		ModuleName:   "provisioner_code_reviewer",
		ModuleSystem: "gitlab",
		OutDir:       t.TempDir(),
		Upload:       true,
		HTTPClient:   srv.Client(),
	})
	if err != nil {
		t.Fatalf("RunPackageTerraformModule(upload) error = %v", err)
	}
	if gotMethod != http.MethodPut || gotToken != "job-tok" || gotBodyLen == 0 {
		t.Errorf("upload = (%s, token=%q, bytes=%d), want PUT job-tok >0 bytes", gotMethod, gotToken, gotBodyLen)
	}
	wantPath := "/api/v4/projects/42/packages/terraform/modules/provisioner-code-reviewer/gitlab/2.0.1/file"
	if gotPath != wantPath {
		t.Errorf("upload path = %q, want %q", gotPath, wantPath)
	}
	if _, statErr := os.Stat(tarPath); statErr != nil {
		t.Errorf("expected tarball at %q: %v", tarPath, statErr)
	}
}

func TestRunPackageTerraformModule_Errors(t *testing.T) {
	modDir := t.TempDir()
	writeFixtureFile(t, filepath.Join(modDir, "main.tf"), 0o644)

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer failSrv.Close()

	tests := []struct {
		name string
		opts PackageTerraformModuleOptions
		want string
	}{
		{name: "invalid semver", opts: PackageTerraformModuleOptions{CommitTag: "not-a-version", ModuleDir: modDir, ModuleName: "m", ModuleSystem: "s"}, want: "not valid semver"},
		{name: "missing module name", opts: PackageTerraformModuleOptions{CommitTag: "1.0.0", ModuleDir: modDir, ModuleSystem: "s"}, want: "module-name is required"},
		{name: "missing module system", opts: PackageTerraformModuleOptions{CommitTag: "1.0.0", ModuleDir: modDir, ModuleName: "m"}, want: "module-system is required"},
		{name: "missing upload credentials", opts: PackageTerraformModuleOptions{CommitTag: "1.0.0", ModuleDir: modDir, ModuleName: "m", ModuleSystem: "s", Upload: true}, want: "upload"},
		{name: "non-2xx upload response", opts: PackageTerraformModuleOptions{CommitTag: "1.0.0", ModuleDir: modDir, ModuleName: "m", ModuleSystem: "s", OutDir: t.TempDir(), APIURL: failSrv.URL, ProjectID: "7", JobToken: "t", Upload: true, HTTPClient: failSrv.Client()}, want: "403"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI_COMMIT_TAG", "")
			t.Setenv("CI_API_V4_URL", "")
			t.Setenv("CI_PROJECT_ID", "")
			t.Setenv(config.JobTokenEnvName, "")
			_, err := RunPackageTerraformModule(context.Background(), tc.opts)
			assertErrContains(t, err, tc.want)
		})
	}
}

type capturedUpload struct {
	contentLength int64
	transferEnc   []string
	body          []byte
	token         string
	hits          int
}

func startUploadCaptureServer(t *testing.T, redirectStatus int) (*httptest.Server, *capturedUpload) {
	t.Helper()
	got := &capturedUpload{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.hits++
		if redirectStatus != 0 && r.URL.Path != "/redirected-target" {
			_, _ = io.Copy(io.Discard, r.Body)
			http.Redirect(w, r, "/redirected-target", redirectStatus)
			return
		}
		got.contentLength = r.ContentLength
		got.transferEnc = append([]string(nil), r.TransferEncoding...)
		got.token = r.Header.Get("JOB-TOKEN")
		got.body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func assertCapturedUploadMatchesFile(t *testing.T, got *capturedUpload, tarPath string, wantHits int) {
	t.Helper()
	wantBytes, err := os.ReadFile(tarPath)
	if err != nil {
		t.Fatalf("read tarball %q: %v", tarPath, err)
	}
	if got.hits != wantHits {
		t.Errorf("request hits = %d, want %d", got.hits, wantHits)
	}
	if got.contentLength != int64(len(wantBytes)) {
		t.Errorf("Content-Length = %d, want %d (Transfer-Encoding=%v)", got.contentLength, len(wantBytes), got.transferEnc)
	}
	if len(got.transferEnc) != 0 {
		t.Errorf("Transfer-Encoding = %v, want empty", got.transferEnc)
	}
	if string(got.body) != string(wantBytes) {
		t.Errorf("uploaded body len = %d, want %d matching tarball bytes", len(got.body), len(wantBytes))
	}
}

func TestRunPackageTerraformModule_UploadContentLengthAndRedirect(t *testing.T) {
	tests := []struct {
		name           string
		redirectStatus int
		wantHits       int
	}{
		{name: "direct upload sets exact Content-Length", redirectStatus: 0, wantHits: 1},
		{name: "307 redirect replays body with Content-Length", redirectStatus: http.StatusTemporaryRedirect, wantHits: 2},
		{name: "308 redirect replays body with Content-Length", redirectStatus: http.StatusPermanentRedirect, wantHits: 2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			modDir := t.TempDir()
			createTerraformModuleFixture(t, modDir)
			srv, got := startUploadCaptureServer(t, tc.redirectStatus)
			tarPath, err := RunPackageTerraformModule(context.Background(), PackageTerraformModuleOptions{
				CommitTag:    "1.2.3",
				ModuleDir:    modDir,
				ModuleName:   "demo",
				ModuleSystem: "gitlab",
				OutDir:       t.TempDir(),
				APIURL:       srv.URL + "/api/v4",
				ProjectID:    "42",
				JobToken:     "job-tok",
				Upload:       true,
				HTTPClient:   srv.Client(),
			})
			if err != nil {
				t.Fatalf("RunPackageTerraformModule(upload) error = %v", err)
			}
			assertCapturedUploadMatchesFile(t, got, tarPath, tc.wantHits)
		})
	}
}

func TestRunPackageTerraformModule_OutDirInsideModuleDir(t *testing.T) {
	tests := []struct {
		name     string
		relOut   string
		wantSkip string
	}{
		{name: "outDir equals moduleDir", relOut: ".", wantSkip: "demo-gitlab-1.2.3.tgz"},
		{name: "outDir nested inside moduleDir", relOut: "dist", wantSkip: "dist/demo-gitlab-1.2.3.tgz"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			modDir := t.TempDir()
			createTerraformModuleFixture(t, modDir)
			largePath := filepath.Join(modDir, "large.tf")
			if err := os.WriteFile(largePath, []byte(strings.Repeat("resource \"null_resource\" \"x\" {}\n", 2048)), 0o644); err != nil {
				t.Fatalf("write large fixture: %v", err)
			}
			outDir := filepath.Join(modDir, tc.relOut)
			tarPath, err := RunPackageTerraformModule(context.Background(), PackageTerraformModuleOptions{
				CommitTag:    "1.2.3",
				ModuleDir:    modDir,
				ModuleName:   "demo",
				ModuleSystem: "gitlab",
				OutDir:       outDir,
			})
			if err != nil {
				t.Fatalf("RunPackageTerraformModule() error = %v", err)
			}
			entries := readTarGzEntries(t, tarPath)
			if slices.Contains(entries, tc.wantSkip) {
				t.Errorf("entries = %v, must not include target archive %q", entries, tc.wantSkip)
			}
			if !slices.Contains(entries, "main.tf") || !slices.Contains(entries, "large.tf") {
				t.Errorf("entries = %v, want main.tf and large.tf", entries)
			}
		})
	}
}
