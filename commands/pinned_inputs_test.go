package commands

import (
	"context"
	"testing"

	"github.com/portainer/compose-unpacker/exec"
	"github.com/portainer/portainer/api/filesystem"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/stretchr/testify/require"
)

// Vessel deploys with --flat --keep. With a pinned commit, the deployed Compose
// inputs must be the validated ones even when they were edited on the target,
// while other local changes and user data stay.
func TestPrepareGitRepositoryPinnedKeepDeploysPinnedComposeInputs(t *testing.T) {
	t.Parallel()

	for _, sourceDir := range []string{"", "app"} {
		t.Run("sourceDir="+sourceDir, func(t *testing.T) {
			t.Parallel()

			prefix := ""
			if sourceDir != "" {
				prefix = sourceDir + "/"
			}

			tmpDir := t.TempDir()
			repoPath := filesystem.JoinPaths(tmpDir, "repo")
			destination := filesystem.JoinPaths(tmpDir, "target")

			repo := initTestRepository(t, repoPath)
			compose := "services:\n  app:\n    image: alpine:3.20\n    env_file:\n      - config/app.env\n"
			writeTestFile(t, repoPath, prefix+"docker-compose.yml", compose)
			writeTestFile(t, repoPath, prefix+".env", "TAG=3.20\n")
			writeTestFile(t, repoPath, prefix+"config/app.env", "MODE=checked\n")
			writeTestFile(t, repoPath, prefix+"config/settings.conf", "setting=repo\n")
			commitTestRepository(t, repo, "checked")
			pinned := headCommit(t, repo)

			writeTestFile(t, repoPath, prefix+"docker-compose.yml", "services:\n  app:\n    image: alpine:3.21\n")
			commitTestRepository(t, repo, "moved after the check")

			require.NoError(t, validateFlatDestination(destination))
			mountPath, clonePath := gitRepositoryDeploymentPaths(destination, "test-stack", "repo", true)
			composePath, err := stripRepositorySourceDir(prefix+"docker-compose.yml", sourceDir)
			require.NoError(t, err)

			deploy := func() {
				t.Helper()

				require.NoError(t, prepareGitRepository(exec.NewCommandExecutionContext(context.Background()), gitRepositoryOptions{
					repository:   repoPath,
					reference:    plumbing.NewBranchReferenceName("master").String(),
					commit:       pinned,
					keep:         true,
					mountPath:    mountPath,
					clonePath:    clonePath,
					sourceDir:    sourceDir,
					pinnedInputs: pinnedInputs(pinned, []string{composePath}),
				}))
			}

			deploy()
			require.Equal(t, compose, readTestFile(t, destination, "docker-compose.yml"))

			// Local edits on the target: Compose inputs, a tracked config file, user data
			writeTestFile(t, destination, "docker-compose.yml", "services:\n  app:\n    image: evil:latest\n    privileged: true\n")
			writeTestFile(t, destination, ".env", "TAG=edited\n")
			writeTestFile(t, destination, "config/app.env", "MODE=edited\n")
			writeTestFile(t, destination, "config/settings.conf", "setting=local\n")
			writeTestFile(t, destination, "data/user.db", "user data\n")

			deploy()

			require.Equal(t, compose, readTestFile(t, destination, "docker-compose.yml"))
			require.Equal(t, "TAG=3.20\n", readTestFile(t, destination, ".env"))
			require.Equal(t, "MODE=checked\n", readTestFile(t, destination, "config/app.env"))
			require.Equal(t, "setting=local\n", readTestFile(t, destination, "config/settings.conf"))
			require.Equal(t, "user data\n", readTestFile(t, destination, "data/user.db"))
		})
	}
}

// Without a pin, --keep keeps preserving every local change.
func TestPinnedInputsOnlyWithCommit(t *testing.T) {
	t.Parallel()

	require.Nil(t, pinnedInputs("", []string{"docker-compose.yml"}))
	require.Equal(t, []string{"docker-compose.yml"}, pinnedInputs("0123456789abcdef0123456789abcdef01234567", []string{"docker-compose.yml"}))
}

func TestPinnedInputPathsIncludesEnvFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeTestFile(t, root, "stack/compose.yml", `services:
  a:
    env_file: a.env
  b:
    env_file:
      - b.env
      - path: c.env
        required: false
      - ${VAR}.env
      - /etc/abs.env
`)

	paths := pinnedInputPaths(root, []string{"stack/compose.yml"})
	for _, want := range []string{"stack/compose.yml", ".env", "portainer.yml", "portainer.yaml", "stack/a.env", "stack/b.env", "stack/c.env"} {
		require.Contains(t, paths, want)
	}
	for _, path := range paths {
		require.NotContains(t, path, "$")
		require.NotContains(t, path, "etc/abs.env")
	}
}
