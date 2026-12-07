package commands

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/portainer/compose-unpacker/exec"
	"github.com/portainer/portainer/api/filesystem"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/stretchr/testify/require"
)

// pinTestRepository creates a repository whose master branch moved after the
// first commit, and returns the first (pinned) and latest commit ids.
func pinTestRepository(t *testing.T, repoPath string, allowSHA1InWant bool) (string, string) {
	t.Helper()

	repo := initTestRepository(t, repoPath)
	if allowSHA1InWant {
		cfg, err := repo.Config()
		require.NoError(t, err)
		cfg.Raw.Section("uploadpack").SetOption("allowReachableSHA1InWant", "true")
		require.NoError(t, repo.SetConfig(cfg))
	}

	writeTestFile(t, repoPath, "docker-compose.yml", "services:\n  app:\n    image: alpine:3.20\n")
	writeTestFile(t, repoPath, "old.txt", "only in the pinned commit\n")
	commitTestRepository(t, repo, "checked")
	pinned := headCommit(t, repo)

	writeTestFile(t, repoPath, "docker-compose.yml", "services:\n  app:\n    image: alpine:3.21\n")
	removeTestRepositoryFile(t, repo, "old.txt")
	commitTestRepository(t, repo, "moved after the check")
	latest := headCommit(t, repo)
	require.NotEqual(t, pinned, latest)

	return pinned, latest
}

func headCommit(t *testing.T, repo *git.Repository) string {
	t.Helper()

	head, err := repo.Head()
	require.NoError(t, err)
	return head.Hash().String()
}

func clonedHead(t *testing.T, clonePath string) string {
	t.Helper()

	repo, err := git.PlainOpen(clonePath)
	require.NoError(t, err)
	return headCommit(t, repo)
}

func TestCloneGitRepositoryPinnedCommitAfterBranchMoved(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		allowSHA1InWant bool
		wantShallow     bool
	}{
		// The server lets the client fetch the commit by id: the clone stays shallow.
		{name: "fetch by id", allowSHA1InWant: true, wantShallow: true},
		// The server refuses commit ids: the full history of the reference is cloned.
		{name: "full history fallback", allowSHA1InWant: false, wantShallow: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tmpDir := t.TempDir()
			repoPath := filesystem.JoinPaths(tmpDir, "repo")
			mountPath := filesystem.JoinPaths(tmpDir, "dest", "stacks", "test-stack")
			clonePath := filesystem.JoinPaths(mountPath, "repo")
			pinned, _ := pinTestRepository(t, repoPath, tt.allowSHA1InWant)

			err := prepareGitRepository(exec.NewCommandExecutionContext(context.Background()), gitRepositoryOptions{
				repository: repoPath,
				reference:  plumbing.NewBranchReferenceName("master").String(),
				commit:     pinned,
				mountPath:  mountPath,
				clonePath:  clonePath,
			})
			require.NoError(t, err)

			require.Equal(t, pinned, clonedHead(t, clonePath))
			require.Equal(t, "services:\n  app:\n    image: alpine:3.20\n", readTestFile(t, clonePath, "docker-compose.yml"))
			require.Equal(t, "only in the pinned commit\n", readTestFile(t, clonePath, "old.txt"))
			if tt.wantShallow {
				require.FileExists(t, filesystem.JoinPaths(clonePath, ".git", "shallow"))
			} else {
				require.NoFileExists(t, filesystem.JoinPaths(clonePath, ".git", "shallow"))
			}
		})
	}
}

func TestCloneGitRepositoryPinnedCommitAtReferenceStaysShallow(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	repoPath := filesystem.JoinPaths(tmpDir, "repo")
	mountPath := filesystem.JoinPaths(tmpDir, "dest", "stacks", "test-stack")
	clonePath := filesystem.JoinPaths(mountPath, "repo")
	_, latest := pinTestRepository(t, repoPath, false)

	err := prepareGitRepository(exec.NewCommandExecutionContext(context.Background()), gitRepositoryOptions{
		repository: repoPath,
		reference:  plumbing.NewBranchReferenceName("master").String(),
		commit:     latest,
		mountPath:  mountPath,
		clonePath:  clonePath,
	})
	require.NoError(t, err)

	require.Equal(t, latest, clonedHead(t, clonePath))
	require.FileExists(t, filesystem.JoinPaths(clonePath, ".git", "shallow"))
	require.NoFileExists(t, filesystem.JoinPaths(clonePath, "old.txt"))
}

// Vessel deploys relative path stacks with --flat --keep: the pinned commit must
// reach the destination through the temporary clone and the sync.
func TestPrepareGitRepositoryFlatKeepDeploysPinnedCommit(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	repoPath := filesystem.JoinPaths(tmpDir, "repo")
	destination := filesystem.JoinPaths(tmpDir, "target")
	pinned, _ := pinTestRepository(t, repoPath, true)

	require.NoError(t, validateFlatDestination(destination))
	mountPath, clonePath := gitRepositoryDeploymentPaths(destination, "test-stack", "repo", true)

	err := prepareGitRepository(exec.NewCommandExecutionContext(context.Background()), gitRepositoryOptions{
		repository: repoPath,
		reference:  plumbing.NewBranchReferenceName("master").String(),
		commit:     pinned,
		keep:       true,
		mountPath:  mountPath,
		clonePath:  clonePath,
	})
	require.NoError(t, err)

	require.Equal(t, pinned, clonedHead(t, destination))
	require.Equal(t, "services:\n  app:\n    image: alpine:3.20\n", readTestFile(t, destination, "docker-compose.yml"))
	require.Equal(t, "only in the pinned commit\n", readTestFile(t, destination, "old.txt"))
}

func TestCloneGitRepositoryPinnedCommitUnavailableFails(t *testing.T) {
	t.Parallel()

	for _, allowSHA1InWant := range []bool{true, false} {
		tmpDir := t.TempDir()
		repoPath := filesystem.JoinPaths(tmpDir, "repo")
		mountPath := filesystem.JoinPaths(tmpDir, "dest", "stacks", "test-stack")
		clonePath := filesystem.JoinPaths(mountPath, "repo")
		pinTestRepository(t, repoPath, allowSHA1InWant)
		missing := "0123456789abcdef0123456789abcdef01234567"

		err := prepareGitRepository(exec.NewCommandExecutionContext(context.Background()), gitRepositoryOptions{
			repository: repoPath,
			reference:  plumbing.NewBranchReferenceName("master").String(),
			commit:     missing,
			mountPath:  mountPath,
			clonePath:  clonePath,
		})
		require.Error(t, err)
		require.True(t, errors.Is(err, exec.ErrDeployComposeFailure))
		require.ErrorContains(t, err, "pinned commit "+missing+" is not available")
	}
}

func TestValidateGitCommit(t *testing.T) {
	t.Parallel()

	require.NoError(t, validateGitCommit(""))
	require.NoError(t, validateGitCommit("0123456789abcdef0123456789ABCDEF01234567"))

	for _, commit := range []string{
		"main",
		"refs/heads/main",
		"0123456",
		"--upload-pack=touch",
		"0123456789abcdef0123456789abcdef0123456g",
		"0123456789abcdef0123456789abcdef012345678",
	} {
		require.Error(t, validateGitCommit(commit), commit)
	}
}

// A newer, unvalidated commit adds a symlink, which the checkout refuses to write.
// The pinned commit must still deploy: the reference tip is never checked out.
func TestCloneGitRepositoryPinnedCommitSkipsUnvalidatedTip(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	repoPath := filesystem.JoinPaths(tmpDir, "repo")
	repo := initTestRepository(t, repoPath)
	writeTestFile(t, repoPath, "docker-compose.yml", "services:\n  app:\n    image: alpine:3.20\n")
	commitTestRepository(t, repo, "checked")
	pinned := headCommit(t, repo)

	require.NoError(t, os.Symlink("/etc/passwd", filesystem.JoinPaths(repoPath, "link")))
	commitTestRepository(t, repo, "adds a symlink")

	reference := plumbing.NewBranchReferenceName("master").String()
	ctx := exec.NewCommandExecutionContext(context.Background())

	unpinnedMount := filesystem.JoinPaths(tmpDir, "unpinned")
	require.Error(t, prepareGitRepository(ctx, gitRepositoryOptions{
		repository: repoPath,
		reference:  reference,
		mountPath:  unpinnedMount,
		clonePath:  filesystem.JoinPaths(unpinnedMount, "repo"),
	}), "the tip with the symlink cannot be checked out")

	mountPath := filesystem.JoinPaths(tmpDir, "pinned")
	clonePath := filesystem.JoinPaths(mountPath, "repo")
	require.NoError(t, prepareGitRepository(ctx, gitRepositoryOptions{
		repository: repoPath,
		reference:  reference,
		commit:     pinned,
		mountPath:  mountPath,
		clonePath:  clonePath,
	}))

	require.Equal(t, pinned, clonedHead(t, clonePath))
	require.NoFileExists(t, filesystem.JoinPaths(clonePath, "link"))
}

// Older Vessel versions recorded the id of an annotated tag object rather than the
// commit it points to. The pin peels it to the commit.
func TestCloneGitRepositoryPinnedAnnotatedTagObject(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	repoPath := filesystem.JoinPaths(tmpDir, "repo")
	repo := initTestRepository(t, repoPath)
	// Lets the branch case fetch the tag object by id; the tag case needs no fetch
	cfg, err := repo.Config()
	require.NoError(t, err)
	cfg.Raw.Section("uploadpack").SetOption("allowReachableSHA1InWant", "true")
	require.NoError(t, repo.SetConfig(cfg))
	writeTestFile(t, repoPath, "docker-compose.yml", "services:\n  app:\n    image: alpine:3.20\n")
	commitTestRepository(t, repo, "tagged")
	tagged := headCommit(t, repo)

	tagRef, err := repo.CreateTag("v1", plumbing.NewHash(tagged), &git.CreateTagOptions{
		Message: "v1",
		Tagger:  &object.Signature{Name: "Portainer Test", Email: "test@example.com", When: time.Now()},
	})
	require.NoError(t, err)
	tagObject := tagRef.Hash().String()
	require.NotEqual(t, tagged, tagObject)

	for _, reference := range []string{
		plumbing.NewTagReferenceName("v1").String(),
		plumbing.NewBranchReferenceName("master").String(),
	} {
		mountPath := filesystem.JoinPaths(t.TempDir(), "dest")
		clonePath := filesystem.JoinPaths(mountPath, "repo")

		err := prepareGitRepository(exec.NewCommandExecutionContext(context.Background()), gitRepositoryOptions{
			repository: repoPath,
			reference:  reference,
			commit:     tagObject,
			mountPath:  mountPath,
			clonePath:  clonePath,
		})
		require.NoError(t, err, reference)
		require.Equal(t, tagged, clonedHead(t, clonePath), reference)
	}
}
