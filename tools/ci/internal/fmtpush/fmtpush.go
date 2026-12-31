// Package fmtpush stages, commits, and pushes formatting revisions to a remote merge request branch.
package fmtpush

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport/http"

	"ci-tools/internal/gitremote"
)

// JobTokenUsername is the HTTP basic auth username which GitLab pairs with CI_JOB_TOKEN.
const JobTokenUsername = "gitlab-ci-token"

var localCIExcludePatterns = []string{
	".ci-cache/",
	"/pr-exec",
	"/fmt-commit-pusher",
}

func ensureLocalCIExcludes(repoPath string) error {
	excludePath := filepath.Join(repoPath, ".git", "info", "exclude")
	data, err := os.ReadFile(excludePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to read local exclude file %q: %w", excludePath, err)
	}

	present := make(map[string]struct{})
	for _, line := range strings.Split(string(data), "\n") {
		present[strings.TrimSpace(line)] = struct{}{}
	}

	var missing []string
	for _, pattern := range localCIExcludePatterns {
		if _, ok := present[pattern]; !ok {
			missing = append(missing, pattern)
		}
	}
	if len(missing) == 0 {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return fmt.Errorf("failed to create exclude directory for %q: %w", excludePath, err)
	}

	var buf strings.Builder
	buf.Write(data)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		buf.WriteByte('\n')
	}
	for _, pattern := range missing {
		buf.WriteString(pattern)
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(excludePath, []byte(buf.String()), 0o644); err != nil {
		return fmt.Errorf("failed to write local exclude file %q: %w", excludePath, err)
	}
	return nil
}

func applyLocalCIExcludes(repoPath string, worktree *git.Worktree) error {
	if err := ensureLocalCIExcludes(repoPath); err != nil {
		return err
	}
	// go-git v5.19.2 BoundOS rejects ".git/info/exclude" in ReadPatterns; mirror patterns into worktree.Excludes.
	for _, pattern := range localCIExcludePatterns {
		worktree.Excludes = append(worktree.Excludes, gitignore.ParsePattern(pattern, nil))
	}
	return nil
}

// DetectWorktreeModifications reports whether the repository working tree contains
// modifications or untracked files relative to the index and HEAD.
func DetectWorktreeModifications(repoPath string) (bool, error) {
	repo, err := git.PlainOpen(repoPath)
	if err != nil {
		return false, fmt.Errorf("failed to open repository at path %q: %w", repoPath, err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return false, fmt.Errorf("failed to retrieve working tree: %w", err)
	}
	if err := applyLocalCIExcludes(repoPath, worktree); err != nil {
		return false, err
	}
	status, err := worktree.Status()
	if err != nil {
		return false, fmt.Errorf("failed to read working tree status: %w", err)
	}
	return !status.IsClean(), nil
}

// CommitAndPush stages working tree modifications, creates a commit from local HEAD with message,
// and pushes to branch on remoteURL using basic authentication.
// Non-fast-forward pushes fail directly without attempting content merges.
func CommitAndPush(repoPath, message, branch, remoteURL, username, password string) error {
	repo, err := git.PlainOpen(repoPath)
	if err != nil {
		return fmt.Errorf("failed to open repository at path %q: %w", repoPath, err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to retrieve working tree: %w", err)
	}
	if err := applyLocalCIExcludes(repoPath, worktree); err != nil {
		return err
	}

	if err := worktree.AddWithOptions(&git.AddOptions{All: true}); err != nil {
		return fmt.Errorf("failed to stage working tree changes: %w", err)
	}

	if _, err := worktree.Commit(message, &git.CommitOptions{
		Author: &object.Signature{Name: "GitLab CI", Email: "gitlab-ci@noreply", When: time.Now()},
	}); err != nil {
		return fmt.Errorf("failed to create commit %q: %w", message, err)
	}

	remote, err := gitremote.ConfigureOriginRemoteURL(repo, remoteURL)
	if err != nil {
		return fmt.Errorf("failed to configure push remote for URL %q: %w", remoteURL, err)
	}

	refSpec := config.RefSpec(fmt.Sprintf("HEAD:refs/heads/%s", branch))
	err = remote.Push(&git.PushOptions{
		RefSpecs: []config.RefSpec{refSpec},
		Auth: &http.BasicAuth{
			Username: username,
			Password: password,
		},
	})
	if err != nil {
		return fmt.Errorf("failed to push branch %q to remote destination %q: %w", branch, remoteURL, err)
	}

	return nil
}
