package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ci-tools/internal/config"
	"ci-tools/internal/testutil"
)

// executeReviewSubprocess re-executes the test binary as the review command.
func executeReviewSubprocess(t *testing.T, extraEnv ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	return executeReviewSubprocessInDir(t, "", extraEnv...)
}

// executeReviewSubprocessInDir runs the review command with dir as its working directory.
func executeReviewSubprocessInDir(t *testing.T, dir string, extraEnv ...string) (exitCode int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestReviewSubprocessHelper")
	cmd.Dir = dir
	baseEnv := []string{
		"BE_REVIEW_CMD=1",
		"CI_API_V4_URL=https://gitlab.example.com/api/v4",
		"CI_PROJECT_ID=1",
		"CI_MERGE_REQUEST_IID=2",
		config.ClaudeReviewTokenEnvName + "=",
		config.GeminiReviewTokenEnvName + "=",
		"CLAUDE_API_KEY=",
		"GEMINI_API_KEY=",
		"OPENAI_API_KEY=",
		"AZURE_OPENAI_API_KEY=",
		"GROK_API_KEY=",
		"LOCAL_API_KEY=",
		"REVIEW_BASE_URL=",
		"REVIEW_API_VERSION=",
		"VAULT_ADDR=",
		"VAULT_ID_TOKEN=",
		"VAULT_AUTH_MOUNT=",
		"VAULT_ROLE=",
		"VAULT_KV_MOUNT=",
		"VAULT_SECRET_PATH=",
		"VAULT_SECRET_FIELD=",
		"VAULT_CACERT=",
		"ANTHROPIC_FEDERATION_RULE_ID=",
		"ANTHROPIC_ORGANIZATION_ID=",
		"ANTHROPIC_SERVICE_ACCOUNT_ID=",
		"ANTHROPIC_ID_TOKEN=",
		"ANTHROPIC_WORKSPACE_ID=",
		"AZURE_TENANT_ID=",
		"AZURE_CLIENT_ID=",
		"AZURE_OPENAI_ENDPOINT=",
		"AZURE_FEDERATED_CREDENTIAL_ID=",
		"AZURE_ID_TOKEN=",
		"GCP_PROJECT_ID=",
		"GCP_PROJECT_NUMBER=",
		"GCP_WORKLOAD_IDENTITY_PROVIDER=",
		"GCP_SERVICE_ACCOUNT=",
		"GCP_ID_TOKEN=",
		config.ReviewTokenEnvName + "=" + testutil.GitLabToken,
		"REVIEW_API_KEY=mock-provider-key",
		"REVIEW_MODEL=claude-sonnet-5",
	}
	cmd.Env = append(os.Environ(), append(baseEnv, extraEnv...)...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return 0, outBuf.String(), errBuf.String()
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("subprocess failed with unexpected error: %v", err)
	}
	return exitErr.ExitCode(), outBuf.String(), errBuf.String()
}

// TestReviewSubprocessHelper is re-executed in isolation to observe main() process exit behaviors.
func TestReviewSubprocessHelper(t *testing.T) {
	if os.Getenv("BE_REVIEW_CMD") != "1" {
		t.Skip("only runs as a re-executed subprocess")
	}
	main()
}

func TestReview_EnvironmentValidation_TableDriven(t *testing.T) {
	tests := []struct {
		name     string
		env      []string
		wantCode int
		wantWord string
	}{
		{
			name:     "missing gitlab token exits nonzero",
			env:      []string{config.ReviewTokenEnvName + "="},
			wantCode: 1,
			wantWord: config.ReviewTokenEnvName,
		},
		{
			name:     "missing provider key exits nonzero",
			env:      []string{"REVIEW_API_KEY="},
			wantCode: 1,
			wantWord: "CLAUDE_API_KEY",
		},
		{
			name:     "unconfigured model exits nonzero",
			env:      []string{"REVIEW_MODEL="},
			wantCode: 1,
			wantWord: "REVIEW_MODEL",
		},
		{
			name:     "unapproved model exits nonzero",
			env:      []string{"REVIEW_MODEL=deepseek-r1"},
			wantCode: 1,
			wantWord: "deepseek-r1",
		},
		{
			name: "half configured vault federation exits nonzero",
			env: []string{
				"REVIEW_API_KEY=mock-provider-key",
				"VAULT_ADDR=https://vault.example.com",
			},
			wantCode: 1,
			wantWord: "VAULT_ID_TOKEN",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, _, stderr := executeReviewSubprocess(t, tc.env...)
			if code != tc.wantCode {
				t.Errorf("exit code = %d, want %d", code, tc.wantCode)
			}
			if !strings.Contains(stderr, tc.wantWord) {
				t.Errorf("stderr = %q, want mention of %q", stderr, tc.wantWord)
			}
		})
	}
}

func TestReview_ResolvesProviderKeyForSelectedModel(t *testing.T) {
	server := newEmptyChangesGitLabServer(t)
	code, _, stderr := executeReviewSubprocess(t,
		"CI_API_V4_URL="+server.URL,
		"REVIEW_API_KEY=",
		"REVIEW_MODEL=grok-4.6",
		"GROK_API_KEY=mock-grok-key",
	)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
}

func TestReview_EmptyChanges_SucceedsWithoutLLMCall(t *testing.T) {
	server := newEmptyChangesGitLabServer(t)
	code, stdout, stderr := executeReviewSubprocess(t, "CI_API_V4_URL="+server.URL)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "Mode: Legacy Token") {
		t.Errorf("stdout = %q, want mention of 'Mode: Legacy Token'", stdout)
	}
}

func TestReview_LegacyTokenRejectedBeforeMRRequest(t *testing.T) {
	server, mrRequests := testutil.NewLegacyTokenServer(t)

	code, _, stderr := executeReviewSubprocess(t, "CI_API_V4_URL="+server.URL)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "legacy scopes") {
		t.Errorf("stderr = %q, want it to report the prohibited legacy scopes", stderr)
	}
	if got := mrRequests.Load(); got != 0 {
		t.Errorf("server received %d merge request API calls, want 0", got)
	}
}

func TestReview_GitLabError_ExitsNonzero(t *testing.T) {
	server := httptest.NewServer(testutil.HandleFineGrainedSelf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})))
	t.Cleanup(server.Close)

	code, _, stderr := executeReviewSubprocess(t, "CI_API_V4_URL="+server.URL)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if len(stderr) == 0 {
		t.Error("stderr is empty, want error output on review failure")
	}
}

func writeDeclarationDir(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".gitlab"), 0o755); err != nil {
		t.Fatalf("create declaration directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitlab", "reviewer.yml"), []byte(body), 0o600); err != nil {
		t.Fatalf("write declaration: %v", err)
	}
	return dir
}

func TestReview_DeclarationSlotResolvesDeclaredModel(t *testing.T) {
	dir := writeDeclarationDir(t, `
defaults:
  max_tokens: 4096
models:
  fast-reviewer:
    model: gemini-3.8-flash
    temperature: 0.2
slots:
  primary: fast-reviewer
`)
	server := newEmptyChangesGitLabServer(t)

	code, _, stderr := executeReviewSubprocessInDir(t, dir,
		"CI_API_V4_URL="+server.URL,
		"REVIEW_MODEL=primary",
		"REVIEW_API_KEY=",
		"GEMINI_API_KEY=mock-gemini-key",
	)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
}

func TestReview_DeclarationNamedModelResolvesDirectly(t *testing.T) {
	dir := writeDeclarationDir(t, `
models:
  deep-reviewer:
    model: grok-4.6
    reasoning_level: xhigh
`)
	server := newEmptyChangesGitLabServer(t)

	code, _, stderr := executeReviewSubprocessInDir(t, dir,
		"CI_API_V4_URL="+server.URL,
		"REVIEW_MODEL=deep-reviewer",
		"REVIEW_API_KEY=",
		"GROK_API_KEY=mock-grok-key",
	)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
}

func TestReview_MalformedDeclarationFailsFastWithoutFallback(t *testing.T) {
	// A raw model id MUST NOT bypass a broken declaration, because the fallback would drop the
	// per-model parameters the declaration defines.
	dir := writeDeclarationDir(t, "models: [unclosed\n")

	code, _, stderr := executeReviewSubprocessInDir(t, dir,
		"REVIEW_MODEL=gpt-4o",
		"REVIEW_API_KEY=mock-provider-key",
	)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "unmarshal config yaml") {
		t.Errorf("stderr = %q, want the declaration parse failure", stderr)
	}
}

func TestReview_SlotBoundToUndeclaredModelNamesTheDanglingBinding(t *testing.T) {
	// The failure MUST name the undeclared model. The fallback message names the slot as an
	// unapproved model id, which hides the broken binding.
	dir := writeDeclarationDir(t, `
models:
  declared-reviewer:
    model: grok-4.6
slots:
  primary: undeclared-reviewer
`)

	code, _, stderr := executeReviewSubprocessInDir(t, dir,
		"REVIEW_MODEL=primary",
		"REVIEW_API_KEY=mock-provider-key",
	)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "undeclared-reviewer") {
		t.Errorf("stderr = %q, want the undeclared model %q named", stderr, "undeclared-reviewer")
	}
}

func TestReview_FederationCredentialReplacesStaticKey(t *testing.T) {
	server := newEmptyChangesGitLabServer(t)

	code, stdout, stderr := executeReviewSubprocess(t,
		"CI_API_V4_URL="+server.URL,
		"REVIEW_API_KEY=",
		"VAULT_ADDR=https://vault.example.com",
		"VAULT_ID_TOKEN=header.payload.signature",
		"VAULT_ROLE=ci-code-reviewer",
		"VAULT_KV_MOUNT=secret",
		"VAULT_SECRET_PATH=ci/credentials",
	)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "Mode: Workload Identity Federation (Vault)") {
		t.Errorf("stdout = %q, want mention of 'Mode: Workload Identity Federation (Vault)'", stdout)
	}
}

func validClaudeWorkloadIdentityFederationEnv(overrides ...string) []string {
	env := map[string]string{
		"ANTHROPIC_FEDERATION_RULE_ID": "fdrl_123456",
		"ANTHROPIC_ORGANIZATION_ID":    "abcdef01-2345-4678-89ab-cdef01234567",
		"ANTHROPIC_SERVICE_ACCOUNT_ID": "svac_123456",
		"ANTHROPIC_ID_TOKEN":           "header.payload.signature",
	}
	for _, override := range overrides {
		k, v, ok := strings.Cut(override, "=")
		if ok {
			env[k] = v
		}
	}
	res := make([]string, 0, len(env))
	for k, v := range env {
		res = append(res, k+"="+v)
	}
	return res
}

func TestReview_ClaudeWorkloadIdentityFederation_ReplacesStaticKey(t *testing.T) {
	server := newEmptyChangesGitLabServer(t)

	code, stdout, stderr := executeReviewSubprocess(t,
		append(validClaudeWorkloadIdentityFederationEnv(), "CI_API_V4_URL="+server.URL, "REVIEW_API_KEY=")...,
	)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
	if !strings.Contains(stdout, "Mode: Workload Identity Federation (Claude Native)") {
		t.Errorf("stdout = %q, want mention of 'Mode: Workload Identity Federation (Claude Native)'", stdout)
	}
}

func newEmptyChangesGitLabServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(testutil.HandleFineGrainedSelf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/diffs") {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`{"title":"feat: test","description":"","diff_refs":{"base_sha":"b","start_sha":"s","head_sha":"h"}}`))
	})))
	t.Cleanup(server.Close)
	return server
}

// newReviewFixtureServers serves one changed file to the reviewer and records the body of the
// single chat completion request sent to the language model endpoint.
func newReviewFixtureServers(t *testing.T) (gitlabURL, llmURL string, llmBody func() string) {
	t.Helper()

	var mu sync.Mutex
	var recorded string
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		recorded = string(raw)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"[]"}}]}`))
	}))
	t.Cleanup(llm.Close)

	gitlab := httptest.NewServer(testutil.HandleFineGrainedSelf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/diffs") {
			_, _ = w.Write([]byte(`[{"new_path":"a.go","old_path":"a.go","diff":"@@ -0,0 +1 @@\n+x\n"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"title":"feat: t","description":"","diff_refs":{"base_sha":"b","start_sha":"s","head_sha":"h"}}`))
	})))
	t.Cleanup(gitlab.Close)

	return gitlab.URL, llm.URL, func() string {
		mu.Lock()
		defer mu.Unlock()
		return recorded
	}
}

func TestReview_DeclaredPromptReachesLanguageModel(t *testing.T) {
	tests := []struct {
		name        string
		declaration string
		promptFile  string
		marker      string
	}{
		{
			name:        "inline prompt",
			declaration: "    prompt: CUSTOM-INLINE-MARKER\n",
			marker:      "CUSTOM-INLINE-MARKER",
		},
		{
			name:        "prompt file",
			declaration: "    prompt_file: prompt.md\n",
			promptFile:  "CUSTOM-FILE-MARKER",
			marker:      "CUSTOM-FILE-MARKER",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertDeclaredPromptReachesLanguageModel(t, tc.declaration, tc.promptFile, tc.marker)
		})
	}
}

// assertDeclaredPromptReachesLanguageModel fails the test unless a review subprocess run against
// declaration (and, when promptFile is non-empty, a prompt.md file containing promptFile) exits 0
// and the request recorded by the fixture language model contains marker.
func assertDeclaredPromptReachesLanguageModel(t *testing.T, declaration, promptFile, marker string) {
	t.Helper()

	gitlabURL, llmURL, llmBody := newReviewFixtureServers(t)
	dir := writeDeclarationDir(t, fmt.Sprintf(
		"models:\n  custom:\n    model: llama-3.3-70b\n%s", declaration))
	if promptFile != "" {
		if err := os.WriteFile(filepath.Join(dir, "prompt.md"), []byte(promptFile), 0o600); err != nil {
			t.Fatalf("write prompt file: %v", err)
		}
	}

	code, _, stderr := executeReviewSubprocessInDir(t, dir,
		"CI_API_V4_URL="+gitlabURL,
		"REVIEW_MODEL=custom",
		"REVIEW_BASE_URL="+llmURL,
		"REVIEW_API_KEY=",
		"LOCAL_API_KEY=mock-local-key",
	)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
	if llmBody() == "" {
		t.Fatal("no request reached the language model endpoint")
	}
	if !strings.Contains(llmBody(), marker) {
		t.Errorf("language model request lacks the declared prompt %q", marker)
	}
}

// The declaration comes from the repository under review. A prompt_file outside the working
// directory MUST be rejected before any file content reaches the language model.

// EvalSymlinks returns an absolute path when a symlink target is itself absolute, even for a
// relative input path.
func TestConfinePromptFile_RelativeSymlinkToAbsoluteOutsidePathIsRejected(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWd) })

	if _, err := confinePromptFile("link.md"); err == nil {
		t.Error("confinePromptFile(\"link.md\") succeeded unexpectedly for a relative symlink whose target resolves outside the working directory")
	}
}

func TestReview_PromptFileOutsideWorkspaceIsRejected(t *testing.T) {
	tests := []struct {
		name  string
		value func(dir, outside string) string
		setup func(t *testing.T, dir, outside string)
	}{
		{
			name:  "absolute path",
			value: func(_, outside string) string { return outside },
		},
		{
			name: "parent traversal",
			value: func(dir, outside string) string {
				rel, err := filepath.Rel(dir, outside)
				if err != nil {
					t.Fatalf("relative path: %v", err)
				}
				return filepath.ToSlash(rel)
			},
		},
		{
			name:  "symlink to an outside file",
			value: func(_, _ string) string { return "link.md" },
			setup: func(t *testing.T, dir, outside string) {
				if err := os.Symlink(outside, filepath.Join(dir, "link.md")); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			},
		},
		{
			name:  "working directory itself",
			value: func(_, _ string) string { return "." },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertPromptFileOutsideWorkspaceRejected(t, tc.value, tc.setup)
		})
	}
}

// assertPromptFileOutsideWorkspaceRejected fails the test unless a review subprocess run with a
// declared prompt_file computed by value (after an optional setup step) exits 1, names
// prompt_file in stderr, and never forwards the content of the outside file to the language model.
func assertPromptFileOutsideWorkspaceRejected(
	t *testing.T,
	value func(dir, outside string) string,
	setup func(t *testing.T, dir, outside string),
) {
	t.Helper()

	gitlabURL, llmURL, llmBody := newReviewFixtureServers(t)
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("OUTSIDE-SECRET-MARKER"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	dir := writeDeclarationDir(t, "models:\n  custom:\n    model: llama-3.3-70b\n")
	if setup != nil {
		setup(t, dir, outside)
	}
	declaration := fmt.Sprintf("models:\n  custom:\n    model: llama-3.3-70b\n    prompt_file: %q\n",
		value(dir, outside))
	if err := os.WriteFile(filepath.Join(dir, ".gitlab", "reviewer.yml"), []byte(declaration), 0o600); err != nil {
		t.Fatalf("rewrite declaration: %v", err)
	}

	code, _, stderr := executeReviewSubprocessInDir(t, dir,
		"CI_API_V4_URL="+gitlabURL,
		"REVIEW_MODEL=custom",
		"REVIEW_BASE_URL="+llmURL,
		"REVIEW_API_KEY=",
		"LOCAL_API_KEY=mock-local-key",
	)
	if code != 1 {
		t.Errorf("exit code = %d, want 1; stderr = %q", code, stderr)
	}
	if !strings.Contains(stderr, "prompt_file") {
		t.Errorf("stderr = %q, want prompt_file named", stderr)
	}
	if strings.Contains(llmBody(), "OUTSIDE-SECRET-MARKER") {
		t.Error("content of a file outside the working directory reached the language model")
	}
}

func TestReview_MalformedTunableExitsNonzeroNamingVariable(t *testing.T) {
	tests := []struct {
		env  string
		want string
	}{
		{env: "REVIEW_MAX_TOKENS=abc", want: "REVIEW_MAX_TOKENS"},
		{env: "REVIEW_TIMEOUT_MINUTES=10m", want: "REVIEW_TIMEOUT_MINUTES"},
		{env: "REVIEW_TEMPERATURE=NaN", want: "REVIEW_TEMPERATURE"},
		{env: "REVIEW_TOP_P=Inf", want: "REVIEW_TOP_P"},
	}

	for _, tc := range tests {
		t.Run(tc.env, func(t *testing.T) {
			code, _, stderr := executeReviewSubprocess(t, tc.env)
			if code != 1 {
				t.Errorf("exit code = %d, want 1", code)
			}
			if !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr = %q, want %s named", stderr, tc.want)
			}
		})
	}
}

func TestReview_ModelSpellingBoundaries(t *testing.T) {
	tests := []struct {
		name  string
		model string
	}{
		{name: "uppercase", model: "CLAUDE-SONNET-5"},
		{name: "interior space", model: "claude sonnet-5"},
		{name: "trailing hyphen", model: "claude-sonnet-5-"},
		{name: "path traversal", model: "../claude-sonnet-5"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, _, stderr := executeReviewSubprocess(t, "REVIEW_MODEL="+tc.model)
			if code != 1 {
				t.Errorf("exit code = %d, want 1; stderr = %q", code, stderr)
			}
		})
	}
}

func TestReview_CredentialWhitespaceBoundaries(t *testing.T) {
	tests := []struct {
		name string
		env  []string
	}{
		{name: "whitespace only neutral key", env: []string{"REVIEW_API_KEY=   ", "CLAUDE_API_KEY="}},
		{name: "tab only provider key", env: []string{"REVIEW_API_KEY=", "CLAUDE_API_KEY=\t"}},
		{name: "whitespace only gitlab token", env: []string{config.ReviewTokenEnvName + "=  "}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, _, stderr := executeReviewSubprocess(t, tc.env...)
			if code != 1 {
				t.Errorf("exit code = %d, want 1; stderr = %q", code, stderr)
			}
		})
	}
}

func TestReview_EndpointBoundaryChecks(t *testing.T) {
	tests := []struct {
		name     string
		dir      func(t *testing.T) string
		env      []string
		wantWord string
	}{
		{
			name: "local model without base_url exits 1",
			env: []string{
				"REVIEW_MODEL=llama-3.3-70b",
				"REVIEW_BASE_URL=",
				"LOCAL_API_KEY=mock-key",
			},
			wantWord: "base_url",
		},
		{
			name: "declaration with base_url is rejected",
			dir: func(t *testing.T) string {
				return writeDeclarationDir(t, "models:\n  custom:\n    model: llama-3.3-70b\n    base_url: http://localhost:8000\n")
			},
			env: []string{
				"REVIEW_MODEL=custom",
				"LOCAL_API_KEY=mock-key",
			},
			wantWord: "base_url",
		},
		{
			name: "declaration with api_version is rejected",
			dir: func(t *testing.T) string {
				return writeDeclarationDir(t, "models:\n  custom:\n    model: gpt-4o\n    api_version: \"2026-01-01\"\n")
			},
			env: []string{
				"REVIEW_MODEL=custom",
				"AZURE_OPENAI_API_KEY=mock-key",
			},
			wantWord: "api_version",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var dir string
			if tc.dir != nil {
				dir = tc.dir(t)
			}
			code, _, stderr := executeReviewSubprocessInDir(t, dir, tc.env...)
			if code != 1 {
				t.Errorf("exit code = %d, want 1; stderr = %q", code, stderr)
			}
			if !strings.Contains(stderr, tc.wantWord) {
				t.Errorf("stderr = %q, want %s named", stderr, tc.wantWord)
			}
		})
	}
}

func TestReview_ClaudeWorkloadIdentityFederationBoundaryChecks(t *testing.T) {
	tests := []struct {
		name     string
		env      []string
		wantWord string
	}{
		{
			name:     "missing id token exits nonzero",
			env:      validClaudeWorkloadIdentityFederationEnv("ANTHROPIC_ID_TOKEN="),
			wantWord: "ANTHROPIC_ID_TOKEN",
		},
		{
			name:     "missing organization id exits nonzero",
			env:      validClaudeWorkloadIdentityFederationEnv("ANTHROPIC_ORGANIZATION_ID="),
			wantWord: "ANTHROPIC_ORGANIZATION_ID",
		},
		{
			name:     "missing service account id exits nonzero",
			env:      validClaudeWorkloadIdentityFederationEnv("ANTHROPIC_SERVICE_ACCOUNT_ID="),
			wantWord: "ANTHROPIC_SERVICE_ACCOUNT_ID",
		},
		{
			name:     "invalid rule prefix exits nonzero",
			env:      validClaudeWorkloadIdentityFederationEnv("ANTHROPIC_FEDERATION_RULE_ID=invalid_rule"),
			wantWord: "ANTHROPIC_FEDERATION_RULE_ID",
		},
		{
			name:     "invalid organization format exits nonzero",
			env:      validClaudeWorkloadIdentityFederationEnv("ANTHROPIC_ORGANIZATION_ID=not-a-valid-uuid"),
			wantWord: "ANTHROPIC_ORGANIZATION_ID",
		},
		{
			name:     "invalid service account prefix exits nonzero",
			env:      validClaudeWorkloadIdentityFederationEnv("ANTHROPIC_SERVICE_ACCOUNT_ID=invalid_svac"),
			wantWord: "ANTHROPIC_SERVICE_ACCOUNT_ID",
		},
		{
			name:     "invalid workspace prefix exits nonzero",
			env:      validClaudeWorkloadIdentityFederationEnv("ANTHROPIC_WORKSPACE_ID=invalid_workspace"),
			wantWord: "ANTHROPIC_WORKSPACE_ID",
		},
		{
			name:     "broken federation with static key fails loudly without silent fallback",
			env:      validClaudeWorkloadIdentityFederationEnv("ANTHROPIC_ID_TOKEN=", "CLAUDE_API_KEY=static-fallback-key"),
			wantWord: "ANTHROPIC_ID_TOKEN",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, _, stderr := executeReviewSubprocess(t, tc.env...)
			if code != 1 {
				t.Errorf("exit code = %d, want 1; stderr = %q", code, stderr)
			}
			if !strings.Contains(stderr, tc.wantWord) {
				t.Errorf("stderr = %q, want %s named", stderr, tc.wantWord)
			}
		})
	}
}
