// Command pr-exec consolidates GitLab CI pipeline tool invocations into a single static Go binary.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"ci-tools/internal/prexec"
)

const (
	flagRepo             = "repo"
	flagRepoDesc         = "path to git repository"
	flagCommitTag        = "commit-tag"
	envCommitTag         = "CI_COMMIT_TAG"
	flagSourceBranch     = "source-branch"
	flagSourceBranchDesc = "MR source branch for fmt push"
	flagRemoteURL        = "remote-url"
	flagRemoteURLDesc    = "git remote URL for fmt push"
	flagDir              = "dir"
	flagAllowEmpty       = "allow-empty"
)

func runSubcommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Error: subcommand required")
		return 1
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "prepare-bins":
		return runPrepareBins(ctx, rest, stdout, stderr)
	case "build-reviewer-image", "security-trivy-image":
		return runImageStep(ctx, sub, rest, stdout, stderr)
	case "security-sonarqube":
		return runSonarStep(ctx, rest, stdout, stderr)
	case "publish-catalog":
		return runPublishCatalog(rest, stdout, stderr)
	case "lint-commit", "lint-markdown", "lint-yaml", "security-gitleaks":
		return runCoreStep(ctx, sub, rest, stdout, stderr)
	case "fmt-go", "build-go", "lint-go", "test-go":
		return runGoStep(ctx, sub, rest, stdout, stderr)
	case "fmt-terraform", "security-checkov-terraform", "fmt-packer", "lint-ansible", "security-checkov-ansible":
		return runIaCStep(ctx, sub, rest, stdout, stderr)
	case "test-terraform":
		return runTestTerraform(ctx, rest, stdout, stderr)
	case "validate-terraform":
		return runValidateTerraform(ctx, rest, stdout, stderr)
	case "test-ansible":
		return runTestAnsible(ctx, rest, stdout, stderr)
	case "package-tf-module":
		return runPackageTerraformModule(ctx, rest, stdout, stderr)
	case "fmt-c-cpp", "lint-c-cpp", "build-c-cpp":
		return runCCppStep(ctx, sub, rest, stdout, stderr)
	case "fmt-jvm", "lint-jvm", "build-jvm", "test-jvm":
		return runJVMStep(ctx, sub, rest, stdout, stderr)
	case "fmt-rust", "lint-rust", "build-rust", "test-rust":
		return runRustStep(ctx, sub, rest, stdout, stderr)
	case "fmt-python", "lint-python", "test-python":
		return runPythonStep(ctx, sub, rest, stdout, stderr)
	case "fmt-csharp", "lint-csharp", "build-csharp", "test-csharp":
		return runCSharpStep(ctx, sub, rest, stdout, stderr)
	case "fmt-typescript", "lint-typescript", "test-typescript":
		return runTypeScriptStep(ctx, sub, rest, stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "Error: unknown subcommand %q\n", sub)
		return 1
	}
}

func runPrepareBins(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("prepare-bins", stderr)
	mode := fs.String("mode", "copy", "copy or build")
	srcDir := fs.String("src-dir", "/usr/local/bin", "source directory for copy mode")
	goDir := fs.String("go-dir", "tools/ci", "Go module directory for build mode")
	outDir := fs.String("out-dir", ".", "output directory for prepared binaries")
	binsCSV := fs.String("bins", "", "comma-separated binary names (defaults to all CI binaries)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	err := prexec.RunPrepareBins(ctx, prexec.PrepareBinsOptions{
		Mode:        *mode,
		SrcDir:      *srcDir,
		GoModuleDir: *goDir,
		OutDir:      *outDir,
		Binaries:    splitCSV(*binsCSV),
		Stdout:      stdout,
		Stderr:      stderr,
	})
	return reportResult(err, stderr)
}

func runImageStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	registry := fs.String("registry", os.Getenv("CI_REGISTRY"), "container registry host")
	registryUser := fs.String("registry-user", os.Getenv("CI_REGISTRY_USER"), "container registry username")
	registryPassword := fs.String("registry-password", "", "container registry password")
	registryImage := fs.String("registry-image", os.Getenv("CI_REGISTRY_IMAGE"), "container image repository path")
	commitTag := fs.String(flagCommitTag, os.Getenv(envCommitTag), "bare release tag")
	jobToken := fs.String("job-token", "", "CI job token passed as build arg")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.ImageStepOptions{
		RepoPath:         *repoPath,
		Registry:         *registry,
		RegistryUser:     *registryUser,
		RegistryPassword: *registryPassword,
		RegistryImage:    *registryImage,
		CommitTag:        *commitTag,
		JobToken:         *jobToken,
		Stdout:           stdout,
		Stderr:           stderr,
	}
	if sub == "build-reviewer-image" {
		return reportResult(prexec.RunBuildReviewerImage(ctx, opts), stderr)
	}
	return reportResult(prexec.RunSecurityTrivyImage(ctx, opts), stderr)
}

func runSonarStep(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("security-sonarqube", stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	hostURL := fs.String("host-url", "", "SonarQube host URL")
	token := fs.String("token", "", "SonarQube token")
	projectKey := fs.String("project-key", "", "SonarQube project key")
	coveragePath := fs.String("coverage-path", "", "optional Go coverage report path")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	err := prexec.RunSecuritySonarQube(ctx, prexec.SonarOptions{
		RepoPath:     *repoPath,
		HostURL:      *hostURL,
		Token:        *token,
		ProjectKey:   *projectKey,
		CoveragePath: *coveragePath,
		Stdout:       stdout,
		Stderr:       stderr,
	})
	return reportResult(err, stderr)
}

func runPublishCatalog(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("publish-catalog", stderr)
	commitTag := fs.String(flagCommitTag, os.Getenv(envCommitTag), "bare release tag")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	return reportResult(prexec.RunPublishCatalog(*commitTag, stdout), stderr)
}

func runCoreStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	baseSHA := fs.String("base-sha", "", "diff base commit SHA")
	headSHA := fs.String("head-sha", "", "diff head commit SHA")
	commitlintConfig := fs.String("commitlint-config", "", "commitlint configuration file path")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.CoreStepOptions{
		RepoPath:         *repoPath,
		BaseSHA:          *baseSHA,
		HeadSHA:          *headSHA,
		CommitlintConfig: *commitlintConfig,
		Stdout:           stdout,
		Stderr:           stderr,
	}
	runners := map[string]func(context.Context, prexec.CoreStepOptions) error{
		"lint-commit":       prexec.RunLintCommit,
		"lint-markdown":     prexec.RunLintMarkdown,
		"lint-yaml":         prexec.RunLintYAML,
		"security-gitleaks": prexec.RunSecurityGitleaks,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runGoStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	goDir := fs.String("go-dir", "tools/ci", "Go module directory relative to repo")
	fmtPath := fs.String("fmt-path", "./tools", "path passed to gofmt -w")
	golangciConfig := fs.String("golangci-config", "../../.gitlab/golangci.yml", "golangci-lint config path relative to go-dir")
	sourceBranch := fs.String(flagSourceBranch, "", flagSourceBranchDesc)
	remoteURL := fs.String(flagRemoteURL, "", flagRemoteURLDesc)
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.GoStepOptions{
		RepoPath:       *repoPath,
		GoDir:          *goDir,
		FmtPath:        *fmtPath,
		GolangciConfig: *golangciConfig,
		SourceBranch:   *sourceBranch,
		RemoteURL:      *remoteURL,
		Stdout:         stdout,
		Stderr:         stderr,
	}
	runners := map[string]func(context.Context, prexec.GoStepOptions) error{
		"fmt-go":   prexec.RunFmtGo,
		"build-go": prexec.RunBuildGo,
		"lint-go":  prexec.RunLintGo,
		"test-go":  prexec.RunTestGo,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runIaCStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	dir := fs.String(flagDir, "", "target IaC directory")
	configPath := fs.String("config-path", "", "fallback ansible.cfg path relative to repo")
	lintConfigPath := fs.String("lint-config-path", "", "optional ansible-lint config path")
	checkovSkip := fs.String("checkov-skip", "", "comma-separated Checkov skip IDs")
	sourceBranch := fs.String(flagSourceBranch, "", flagSourceBranchDesc)
	remoteURL := fs.String(flagRemoteURL, "", flagRemoteURLDesc)
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.IaCStepOptions{
		RepoPath:       *repoPath,
		Dir:            *dir,
		ConfigPath:     *configPath,
		LintConfigPath: *lintConfigPath,
		CheckovSkip:    *checkovSkip,
		SourceBranch:   *sourceBranch,
		RemoteURL:      *remoteURL,
		Stdout:         stdout,
		Stderr:         stderr,
	}
	runners := map[string]func(context.Context, prexec.IaCStepOptions) error{
		"fmt-terraform":              prexec.RunFmtTerraform,
		"security-checkov-terraform": prexec.RunSecurityCheckovTerraform,
		"fmt-packer":                 prexec.RunFmtPacker,
		"lint-ansible":               prexec.RunLintAnsible,
		"security-checkov-ansible":   prexec.RunSecurityCheckovAnsible,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runPackageTerraformModule(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("package-tf-module", stderr)
	commitTag := fs.String(flagCommitTag, os.Getenv(envCommitTag), "release tag")
	tagPrefix := fs.String("tag-prefix", "", "tag prefix stripped before semver validation")
	moduleDir := fs.String("module-dir", ".", "Terraform module directory")
	moduleName := fs.String("module-name", os.Getenv("CI_PROJECT_NAME"), "module name")
	moduleSystem := fs.String("module-system", "local", "target provider/system")
	outDir := fs.String("out-dir", "", "output directory for tarball")
	apiURL := fs.String("api-url", "", "GitLab API v4 URL")
	projectID := fs.String("project-id", "", "GitLab project ID")
	jobToken := fs.String("job-token", "", "GitLab CI job token")
	upload := fs.Bool("upload", false, "upload archive to GitLab Terraform Module Registry")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	tarPath, err := prexec.RunPackageTerraformModule(ctx, prexec.PackageTerraformModuleOptions{
		CommitTag:    *commitTag,
		TagPrefix:    *tagPrefix,
		ModuleDir:    *moduleDir,
		ModuleName:   *moduleName,
		ModuleSystem: *moduleSystem,
		OutDir:       *outDir,
		APIURL:       *apiURL,
		ProjectID:    *projectID,
		JobToken:     *jobToken,
		Upload:       *upload,
		Stdout:       stdout,
		Stderr:       stderr,
	})
	if err != nil {
		return reportResult(err, stderr)
	}
	_, _ = fmt.Fprintf(stdout, "Packaged %s\n", tarPath)
	return 0
}

func runCCppStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	dir := fs.String(flagDir, ".", "directory containing Makefile relative to repo")
	target := fs.String("target", "all", "make target executed by build-c-cpp")
	style := fs.String("clang-format-style", "file", "value passed to clang-format --style")
	sourceBranch := fs.String(flagSourceBranch, "", flagSourceBranchDesc)
	remoteURL := fs.String(flagRemoteURL, "", flagRemoteURLDesc)
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.CCppStepOptions{
		RepoPath:         *repoPath,
		Dir:              *dir,
		BuildTarget:      *target,
		ClangFormatStyle: *style,
		SourceBranch:     *sourceBranch,
		RemoteURL:        *remoteURL,
		Stdout:           stdout,
		Stderr:           stderr,
	}
	runners := map[string]func(context.Context, prexec.CCppStepOptions) error{
		"fmt-c-cpp":   prexec.RunFmtCCpp,
		"lint-c-cpp":  prexec.RunLintCCpp,
		"build-c-cpp": prexec.RunBuildCCpp,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runJVMStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	dir := fs.String(flagDir, ".", "directory containing pom.xml or build.gradle relative to repo")
	buildTool := fs.String("build-tool", "maven", "JVM build tool: maven or gradle")
	cmd := fs.String("cmd", "", "shell command executed by fmt-jvm or lint-jvm")
	sourceBranch := fs.String(flagSourceBranch, "", flagSourceBranchDesc)
	remoteURL := fs.String(flagRemoteURL, "", flagRemoteURLDesc)
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.JVMStepOptions{
		RepoPath:     *repoPath,
		Dir:          *dir,
		BuildTool:    *buildTool,
		Cmd:          *cmd,
		SourceBranch: *sourceBranch,
		RemoteURL:    *remoteURL,
		Stdout:       stdout,
		Stderr:       stderr,
	}
	runners := map[string]func(context.Context, prexec.JVMStepOptions) error{
		"fmt-jvm":   prexec.RunFmtJVM,
		"lint-jvm":  prexec.RunLintJVM,
		"build-jvm": prexec.RunBuildJVM,
		"test-jvm":  prexec.RunTestJVM,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runRustStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	dir := fs.String(flagDir, ".", "directory containing Cargo.toml relative to repo")
	clippyArgs := fs.String("clippy-args", "-- -D warnings", "additional arguments appended to cargo clippy --all-targets")
	sourceBranch := fs.String(flagSourceBranch, "", flagSourceBranchDesc)
	remoteURL := fs.String(flagRemoteURL, "", flagRemoteURLDesc)
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.RustStepOptions{
		RepoPath:     *repoPath,
		Dir:          *dir,
		ClippyArgs:   *clippyArgs,
		SourceBranch: *sourceBranch,
		RemoteURL:    *remoteURL,
		Stdout:       stdout,
		Stderr:       stderr,
	}
	runners := map[string]func(context.Context, prexec.RustStepOptions) error{
		"fmt-rust":   prexec.RunFmtRust,
		"lint-rust":  prexec.RunLintRust,
		"build-rust": prexec.RunBuildRust,
		"test-rust":  prexec.RunTestRust,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runPythonStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	pkgMgr := fs.String("package-manager", "pip", "Python package manager: pip or uv")
	testCmd := fs.String("test-cmd", "pytest", "shell command executed by test-python")
	sourceBranch := fs.String(flagSourceBranch, "", flagSourceBranchDesc)
	remoteURL := fs.String(flagRemoteURL, "", flagRemoteURLDesc)
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.PythonStepOptions{
		RepoPath:       *repoPath,
		PackageManager: *pkgMgr,
		TestCmd:        *testCmd,
		SourceBranch:   *sourceBranch,
		RemoteURL:      *remoteURL,
		Stdout:         stdout,
		Stderr:         stderr,
	}
	runners := map[string]func(context.Context, prexec.PythonStepOptions) error{
		"fmt-python":  prexec.RunFmtPython,
		"lint-python": prexec.RunLintPython,
		"test-python": prexec.RunTestPython,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runCSharpStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	dir := fs.String(flagDir, ".", "directory containing solution or project relative to repo")
	cfg := fs.String("configuration", "Release", "configuration passed to dotnet build and dotnet test")
	sourceBranch := fs.String(flagSourceBranch, "", flagSourceBranchDesc)
	remoteURL := fs.String(flagRemoteURL, "", flagRemoteURLDesc)
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.CSharpStepOptions{
		RepoPath:      *repoPath,
		Dir:           *dir,
		Configuration: *cfg,
		SourceBranch:  *sourceBranch,
		RemoteURL:     *remoteURL,
		Stdout:        stdout,
		Stderr:        stderr,
	}
	runners := map[string]func(context.Context, prexec.CSharpStepOptions) error{
		"fmt-csharp":   prexec.RunFmtCSharp,
		"lint-csharp":  prexec.RunLintCSharp,
		"build-csharp": prexec.RunBuildCSharp,
		"test-csharp":  prexec.RunTestCSharp,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runTypeScriptStep(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet(sub, stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	dir := fs.String(flagDir, ".", "directory containing package.json relative to repo")
	target := fs.String("target", "", "TypeScript lint target: frontend or backend")
	tool := fs.String("tool", "", "TypeScript lint tool: vue-tsc, tsc, or ngc")
	tsConfigsCSV := fs.String("tsconfigs", "", "comma-separated tsconfig paths relative to dir")
	sourceBranch := fs.String(flagSourceBranch, "", flagSourceBranchDesc)
	remoteURL := fs.String(flagRemoteURL, "", flagRemoteURLDesc)
	if err := fs.Parse(args); err != nil {
		return 1
	}
	opts := prexec.TypeScriptStepOptions{
		RepoPath:     *repoPath,
		Dir:          *dir,
		Target:       *target,
		Tool:         *tool,
		TSConfigs:    splitCSV(*tsConfigsCSV),
		SourceBranch: *sourceBranch,
		RemoteURL:    *remoteURL,
		Stdout:       stdout,
		Stderr:       stderr,
	}
	runners := map[string]func(context.Context, prexec.TypeScriptStepOptions) error{
		"fmt-typescript":  prexec.RunFmtTypeScript,
		"lint-typescript": prexec.RunLintTypeScript,
		"test-typescript": prexec.RunTestTypeScript,
	}
	return reportResult(runners[sub](ctx, opts), stderr)
}

func runTestTerraform(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("test-terraform", stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	dir := fs.String(flagDir, "terraform", "root directory scanned for *.tftest.hcl and *.tftest.json")
	allowEmpty := fs.Bool(flagAllowEmpty, true, "succeed when no Terraform test suites are found")
	reportDir := fs.String("report-dir", "", "output directory for Terraform JUnit XML reports")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	err := prexec.RunTestTerraform(ctx, prexec.TerraformTestOptions{
		RepoPath:   *repoPath,
		Dir:        *dir,
		AllowEmpty: *allowEmpty,
		ReportDir:  *reportDir,
		Stdout:     stdout,
		Stderr:     stderr,
	})
	return reportResult(err, stderr)
}

func runValidateTerraform(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("validate-terraform", stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	dir := fs.String(flagDir, "terraform/layers", "root directory scanned for Terraform layer directories")
	allowEmpty := fs.Bool(flagAllowEmpty, true, "succeed when no Terraform layer directories are found")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	err := prexec.RunValidateTerraform(ctx, prexec.TerraformValidateOptions{
		RepoPath:   *repoPath,
		Dir:        *dir,
		AllowEmpty: *allowEmpty,
		Stdout:     stdout,
		Stderr:     stderr,
	})
	return reportResult(err, stderr)
}

func runTestAnsible(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("test-ansible", stderr)
	repoPath := fs.String(flagRepo, ".", flagRepoDesc)
	testDir := fs.String("test-dir", "ansible/tests", "directory searched recursively for test_*.yaml or test_*.yml playbooks (excluding tasks/, integration/, and sanity/)")
	collectionDir := fs.String("collection-dir", "", "optional Ansible collection directory containing galaxy.yml")
	installDir := fs.String("collections-install-dir", "/tmp/ansible-collections", "target directory for galaxy dependencies")
	configPath := fs.String("config-path", "", "fallback ansible.cfg path relative to repo")
	allowEmpty := fs.Bool(flagAllowEmpty, false, "succeed when no Ansible test playbooks are found")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	err := prexec.RunTestAnsible(ctx, prexec.AnsibleTestOptions{
		RepoPath:              *repoPath,
		TestDir:               *testDir,
		CollectionDir:         *collectionDir,
		CollectionsInstallDir: *installDir,
		ConfigPath:            *configPath,
		AllowEmpty:            *allowEmpty,
		Stdout:                stdout,
		Stderr:                stderr,
	})
	return reportResult(err, stderr)
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, item := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func reportResult(err error, stderr io.Writer) int {
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(runSubcommand(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}
