package prexec

import (
	"strings"
	"testing"
)

const (
	ciCachePrefix   = ".ci-cache/"
	cachePullPush   = "pull-push"
	cachePullOnly   = "pull"
	stageLint       = "lint"
	tfPluginDirEnv  = "TF_PLUGIN_CACHE_DIR"
	pipCacheDirEnv  = "PIP_CACHE_DIR"
	bunCacheDirEnv  = "BUN_INSTALL_CACHE_DIR"
	bunCachePathDir = ".ci-cache/bun/"
)

func findNeed(job ciJobContract, name string) (ciJobNeed, bool) {
	for _, n := range job.Needs {
		if n.Job == name {
			return n, true
		}
	}
	return ciJobNeed{}, false
}

func assertNeedsOptional(t *testing.T, file, jobName, depName string, jobs map[string]ciJobContract) {
	t.Helper()
	job, ok := jobs[jobName]
	if !ok {
		t.Fatalf("%s missing job %q", file, jobName)
	}
	n, found := findNeed(job, depName)
	if !found {
		t.Errorf("%s %q needs = %+v, want dependency on %q", file, jobName, job.Needs, depName)
		return
	}
	if n.Optional == nil || !*n.Optional {
		t.Errorf("%s %q dependency on %q must set optional: true", file, jobName, depName)
	}
}

func hasCachePath(job ciJobContract, wantPath, wantPolicy string) bool {
	for _, c := range job.Cache {
		if wantPolicy != "" && c.Policy != wantPolicy {
			continue
		}
		for _, p := range c.Paths {
			if p == wantPath {
				return true
			}
		}
	}
	return false
}

func cacheKeyString(c ciCacheContract) string {
	switch k := c.Key.(type) {
	case string:
		return k
	default:
		return ""
	}
}

func assertCachePolicy(t *testing.T, file, jobName string, job ciJobContract, wantPolicy string) {
	t.Helper()
	if len(job.Cache) == 0 {
		t.Errorf("%s %q must define cache with policy %q", file, jobName, wantPolicy)
		return
	}
	for _, c := range job.Cache {
		if c.Policy != wantPolicy {
			t.Errorf("%s %q cache policy = %q, want %q (paths=%v)", file, jobName, c.Policy, wantPolicy, c.Paths)
		}
	}
}

func assertAllCachePathsUnderCICache(t *testing.T, file, jobName string, job ciJobContract) {
	t.Helper()
	for _, c := range job.Cache {
		for _, p := range c.Paths {
			if !strings.HasPrefix(p, ciCachePrefix) {
				t.Errorf("%s %q cache path %q must start with %q", file, jobName, p, ciCachePrefix)
			}
		}
	}
}

func checkTerraformCacheContract(t *testing.T) {
	t.Helper()
	file := "templates/iac-terraform.yml"
	jobs := loadCIJobs(t, file)
	valJob := jobs["validate:terraform"]
	testJob := jobs["test:terraform"]
	if valJob.Stage != stageLint {
		t.Errorf("%s validate:terraform stage = %q, want %q", file, valJob.Stage, stageLint)
	}
	if !strings.Contains(valJob.Variables[tfPluginDirEnv], ciCachePrefix) {
		t.Errorf("%s validate:terraform %s = %q, want path under %s", file, tfPluginDirEnv, valJob.Variables[tfPluginDirEnv], ciCachePrefix)
	}
	if len(valJob.Cache) == 0 {
		t.Errorf("%s validate:terraform must declare cache for %s", file, tfPluginDirEnv)
	}
	assertNeedsOptional(t, file, "test:terraform", "validate:terraform", jobs)
	if testJob.Variables[tfPluginDirEnv] != valJob.Variables[tfPluginDirEnv] {
		t.Errorf("%s test:terraform %s = %q, want same as validate:terraform (%q)", file, tfPluginDirEnv, testJob.Variables[tfPluginDirEnv], valJob.Variables[tfPluginDirEnv])
	}
	if len(testJob.Cache) == 0 {
		t.Errorf("%s test:terraform must declare cache for %s", file, tfPluginDirEnv)
	}
}

func checkGoCacheContract(t *testing.T) {
	t.Helper()
	file := "templates/lang-go.yml"
	jobs := loadCIJobs(t, file)
	buildJob := jobs["build:go"]
	testJob := jobs["test:go"]
	lintJob := jobs["lint:go"]
	if !hasCachePath(buildJob, ".ci-cache/go/pkg/mod/", cachePullPush) || !hasCachePath(buildJob, ".ci-cache/go/build/", cachePullPush) {
		t.Errorf("%s build:go caches = %+v, want .ci-cache/go/pkg/mod/ and .ci-cache/go/build/ with policy pull-push", file, buildJob.Cache)
	}
	if !hasCachePath(testJob, ".ci-cache/go/pkg/mod/", cachePullOnly) {
		t.Errorf("%s test:go caches = %+v, want .ci-cache/go/pkg/mod/ with policy pull", file, testJob.Cache)
	}
	if !hasCachePath(lintJob, ".ci-cache/go/pkg/mod/", cachePullOnly) {
		t.Errorf("%s lint:go caches = %+v, want .ci-cache/go/pkg/mod/ with policy pull", file, lintJob.Cache)
	}
	if !hasCachePath(testJob, ".ci-cache/go/bin/", "") {
		t.Errorf("%s test:go caches = %+v, want separate .ci-cache/go/bin/ cache", file, testJob.Cache)
	}
	if !hasCachePath(lintJob, ".ci-cache/golangci-lint/", "") {
		t.Errorf("%s lint:go caches = %+v, want separate .ci-cache/golangci-lint/ cache", file, lintJob.Cache)
	}
}

func checkTypeScriptCacheContract(t *testing.T) {
	t.Helper()
	file := "templates/lang-typescript.yml"
	jobs := loadCIJobs(t, file)
	assertNeedsOptional(t, file, "test:typescript", "fmt:typescript", jobs)
	writers := 0
	for _, name := range []string{"lint:typescript-frontend", "lint:typescript-backend", "test:typescript"} {
		job := jobs[name]
		if !strings.Contains(job.Variables[bunCacheDirEnv], bunCachePathDir) {
			t.Errorf("%s %q %s = %q, want path under %s", file, name, bunCacheDirEnv, job.Variables[bunCacheDirEnv], bunCachePathDir)
		}
		if hasCachePath(job, bunCachePathDir, cachePullPush) {
			writers++
		} else if !hasCachePath(job, bunCachePathDir, cachePullOnly) {
			t.Errorf("%s %q must cache %s with policy pull or pull-push (got %+v)", file, name, bunCachePathDir, job.Cache)
		}
	}
	if writers != 1 {
		t.Errorf("%s %s pull-push writers = %d, want 1", file, bunCachePathDir, writers)
	}
}

func checkPythonCacheContract(t *testing.T) {
	t.Helper()
	file := "templates/lang-python.yml"
	jobs := loadCIJobs(t, file)
	lintJob := jobs["lint:python"]
	testJob := jobs["test:python"]
	for _, pair := range []struct {
		name string
		job  ciJobContract
	}{
		{"lint:python", lintJob},
		{"test:python", testJob},
	} {
		if !strings.Contains(pair.job.Variables[pipCacheDirEnv], ciCachePrefix) {
			t.Errorf("%s %q %s = %q, want path under %s", file, pair.name, pipCacheDirEnv, pair.job.Variables[pipCacheDirEnv], ciCachePrefix)
		}
		if !strings.Contains(pair.job.Variables["UV_CACHE_DIR"], ciCachePrefix) {
			t.Errorf("%s %q UV_CACHE_DIR = %q, want path under %s", file, pair.name, pair.job.Variables["UV_CACHE_DIR"], ciCachePrefix)
		}
		if len(pair.job.Cache) == 0 {
			t.Errorf("%s %q must declare cache under %s", file, pair.name, ciCachePrefix)
		}
	}
	if len(lintJob.Cache) > 0 && len(testJob.Cache) > 0 && cacheKeyString(lintJob.Cache[0]) == cacheKeyString(testJob.Cache[0]) {
		t.Errorf("%s lint:python and test:python must use distinct cache keys (both %q)", file, cacheKeyString(lintJob.Cache[0]))
	}
}

func checkCompiledLangContract(t *testing.T, file, lang string) {
	t.Helper()
	jobs := loadCIJobs(t, file)
	buildName := "build:" + lang
	lintName := "lint:" + lang
	testName := "test:" + lang
	assertNeedsOptional(t, file, lintName, buildName, jobs)
	assertCachePolicy(t, file, buildName, jobs[buildName], cachePullPush)
	assertCachePolicy(t, file, lintName, jobs[lintName], cachePullOnly)
	assertCachePolicy(t, file, testName, jobs[testName], cachePullOnly)
}

func checkAnsibleCacheContract(t *testing.T) {
	t.Helper()
	file := "templates/iac-ansible.yml"
	jobs := loadCIJobs(t, file)
	testJob := jobs["test:ansible"]
	if !strings.Contains(testJob.Variables[pipCacheDirEnv], ciCachePrefix) {
		t.Errorf("%s test:ansible %s = %q, want path under %s", file, pipCacheDirEnv, testJob.Variables[pipCacheDirEnv], ciCachePrefix)
	}
	joinedScript := strings.Join(testJob.Script, "\n")
	if !strings.Contains(joinedScript, ".ci-cache/ansible-collections") {
		t.Errorf("%s test:ansible script must install collections under .ci-cache/ansible-collections", file)
	}
	joinedBefore := strings.Join(testJob.BeforeScript, "\n")
	if strings.Contains(joinedBefore, "--no-cache-dir") {
		t.Errorf("%s test:ansible before_script must omit --no-cache-dir", file)
	}
	if len(testJob.Cache) == 0 {
		t.Errorf("%s test:ansible must declare cache under %s", file, ciCachePrefix)
	}
}

func TestLanguageAndIaCCacheContracts(t *testing.T) {
	t.Run("terraform validate warms plugin cache before test", checkTerraformCacheContract)
	t.Run("go single-writer mod and build cache with isolated tool caches", checkGoCacheContract)
	t.Run("typescript single-writer bun cache and fmt ordering", checkTypeScriptCacheContract)
	t.Run("python isolated pip and uv caches", checkPythonCacheContract)
	t.Run("rust csharp jvm lint build gate and single-writer caches", func(t *testing.T) {
		checkCompiledLangContract(t, "templates/lang-rust.yml", "rust")
		checkCompiledLangContract(t, "templates/lang-csharp.yml", "csharp")
		checkCompiledLangContract(t, "templates/lang-jvm.yml", "jvm")
	})
	t.Run("ansible pip and collections cache", checkAnsibleCacheContract)
	t.Run("fmt jobs stay uncached and non-interruptible while all caches live under .ci-cache", checkFmtAndCachePathInvariants)
}

func checkFmtAndCachePathInvariants(t *testing.T) {
	t.Helper()
	templates := []string{
		"templates/iac-terraform.yml",
		"templates/lang-go.yml",
		"templates/lang-typescript.yml",
		"templates/lang-python.yml",
		"templates/lang-rust.yml",
		"templates/lang-csharp.yml",
		"templates/lang-jvm.yml",
		"templates/iac-ansible.yml",
	}
	for _, file := range templates {
		for name, job := range loadCIJobs(t, file) {
			checkSingleJobCacheInvariant(t, file, name, job)
		}
	}
}

func checkSingleJobCacheInvariant(t *testing.T, file, name string, job ciJobContract) {
	t.Helper()
	if !strings.HasPrefix(name, "fmt:") {
		assertAllCachePathsUnderCICache(t, file, name, job)
		return
	}
	if len(job.Cache) > 0 {
		t.Errorf("%s %q must not mount cache (got %+v)", file, name, job.Cache)
	}
	if name != "fmt:prepare-pusher" && (job.Interruptible == nil || *job.Interruptible) {
		t.Errorf("%s %q must set interruptible: false", file, name)
	}
}
