package commands

import (
	"testing"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/require"
)

// Vessel passes repository-controlled Compose file names after "--", so a name
// shaped like an option stays a positional argument.
func TestCLIDoubleDashKeepsOptionShapedComposeFilesPositional(t *testing.T) {
	t.Parallel()

	var cli struct {
		Deploy      DeployCommand      `cmd:""`
		SwarmDeploy SwarmDeployCommand `cmd:""`
	}

	parser, err := kong.New(&cli)
	require.NoError(t, err)

	files := []string{"--git-commit=0000000000000000000000000000000000000000", "--env=INJECTED=1", "--input-file=/etc/passwd", "-p"}
	commit := "0123456789abcdef0123456789abcdef01234567"

	_, err = parser.Parse(append([]string{"deploy", "-k", "--git-commit=" + commit, "--", "https://example.com/repo.git", "refs/heads/main", "stack", "/mnt/stack"}, files...))
	require.NoError(t, err)
	require.Equal(t, files, cli.Deploy.ComposeRelativeFilePaths)
	require.Equal(t, commit, cli.Deploy.GitCommit)
	require.Empty(t, cli.Deploy.Env)
	require.Empty(t, cli.Deploy.InputFile)
	require.Empty(t, cli.Deploy.Password)

	_, err = parser.Parse(append([]string{"swarm-deploy", "-k", "--git-commit=" + commit, "--", "https://example.com/repo.git", "refs/heads/main", "stack", "/mnt/stack"}, files...))
	require.NoError(t, err)
	require.Equal(t, files, cli.SwarmDeploy.ComposeRelativeFilePaths)
	require.Equal(t, commit, cli.SwarmDeploy.GitCommit)
	require.Empty(t, cli.SwarmDeploy.Env)
}
