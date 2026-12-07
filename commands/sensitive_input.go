package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/rs/zerolog/log"
)

// sensitiveInputStdin selects standard input instead of a file for --input-file.
const sensitiveInputStdin = "-"

// maxSensitiveInputSize bounds how much input is read into memory.
const maxSensitiveInputSize = 4 << 20

// sensitiveInput carries values that must not appear on the command line, where
// `docker inspect` and process listings would show them.
type sensitiveInput struct {
	// Env holds KEY=VALUE entries added after the --env values.
	Env []string `json:"env"`
}

// readSensitiveInput reads the JSON input from path, or from stdin when path is
// "-". A file is deleted after reading. An empty path returns an empty input.
// Errors never quote the input, because it contains secret values.
func readSensitiveInput(path string, stdin io.Reader) (sensitiveInput, error) {
	var input sensitiveInput
	if path == "" {
		return input, nil
	}

	var data []byte
	var err error
	if path == sensitiveInputStdin {
		data, err = readLimited(stdin)
	} else {
		data, err = readAndRemoveFile(path)
	}
	if err != nil {
		return input, err
	}

	// Unknown fields are ignored so a newer caller can add fields an older unpacker skips
	if err := json.Unmarshal(data, &input); err != nil {
		return sensitiveInput{}, errors.New("sensitive input is not valid JSON of the form {\"env\":[\"KEY=VALUE\"]}")
	}

	for i, entry := range input.Env {
		if key, _, found := strings.Cut(entry, "="); !found || strings.TrimSpace(key) == "" {
			return sensitiveInput{}, fmt.Errorf("sensitive input env entry %d is not of the form KEY=VALUE", i)
		}
	}

	return input, nil
}

func readAndRemoveFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open sensitive input file: %w", err)
	}

	data, readErr := readLimited(file)
	_ = file.Close()

	if err := os.Remove(path); err != nil {
		log.Warn().Err(err).Msg("Failed to remove sensitive input file")
	}

	return data, readErr
}

func readLimited(reader io.Reader) ([]byte, error) {
	if reader == nil {
		return nil, errors.New("no sensitive input stream")
	}

	data, err := io.ReadAll(io.LimitReader(reader, maxSensitiveInputSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read sensitive input: %w", err)
	}

	if len(data) > maxSensitiveInputSize {
		return nil, fmt.Errorf("sensitive input is larger than %d bytes", maxSensitiveInputSize)
	}

	return data, nil
}
