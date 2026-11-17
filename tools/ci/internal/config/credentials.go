package config

import (
	"os"
	"strings"
)

// Names of the environment variables which contain GitLab tokens.
const (
	ReviewTokenEnvName  = "REVIEW_MR_REVIEWER"
	TagPushTokenEnvName = "TAG_PUSH_TOKEN"
	JobTokenEnvName     = "CI_JOB_TOKEN"
)

// ResolveGitLabToken returns the trimmed merge request API credential from ReviewTokenEnvName.
func ResolveGitLabToken() string {
	return strings.TrimSpace(os.Getenv(ReviewTokenEnvName))
}
