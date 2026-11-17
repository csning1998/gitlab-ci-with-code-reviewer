package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config aggregates environment configuration for CI tool executables.
type Config struct {
	APIURL    string
	ProjectID string
	MRIID     string
	// GitLabToken contains the merge request API credential for binaries that only need GitLab API access.
	GitLabToken          string
	GeminiModel          string
	GeminiKey            string
	ClaudeModel          string
	ClaudeKey            string
	ClaudeMaxTokens      int
	ClaudeTimeoutMinutes int
}

// defaultEnvFilePath names the optional dotenv file yielding to existing process environment entries.
const defaultEnvFilePath = ".env"

// LoadEnvFile populates Config with process entries taking precedence over defaultEnvFilePath,
// deferring provider key validation to command binaries to support modular job execution.
func LoadEnvFile() Config {
	applyEnvFile(defaultEnvFilePath)
	return loadFromProcessEnv()
}

func loadFromProcessEnv() Config {
	return Config{
		APIURL:               requireEnvVar("CI_API_V4_URL", ""),
		ProjectID:            requireEnvVar("CI_PROJECT_ID", ""),
		MRIID:                requireEnvVar("CI_MERGE_REQUEST_IID", ""),
		GitLabToken:          ResolveGitLabToken(),
		GeminiModel:          lookupEnv("GEMINI_MODEL", defaultGeminiModel),
		GeminiKey:            lookupEnv("GEMINI_API_KEY", ""),
		ClaudeModel:          lookupEnv("CLAUDE_MODEL", defaultClaudeModel),
		ClaudeKey:            lookupEnv("CLAUDE_API_KEY", ""),
		ClaudeMaxTokens:      lookupEnvInt("CLAUDE_MAX_TOKENS", defaultClaudeMaxTokens),
		ClaudeTimeoutMinutes: lookupEnvInt("CLAUDE_TIMEOUT_MINUTES", defaultClaudeTimeoutMinutes),
	}
}

// applyEnvFile populates empty process keys from path while ignoring missing files and malformed entries.
func applyEnvFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() {
		_ = f.Close()
	}()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		key, value, ok := parseDotEnvLine(scanner.Text())
		if !ok || strings.TrimSpace(os.Getenv(key)) != "" {
			continue
		}
		_ = os.Setenv(key, value)
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to read %s: %v\n", path, err)
	}
}

func parseDotEnvLine(raw string) (key, value string, ok bool) {
	line := strings.TrimSpace(raw)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	if after, found := strings.CutPrefix(line, "export "); found {
		line = strings.TrimSpace(after)
	}
	key, value, ok = strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", "", false
	}
	return key, stripMatchingQuotes(strings.TrimSpace(value)), true
}

func stripMatchingQuotes(value string) string {
	if len(value) < 2 {
		return value
	}
	first, last := value[0], value[len(value)-1]
	if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
		return value[1 : len(value)-1]
	}
	return value
}

func requireEnvVar(name, def string) string {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		v = def
	}
	if v == "" {
		fmt.Printf("Error: Required environment variable '%s' is missing.\n", name)
		os.Exit(1)
	}
	return v
}

func lookupEnv(name, def string) string {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return def
	}
	return v
}

func lookupEnvInt(name string, def int) int {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		fmt.Printf("Error: '%s' must be an integer, got %q.\n", name, v)
		os.Exit(1)
	}
	return n
}
