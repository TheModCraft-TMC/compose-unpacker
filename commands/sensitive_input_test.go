package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const testSecretValue = "s3cr3t-value"

func TestReadSensitiveInputFileIsDeleted(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "input.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"env":["DB_PASSWORD=`+testSecretValue+`","MULTI=a=b\nc"]}`), 0600))

	input, err := readSensitiveInput(path, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"DB_PASSWORD=" + testSecretValue, "MULTI=a=b\nc"}, input.Env)
	require.NoFileExists(t, path)
}

func TestReadSensitiveInputStdin(t *testing.T) {
	t.Parallel()

	input, err := readSensitiveInput("-", strings.NewReader(`{"env":["DB_PASSWORD=`+testSecretValue+`"]}`))
	require.NoError(t, err)
	require.Equal(t, []string{"DB_PASSWORD=" + testSecretValue}, input.Env)
}

func TestReadSensitiveInputEmptyPath(t *testing.T) {
	t.Parallel()

	input, err := readSensitiveInput("", strings.NewReader(`{"env":["A=B"]}`))
	require.NoError(t, err)
	require.Empty(t, input.Env)
}

func TestReadSensitiveInputErrorsDoNotQuoteValues(t *testing.T) {
	t.Parallel()

	for _, data := range []string{
		`{"env":["DB_PASSWORD=` + testSecretValue + `"`,
		`{"env":["` + testSecretValue + `"]}`,
		`{"env":["=` + testSecretValue + `"]}`,
	} {
		path := filepath.Join(t.TempDir(), "input.json")
		require.NoError(t, os.WriteFile(path, []byte(data), 0600))

		_, err := readSensitiveInput(path, nil)
		require.Error(t, err)
		require.NotContains(t, err.Error(), testSecretValue)
		require.NoFileExists(t, path)
	}
}

func TestReadSensitiveInputIgnoresUnknownFields(t *testing.T) {
	t.Parallel()

	input, err := readSensitiveInput("-", strings.NewReader(`{"version":2,"env":["A=B"],"registries":["x"]}`))
	require.NoError(t, err)
	require.Equal(t, []string{"A=B"}, input.Env)
}

func TestReadSensitiveInputTooLarge(t *testing.T) {
	t.Parallel()

	_, err := readSensitiveInput("-", strings.NewReader(strings.Repeat("x", maxSensitiveInputSize+1)))
	require.ErrorContains(t, err, "larger than")
}
