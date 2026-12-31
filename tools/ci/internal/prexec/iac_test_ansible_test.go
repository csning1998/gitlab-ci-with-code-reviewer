package prexec

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeContentFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func setupAnsibleTestFixture(t *testing.T, galaxyYAML string, withCollectionCfg bool) string {
	t.Helper()
	repoDir := t.TempDir()
	writeFixtureFile(t, filepath.Join(repoDir, "ansible", "tests", "test_b.yml"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "ansible", "tests", "test_a.yaml"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "ansible", "tests", "helper.yaml"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "ansible", "tests", "nested", "test_nested.yaml"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "ansible", "tests", "tasks", "test_fixture.yaml"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "ansible", "tests", "integration", "targets", "sample", "test_live.yaml"), 0o644)
	writeFixtureFile(t, filepath.Join(repoDir, "ansible", "tests", "sanity", "test_sanity.yaml"), 0o644)
	if galaxyYAML != "" {
		writeContentFile(t, filepath.Join(repoDir, "ansible", "collection", "galaxy.yml"), galaxyYAML)
	}
	if withCollectionCfg {
		writeFixtureFile(t, filepath.Join(repoDir, "ansible", "collection", "ansible.cfg"), 0o644)
	}
	return repoDir
}

func TestRunTestAnsible_DependencyAndConfigMatrix(t *testing.T) {
	depsGalaxy := "---\nnamespace: example\nname: demo\nversion: 1.0.0\ndependencies:\n  community.general: '>=10.0.0'\n  ansible.posix: '>=2.0.0'\n"
	emptyDepsGalaxy := "---\nnamespace: example\nname: demo\nversion: 1.0.0\ndependencies: {}\n"

	withDepsRepo := setupAnsibleTestFixture(t, depsGalaxy, true)
	emptyDepsRepo := setupAnsibleTestFixture(t, emptyDepsGalaxy, false)
	rootCfgRepo := setupAnsibleTestFixture(t, "", false)
	writeFixtureFile(t, filepath.Join(rootCfgRepo, "ansible.cfg"), 0o644)
	absCollectionDir := t.TempDir()
	writeContentFile(t, filepath.Join(absCollectionDir, "galaxy.yml"), depsGalaxy)
	writeFixtureFile(t, filepath.Join(absCollectionDir, "ansible.cfg"), 0o644)
	installDir := filepath.Join(t.TempDir(), "collections")

	tests := []struct {
		name           string
		repo           string
		collectionDir  string
		configPath     string
		envAnsibleCfg  string
		wantGalaxy     bool
		wantReqOrder   []string
		wantAnsibleEnv []string
	}{
		{
			name:           "installs sorted galaxy dependencies and prefers collection ansible.cfg",
			repo:           withDepsRepo,
			collectionDir:  "ansible/collection",
			configPath:     "ansible.cfg",
			wantGalaxy:     true,
			wantReqOrder:   []string{"ansible.posix", "community.general"},
			wantAnsibleEnv: []string{"ANSIBLE_CONFIG=" + filepath.Join(withDepsRepo, "ansible", "collection", "ansible.cfg")},
		},
		{
			name:          "skips galaxy install when dependencies map is empty",
			repo:          emptyDepsRepo,
			collectionDir: "ansible/collection",
		},
		{
			name:           "skips galaxy install when collection dir empty and uses fallback config",
			repo:           rootCfgRepo,
			configPath:     "ansible.cfg",
			wantAnsibleEnv: []string{"ANSIBLE_CONFIG=" + filepath.Join(rootCfgRepo, "ansible.cfg")},
		},
		{
			name:          "preserves preset ANSIBLE_CONFIG env",
			repo:          withDepsRepo,
			collectionDir: "ansible/collection",
			configPath:    "ansible.cfg",
			envAnsibleCfg: "/custom/ansible.cfg",
			wantGalaxy:    true,
			wantReqOrder:  []string{"ansible.posix", "community.general"},
		},
		{
			name:           "supports absolute collection dir for galaxy and ansible.cfg",
			repo:           rootCfgRepo,
			collectionDir:  absCollectionDir,
			configPath:     "ansible.cfg",
			wantGalaxy:     true,
			wantReqOrder:   []string{"ansible.posix", "community.general"},
			wantAnsibleEnv: []string{"ANSIBLE_CONFIG=" + filepath.Join(absCollectionDir, "ansible.cfg")},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANSIBLE_CONFIG", tc.envAnsibleCfg)
			var calls []recordedCall
			var reqContent, reqPath string
			err := RunTestAnsible(context.Background(), AnsibleTestOptions{
				RepoPath:              tc.repo,
				TestDir:               "ansible/tests",
				CollectionDir:         tc.collectionDir,
				CollectionsInstallDir: installDir,
				ConfigPath:            tc.configPath,
				Exec:                  newAnsibleTestExec(newExecRecorder(&calls), &reqPath, &reqContent),
			})
			if err != nil {
				t.Fatalf("RunTestAnsible() error = %v", err)
			}
			assertAnsibleTestCalls(t, calls, ansibleCallExpectation{
				repo:       tc.repo,
				installDir: installDir,
				wantGalaxy: tc.wantGalaxy,
				reqPath:    reqPath,
				reqContent: reqContent,
				wantOrder:  tc.wantReqOrder,
				wantEnv:    tc.wantAnsibleEnv,
			})
		})
	}
}

type ansibleCallExpectation struct {
	repo       string
	installDir string
	wantGalaxy bool
	reqPath    string
	reqContent string
	wantOrder  []string
	wantEnv    []string
}

func assertAnsibleTestCalls(t *testing.T, calls []recordedCall, want ansibleCallExpectation) {
	t.Helper()
	offset := 0
	if want.wantGalaxy {
		if len(calls) < 1 || calls[0].name != "ansible-galaxy" {
			t.Fatalf("expected leading ansible-galaxy call, got %+v", calls)
		}
		if !reflect.DeepEqual(calls[0].env, want.wantEnv) {
			t.Errorf("ansible-galaxy env = %v, want %v", calls[0].env, want.wantEnv)
		}
		assertCall(t, calls[0], "ansible-galaxy", []string{"collection", "install", "-r", want.reqPath, "-p", want.installDir})
		if _, err := os.Stat(want.reqPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("temporary requirements file %q should be removed after run", want.reqPath)
		}
		assertOrderedSubstrings(t, want.reqContent, want.wantOrder)
		offset = 1
	}
	wantPlaybooks := []recordedCall{
		{dir: want.repo, env: want.wantEnv, name: "ansible-playbook", args: []string{filepath.Join(want.repo, "ansible", "tests", "nested", "test_nested.yaml")}},
		{dir: want.repo, env: want.wantEnv, name: "ansible-playbook", args: []string{filepath.Join(want.repo, "ansible", "tests", "test_a.yaml")}},
		{dir: want.repo, env: want.wantEnv, name: "ansible-playbook", args: []string{filepath.Join(want.repo, "ansible", "tests", "test_b.yml")}},
	}
	if len(calls)-offset != len(wantPlaybooks) {
		t.Fatalf("playbook calls = %+v, want %+v", calls[offset:], wantPlaybooks)
	}
	for idx, wantCall := range wantPlaybooks {
		got := calls[offset+idx]
		if got.dir != wantCall.dir || !reflect.DeepEqual(got.env, wantCall.env) {
			t.Errorf("call[%d] dir/env = (%q, %v), want (%q, %v)", idx, got.dir, got.env, wantCall.dir, wantCall.env)
		}
		assertCall(t, got, wantCall.name, wantCall.args)
	}
}

func assertOrderedSubstrings(t *testing.T, text string, wantOrder []string) {
	t.Helper()
	prev := -1
	for _, item := range wantOrder {
		pos := strings.Index(text, item)
		if pos <= prev {
			t.Errorf("requirements content %q does not list %q after index %d", text, item, prev)
		}
		prev = pos
	}
}

func TestRunTestAnsible_EmptyAndErrorCases(t *testing.T) {
	emptyRepo := t.TempDir()
	writeFixtureFile(t, filepath.Join(emptyRepo, "ansible", "tests", "helper.yaml"), 0o644)
	badGalaxyRepo := setupAnsibleTestFixture(t, "dependencies: [broken", false)
	failingRepo := setupAnsibleTestFixture(t, "---\nnamespace: example\nname: demo\nversion: 1.0.0\ndependencies:\n  ansible.posix: '>=2.0.0'\n", false)

	tests := []struct {
		name          string
		repo          string
		testDir       string
		collectionDir string
		allowEmpty    bool
		failName      string
		failSubstr    string
		wantErrs      []string
		wantPlaybooks int
	}{
		{name: "allows empty when test dir missing", repo: emptyRepo, testDir: "missing", allowEmpty: true},
		{name: "allows empty when no matching playbooks exist", repo: emptyRepo, testDir: "ansible/tests", allowEmpty: true},
		{name: "rejects missing test dir when allow empty false", repo: emptyRepo, testDir: "missing", wantErrs: []string{"no ansible test"}},
		{name: "rejects empty test dir when allow empty false", repo: emptyRepo, testDir: "ansible/tests", wantErrs: []string{"no ansible test"}},
		{name: "rejects non-directory test path even when allow empty true", repo: emptyRepo, testDir: "ansible/tests/helper.yaml", allowEmpty: true, wantErrs: []string{"not a directory"}},
		{name: "rejects regular playbook file as test dir", repo: failingRepo, testDir: "ansible/tests/test_a.yaml", wantErrs: []string{"not a directory"}},
		{name: "rejects malformed galaxy yaml", repo: badGalaxyRepo, testDir: "ansible/tests", collectionDir: "ansible/collection", wantErrs: []string{"galaxy.yml"}},
		{
			name:          "propagates galaxy install error without running playbooks",
			repo:          failingRepo,
			testDir:       "ansible/tests",
			collectionDir: "ansible/collection",
			failName:      "ansible-galaxy",
			failSubstr:    "galaxy boom",
			wantErrs:      []string{"galaxy boom"},
		},
		{
			name:          "continues past failing playbook and joins errors",
			repo:          failingRepo,
			testDir:       "ansible/tests",
			failName:      "ansible-playbook",
			failSubstr:    "playbook boom",
			wantErrs:      []string{"test_nested.yaml", "playbook boom"},
			wantPlaybooks: 3,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANSIBLE_CONFIG", "")
			var calls []recordedCall
			err := RunTestAnsible(context.Background(), AnsibleTestOptions{
				RepoPath:              tc.repo,
				TestDir:               tc.testDir,
				CollectionDir:         tc.collectionDir,
				CollectionsInstallDir: filepath.Join(t.TempDir(), "collections"),
				AllowEmpty:            tc.allowEmpty,
				Exec:                  newFailingAnsibleExec(newExecRecorder(&calls), tc.failName, tc.failSubstr),
			})
			assertAnsibleErrorOutcome(t, err, tc.wantErrs, calls, tc.wantPlaybooks)
		})
	}
}

func assertAnsibleErrorOutcome(t *testing.T, err error, wantErrs []string, calls []recordedCall, wantPlaybooks int) {
	t.Helper()
	if len(wantErrs) == 0 {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(calls) != 0 {
			t.Fatalf("expected zero calls, got %+v", calls)
		}
		return
	}
	for _, want := range wantErrs {
		assertErrContains(t, err, want)
	}
	gotPlaybooks := 0
	for _, call := range calls {
		if call.name == "ansible-playbook" {
			gotPlaybooks++
		}
	}
	if gotPlaybooks != wantPlaybooks {
		t.Errorf("playbook call count = %d, want %d", gotPlaybooks, wantPlaybooks)
	}
}

func newAnsibleTestExec(rec ExecFunc, reqPath, reqContent *string) ExecFunc {
	return func(ctx context.Context, dir string, env []string, stdout, stderr io.Writer, name string, args ...string) error {
		if err := rec(ctx, dir, env, stdout, stderr, name, args...); err != nil {
			return err
		}
		if name == "ansible-galaxy" && len(args) >= 4 && args[2] == "-r" {
			*reqPath = args[3]
			data, err := os.ReadFile(*reqPath)
			if err != nil {
				return err
			}
			*reqContent = string(data)
		}
		return nil
	}
}

func newFailingAnsibleExec(rec ExecFunc, failName, msg string) ExecFunc {
	failed := false
	return func(ctx context.Context, dir string, env []string, stdout, stderr io.Writer, name string, args ...string) error {
		if err := rec(ctx, dir, env, stdout, stderr, name, args...); err != nil {
			return err
		}
		if failName != "" && !failed && name == failName {
			failed = true
			return errors.New(msg)
		}
		return nil
	}
}
