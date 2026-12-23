package config

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func clearRequiredEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"CI_API_V4_URL", "CI_PROJECT_ID", "CI_MERGE_REQUEST_IID",
		ReviewTokenEnvName, "CLAUDE_MR_REVIEWER", "GEMINI_MR_REVIEWER",
		"GEMINI_MODEL", "GEMINI_API_KEY", "CLAUDE_MODEL", "CLAUDE_API_KEY",
		"CLAUDE_MAX_TOKENS", "CLAUDE_TIMEOUT_MINUTES",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("CI_API_V4_URL", "https://gitlab.example.com/api/v4")
	t.Setenv("CI_PROJECT_ID", "1")
	t.Setenv("CI_MERGE_REQUEST_IID", "2")
}

func TestLoadEnvFile_AllFieldsPopulated(t *testing.T) {
	clearRequiredEnv(t)
	t.Setenv(ReviewTokenEnvName, reviewTokenValue)
	t.Setenv("GEMINI_MODEL", "gemini-custom")
	t.Setenv("GEMINI_API_KEY", "gkey")
	t.Setenv("CLAUDE_MODEL", "claude-custom")
	t.Setenv("CLAUDE_API_KEY", "ckey")
	t.Setenv("CLAUDE_MAX_TOKENS", "8192")
	t.Setenv("CLAUDE_TIMEOUT_MINUTES", "15")

	cfg := LoadEnvFile()
	if cfg.APIURL != "https://gitlab.example.com/api/v4" || cfg.ProjectID != "1" || cfg.MRIID != "2" {
		t.Errorf("LoadEnvFile() = %+v, want the required CI fields populated verbatim", cfg)
	}
	if cfg.GitLabToken != reviewTokenValue {
		t.Errorf("LoadEnvFile().GitLabToken = %q, want %q", cfg.GitLabToken, reviewTokenValue)
	}
	if cfg.GeminiModel != "gemini-custom" || cfg.ClaudeModel != "claude-custom" {
		t.Errorf("LoadEnvFile() = %+v, want the model overrides honored", cfg)
	}
	if cfg.ClaudeMaxTokens != 8192 {
		t.Errorf("LoadEnvFile().ClaudeMaxTokens = %d, want 8192", cfg.ClaudeMaxTokens)
	}
	if cfg.ClaudeTimeoutMinutes != 15 {
		t.Errorf("LoadEnvFile().ClaudeTimeoutMinutes = %d, want 15", cfg.ClaudeTimeoutMinutes)
	}
}

func TestLoadEnvFile_DefaultsForOptionalFields(t *testing.T) {
	clearRequiredEnv(t)
	cfg := LoadEnvFile()
	if cfg.GeminiModel != defaultGeminiModel {
		t.Errorf("LoadEnvFile().GeminiModel = %q, want the default %q", cfg.GeminiModel, defaultGeminiModel)
	}
	if cfg.ClaudeModel != defaultClaudeModel {
		t.Errorf("LoadEnvFile().ClaudeModel = %q, want the default %q", cfg.ClaudeModel, defaultClaudeModel)
	}
	if cfg.ClaudeMaxTokens != defaultClaudeMaxTokens {
		t.Errorf("LoadEnvFile().ClaudeMaxTokens = %d, want the default %d", cfg.ClaudeMaxTokens, defaultClaudeMaxTokens)
	}
	if cfg.ClaudeTimeoutMinutes != defaultClaudeTimeoutMinutes {
		t.Errorf("LoadEnvFile().ClaudeTimeoutMinutes = %d, want the default %d", cfg.ClaudeTimeoutMinutes, defaultClaudeTimeoutMinutes)
	}
	if cfg.GeminiKey != "" || cfg.ClaudeKey != "" {
		t.Errorf("LoadEnvFile() = %+v, want empty provider API keys when unset", cfg)
	}
}

func TestLoadEnvFile_GitLabTokenReadsReviewToken(t *testing.T) {
	clearRequiredEnv(t)
	t.Setenv(ReviewTokenEnvName, reviewTokenValue)

	cfg := LoadEnvFile()
	if cfg.GitLabToken != reviewTokenValue {
		t.Errorf("LoadEnvFile().GitLabToken = %q, want %q from %s", cfg.GitLabToken, reviewTokenValue, ReviewTokenEnvName)
	}
}

func TestLoadEnvFile_GitLabTokenEmptyWhenUnset(t *testing.T) {
	clearRequiredEnv(t)
	cfg := LoadEnvFile()
	if cfg.GitLabToken != "" {
		t.Errorf("LoadEnvFile().GitLabToken = %q, want empty when no token variable is set", cfg.GitLabToken)
	}
}

func TestLoadEnvFile_GitLabTokenIgnoresLegacyVariables(t *testing.T) {
	clearRequiredEnv(t)
	t.Setenv("CLAUDE_MR_REVIEWER", claudeTokenValue)
	t.Setenv("GEMINI_MR_REVIEWER", geminiTokenValue)

	cfg := LoadEnvFile()
	if cfg.GitLabToken != "" {
		t.Errorf("LoadEnvFile().GitLabToken = %q, want empty when only legacy variables are set", cfg.GitLabToken)
	}
}

func TestLoadEnvFile_WhitespaceOnlyRequiredVar_TreatedAsMissing(t *testing.T) {
	// Trimming whitespace before emptiness checks keeps blank variables from bypassing missing-token guards.
	clearRequiredEnv(t)
	t.Setenv(ReviewTokenEnvName, "   ")
	cfg := LoadEnvFile()
	if cfg.GitLabToken != "" {
		t.Errorf("LoadEnvFile().GitLabToken = %q, want empty for a whitespace-only value", cfg.GitLabToken)
	}
}

func TestLoadEnvFile_WhitespacePaddedValue_Trimmed(t *testing.T) {
	clearRequiredEnv(t)
	t.Setenv(ReviewTokenEnvName, "  "+reviewTokenValue+"  ")
	cfg := LoadEnvFile()
	if cfg.GitLabToken != reviewTokenValue {
		t.Errorf("LoadEnvFile().GitLabToken = %q, want the value trimmed of surrounding whitespace", cfg.GitLabToken)
	}
}

// executeConfigSubprocess isolates LoadEnvFile in a child process to trap os.Exit calls from failing validation.
func executeConfigSubprocess(t *testing.T, extraEnv ...string) (exitCode int, stdout string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestLoadEnvFileSubprocessHelper")
	cmd.Env = append(os.Environ(), append([]string{"BE_CONFIG_LOAD=1"}, extraEnv...)...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if err == nil {
		return 0, out.String()
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("subprocess failed for a reason other than a nonzero exit: %v", err)
	}
	return exitErr.ExitCode(), out.String()
}

// TestLoadEnvFileSubprocessHelper serves solely as the child entrypoint for executeConfigSubprocess exit assertions.
func TestLoadEnvFileSubprocessHelper(t *testing.T) {
	if os.Getenv("BE_CONFIG_LOAD") != "1" {
		t.Skip("only runs as a re-executed subprocess")
	}
	LoadEnvFile()
}

func TestLoadEnvFile_MissingAPIURL_ExitsNonzero(t *testing.T) {
	code, stdout := executeConfigSubprocess(t, "CI_API_V4_URL=", "CI_PROJECT_ID=1", "CI_MERGE_REQUEST_IID=2")
	if code != 1 {
		t.Errorf("subprocess exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "CI_API_V4_URL") {
		t.Errorf("subprocess output = %q, want it to name the missing variable", stdout)
	}
}

func TestLoadEnvFile_MissingProjectID_ExitsNonzero(t *testing.T) {
	code, stdout := executeConfigSubprocess(t, "CI_API_V4_URL=https://gitlab.example.com/api/v4", "CI_PROJECT_ID=", "CI_MERGE_REQUEST_IID=2")
	if code != 1 {
		t.Errorf("subprocess exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "CI_PROJECT_ID") {
		t.Errorf("subprocess output = %q, want it to name the missing variable", stdout)
	}
}

func TestLoadEnvFile_MissingMRIID_ExitsNonzero(t *testing.T) {
	code, stdout := executeConfigSubprocess(t, "CI_API_V4_URL=https://gitlab.example.com/api/v4", "CI_PROJECT_ID=1", "CI_MERGE_REQUEST_IID=")
	if code != 1 {
		t.Errorf("subprocess exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "CI_MERGE_REQUEST_IID") {
		t.Errorf("subprocess output = %q, want it to name the missing variable", stdout)
	}
}

func TestLoadEnvFile_InvalidClaudeMaxTokens_ExitsNonzero(t *testing.T) {
	code, stdout := executeConfigSubprocess(t,
		"CI_API_V4_URL=https://gitlab.example.com/api/v4", "CI_PROJECT_ID=1", "CI_MERGE_REQUEST_IID=2",
		"CLAUDE_MAX_TOKENS=not-a-number",
	)
	if code != 1 {
		t.Errorf("subprocess exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "CLAUDE_MAX_TOKENS") {
		t.Errorf("subprocess output = %q, want it to name the invalid variable", stdout)
	}
}

func TestLoadEnvFile_InvalidClaudeTimeoutMinutes_ExitsNonzero(t *testing.T) {
	code, stdout := executeConfigSubprocess(t,
		"CI_API_V4_URL=https://gitlab.example.com/api/v4", "CI_PROJECT_ID=1", "CI_MERGE_REQUEST_IID=2",
		"CLAUDE_TIMEOUT_MINUTES=not-a-number",
	)
	if code != 1 {
		t.Errorf("subprocess exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "CLAUDE_TIMEOUT_MINUTES") {
		t.Errorf("subprocess output = %q, want it to name the invalid variable", stdout)
	}
}

func TestLoadEnvFile_AppliesDotEnvWhenProcessEnvEmpty(t *testing.T) {
	clearRequiredEnv(t)
	// Clear seeded required variables to allow the dotenv fixture to supply them.
	t.Setenv("CI_API_V4_URL", "")
	t.Setenv("CI_PROJECT_ID", "")
	t.Setenv("CI_MERGE_REQUEST_IID", "")
	t.Setenv(ReviewTokenEnvName, "")

	dir := t.TempDir()
	t.Chdir(dir)
	content := "" +
		"# comment\n" +
		"export CI_API_V4_URL=https://from-file.example/api/v4\n" +
		"CI_PROJECT_ID=\"42\"\n" +
		"CI_MERGE_REQUEST_IID='7'\n" +
		ReviewTokenEnvName + "=" + fileTokenValue + "\n"
	if err := os.WriteFile(".env", []byte(content), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	cfg := LoadEnvFile()
	if cfg.APIURL != "https://from-file.example/api/v4" {
		t.Errorf("APIURL = %q, want value from .env", cfg.APIURL)
	}
	if cfg.ProjectID != "42" || cfg.MRIID != "7" {
		t.Errorf("ProjectID/MRIID = %q/%q, want 42/7 from .env", cfg.ProjectID, cfg.MRIID)
	}
	if cfg.GitLabToken != fileTokenValue {
		t.Errorf("GitLabToken = %q, want %q from .env", cfg.GitLabToken, fileTokenValue)
	}
}

func TestLoadEnvFile_ProcessEnvOverridesDotEnv(t *testing.T) {
	clearRequiredEnv(t)
	t.Setenv(ReviewTokenEnvName, processTokenValue)

	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(".env", []byte(ReviewTokenEnvName+"="+fileTokenValue+"\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	cfg := LoadEnvFile()
	if cfg.GitLabToken != processTokenValue {
		t.Errorf("GitLabToken = %q, want process environment to override .env", cfg.GitLabToken)
	}
}

func TestApplyEnvFile_MissingFileIsNoop(t *testing.T) {
	applyEnvFile(t.TempDir() + "/does-not-exist.env")
}

func TestApplyEnvFile_SkipsMalformedAndCommentedLines(t *testing.T) {
	t.Setenv("ONLY_FROM_FILE", "")
	dir := t.TempDir()
	path := dir + "/custom.env"
	content := "" +
		"# ignored\n" +
		"not-a-pair\n" +
		"=novaluekey\n" +
		"ONLY_FROM_FILE=ok\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	applyEnvFile(path)
	if got := os.Getenv("ONLY_FROM_FILE"); got != "ok" {
		t.Errorf("ONLY_FROM_FILE = %q, want ok", got)
	}
}
