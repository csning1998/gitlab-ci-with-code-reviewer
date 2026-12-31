package fmtpush

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func newRepoWithCommit(t *testing.T) (dir, sha string) {
	t.Helper()
	dir = t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit(%q) failed: %v", dir, err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree() failed: %v", err)
	}
	filePath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(filePath, []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) failed: %v", filePath, err)
	}
	if _, err := worktree.Add("main.go"); err != nil {
		t.Fatalf("Add(main.go) failed: %v", err)
	}
	hash, err := worktree.Commit("initial commit", &git.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@example.com"},
	})
	if err != nil {
		t.Fatalf("Commit() failed: %v", err)
	}
	// GitLab CI checks out commit hashes directly, placing HEAD in detached state.
	// CommitAndPush resolves HEAD when operating under detached HEAD state.
	if err := worktree.Checkout(&git.CheckoutOptions{Hash: hash}); err != nil {
		t.Fatalf("Checkout(%q) failed: %v", hash, err)
	}

	return dir, hash.String()
}

// seedRemoteBranch uses distinct content, message, and author metadata to prevent
// identical commit hashes when run in the same second as newRepoWithCommit.
func seedRemoteBranch(t *testing.T, remoteDir, branch string) {
	t.Helper()
	if _, err := git.PlainInit(remoteDir, true); err != nil {
		t.Fatalf("PlainInit(%q, bare) failed: %v", remoteDir, err)
	}

	seedDir := t.TempDir()
	seedRepo, err := git.PlainInit(seedDir, false)
	if err != nil {
		t.Fatalf("PlainInit(%q) failed: %v", seedDir, err)
	}
	seedWorktree, err := seedRepo.Worktree()
	if err != nil {
		t.Fatalf("Worktree() failed: %v", err)
	}
	seedFilePath := filepath.Join(seedDir, "unrelated.txt")
	if err := os.WriteFile(seedFilePath, []byte("seed\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) failed: %v", seedFilePath, err)
	}
	if _, err := seedWorktree.Add("unrelated.txt"); err != nil {
		t.Fatalf("Add(unrelated.txt) failed: %v", err)
	}
	sha, err := seedWorktree.Commit("seed: unrelated history", &git.CommitOptions{
		Author: &object.Signature{Name: "seed", Email: "seed@example.com"},
	})
	if err != nil {
		t.Fatalf("Commit() failed: %v", err)
	}

	remote, err := seedRepo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{remoteDir}})
	if err != nil {
		t.Fatalf("failed to configure seed remote: %v", err)
	}
	refSpec := config.RefSpec(fmt.Sprintf("%s:refs/heads/%s", sha, branch))
	if err := remote.Push(&git.PushOptions{RefSpecs: []config.RefSpec{refSpec}}); err != nil {
		t.Fatalf("failed to seed remote branch %q: %v", branch, err)
	}
}

// cloneDetached clones branch from remoteURL into a temporary directory and checks out
// the target commit hash in detached HEAD state.
func cloneDetached(t *testing.T, remoteURL, branch string) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := git.PlainClone(dir, false, &git.CloneOptions{
		URL:           remoteURL,
		ReferenceName: plumbing.NewBranchReferenceName(branch),
		SingleBranch:  true,
	})
	if err != nil {
		t.Fatalf("PlainClone(%q) failed: %v", remoteURL, err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatalf("Head() failed: %v", err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree() failed: %v", err)
	}
	if err := worktree.Checkout(&git.CheckoutOptions{Hash: head.Hash()}); err != nil {
		t.Fatalf("Checkout(%q) failed: %v", head.Hash(), err)
	}
	return dir
}

func seedCIArtifactsAndCache(t *testing.T, dir string) []string {
	t.Helper()
	relPaths := []string{
		filepath.Join(".ci-cache", "go", "pkg", "mod", "pkg.go"),
		"pr-exec",
		"fmt-commit-pusher",
	}
	for _, relPath := range relPaths {
		fullPath := filepath.Join(dir, relPath)
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			t.Fatalf("MkdirAll(%q) failed: %v", filepath.Dir(fullPath), err)
		}
		if err := os.WriteFile(fullPath, []byte("artifact\n"), 0o644); err != nil {
			t.Fatalf("WriteFile(%q) failed: %v", fullPath, err)
		}
	}
	return relPaths
}

func TestDetectWorktreeModifications_Clean(t *testing.T) {
	dir, _ := newRepoWithCommit(t)

	changed, err := DetectWorktreeModifications(dir)
	if err != nil {
		t.Fatalf("DetectWorktreeModifications(...) returned an unexpected error: %v", err)
	}
	if changed {
		t.Error("DetectWorktreeModifications(...) = true, want false on a clean working tree")
	}
}

func TestDetectWorktreeModifications_ModifiedTrackedFile(t *testing.T) {
	dir, _ := newRepoWithCommit(t)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(...) failed: %v", err)
	}

	changed, err := DetectWorktreeModifications(dir)
	if err != nil {
		t.Fatalf("DetectWorktreeModifications(...) returned an unexpected error: %v", err)
	}
	if !changed {
		t.Error("DetectWorktreeModifications(...) = false, want true after modifying a tracked file")
	}
}

func TestDetectWorktreeModifications_MissingRepo(t *testing.T) {
	if _, err := DetectWorktreeModifications(t.TempDir()); err == nil {
		t.Error("DetectWorktreeModifications(...) on a non-repository succeeded unexpectedly; expected an error")
	}
}

func TestDetectWorktreeModifications_UntrackedFile(t *testing.T) {
	dir, _ := newRepoWithCommit(t)
	if err := os.WriteFile(filepath.Join(dir, "new.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(...) failed: %v", err)
	}

	// DetectWorktreeModifications evaluates working tree status matching git status insteaf of git diff;
	// unstaged and untracked files mark the tree as modified.
	changed, err := DetectWorktreeModifications(dir)
	if err != nil {
		t.Fatalf("DetectWorktreeModifications(...) returned an unexpected error: %v", err)
	}
	if !changed {
		t.Error("DetectWorktreeModifications(...) = false, want true with an untracked file present")
	}
}

func TestDetectWorktreeModifications_StagedButUncommitted(t *testing.T) {
	dir, _ := newRepoWithCommit(t)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(...) failed: %v", err)
	}
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatalf("failed to open repository at path %q: %v", dir, err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree() failed: %v", err)
	}
	if _, err := worktree.Add("main.go"); err != nil {
		t.Fatalf("Add(main.go) failed: %v", err)
	}

	changed, err := DetectWorktreeModifications(dir)
	if err != nil {
		t.Fatalf("DetectWorktreeModifications(...) returned an unexpected error: %v", err)
	}
	if !changed {
		t.Error("DetectWorktreeModifications(...) = false, want true for a staged but uncommitted change")
	}
}

func TestDetectWorktreeModifications_DeletedTrackedFile(t *testing.T) {
	dir, _ := newRepoWithCommit(t)
	if err := os.Remove(filepath.Join(dir, "main.go")); err != nil {
		t.Fatalf("Remove(...) failed: %v", err)
	}

	changed, err := DetectWorktreeModifications(dir)
	if err != nil {
		t.Fatalf("DetectWorktreeModifications(...) returned an unexpected error: %v", err)
	}
	if !changed {
		t.Error("DetectWorktreeModifications(...) = false, want true after deleting a tracked file")
	}
}

func TestDetectWorktreeModifications_BareRepository(t *testing.T) {
	dir := t.TempDir()
	if _, err := git.PlainInit(dir, true); err != nil {
		t.Fatalf("PlainInit(%q, bare) failed: %v", dir, err)
	}

	if _, err := DetectWorktreeModifications(dir); err == nil {
		t.Error("DetectWorktreeModifications(...) on a bare repository succeeded unexpectedly; expected an error")
	}
}

func TestDetectWorktreeModifications_IgnoresCIArtifactsAndCache(t *testing.T) {
	dir, _ := newRepoWithCommit(t)
	seedCIArtifactsAndCache(t, dir)

	changed, err := DetectWorktreeModifications(dir)
	if err != nil {
		t.Fatalf("DetectWorktreeModifications(...) returned an unexpected error: %v", err)
	}
	if changed {
		t.Error("DetectWorktreeModifications(...) = true, want false when only CI cache and binary artifacts are present")
	}
}
