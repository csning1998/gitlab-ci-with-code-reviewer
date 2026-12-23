package config

import (
	"testing"
)

// Token values which identify the variable a resolver read.
const (
	reviewTokenValue  = "review-token"
	claudeTokenValue  = "claude-token"
	geminiTokenValue  = "gemini-token"
	fileTokenValue    = "file-token"
	processTokenValue = "process-token"
)

// clearCredentialEnv unsets the active and legacy GitLab token variables before each test.
func clearCredentialEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{ReviewTokenEnvName, "CLAUDE_MR_REVIEWER", "GEMINI_MR_REVIEWER"} {
		t.Setenv(name, "")
	}
}

func TestResolveGitLabToken_ReadsReviewVariable(t *testing.T) {
	clearCredentialEnv(t)
	t.Setenv(ReviewTokenEnvName, reviewTokenValue)
	t.Setenv("CLAUDE_MR_REVIEWER", claudeTokenValue)

	if got := ResolveGitLabToken(); got != reviewTokenValue {
		t.Errorf("ResolveGitLabToken() = %q, want %q", got, reviewTokenValue)
	}
}

func TestResolveGitLabToken_IgnoresLegacyVariables(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "claude legacy variable ignored",
			env:  map[string]string{"CLAUDE_MR_REVIEWER": claudeTokenValue},
			want: "",
		},
		{
			name: "gemini legacy variable ignored",
			env:  map[string]string{"GEMINI_MR_REVIEWER": geminiTokenValue},
			want: "",
		},
		{
			name: "both legacy variables ignored",
			env:  map[string]string{"CLAUDE_MR_REVIEWER": claudeTokenValue, "GEMINI_MR_REVIEWER": geminiTokenValue},
			want: "",
		},
		{
			name: "whitespace only neutral variable returns empty",
			env:  map[string]string{ReviewTokenEnvName: "   "},
			want: "",
		},
		{
			name: "none configured",
			env:  map[string]string{},
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearCredentialEnv(t)
			for name, value := range tc.env {
				t.Setenv(name, value)
			}
			if got := ResolveGitLabToken(); got != tc.want {
				t.Errorf("ResolveGitLabToken() = %q, want %q", got, tc.want)
			}
		})
	}
}
