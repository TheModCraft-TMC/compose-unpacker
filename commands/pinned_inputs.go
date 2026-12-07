package commands

import (
	"os"
	"path"
	"strings"

	"github.com/portainer/portainer/api/filesystem"

	"github.com/rs/zerolog/log"
	"go.yaml.in/yaml/v3"
)

// unprotectPinnedInputs makes the deployment inputs come from the pinned commit:
// --keep preserves local changes, but the Compose model that is deployed must be
// the one that was validated. Untracked user-managed files the commit does not
// contain are still kept. sourcePath is the fresh clone of the pinned commit.
func unprotectPinnedInputs(protectedPaths map[string]struct{}, sourcePath string, sourceDir string, inputs []string) {
	if len(inputs) == 0 || len(protectedPaths) == 0 {
		return
	}

	sourceWorktreePath := sourcePath
	if sourceDir != "" {
		sourceWorktreePath = filesystem.JoinPaths(sourcePath, sourceDir)
	}

	for _, input := range pinnedInputPaths(sourceWorktreePath, inputs) {
		if _, protected := protectedPaths[input]; !protected {
			continue
		}

		if _, err := os.Lstat(filesystem.JoinPaths(sourceWorktreePath, input)); err != nil {
			// Not in the pinned commit: an untracked, user-managed file
			continue
		}

		log.Warn().Str("path", input).Msg("Replacing a locally changed deployment file with the pinned commit's version")
		delete(protectedPaths, input)
	}
}

// pinnedInputPaths returns inputs plus the env_file paths the Compose files among
// them reference. Paths are relative to the deployment root; env_file paths that
// need interpolation or leave the root are skipped.
func pinnedInputPaths(root string, inputs []string) []string {
	paths := deploymentFiles(inputs)
	projectDir := ""
	if len(inputs) > 0 {
		projectDir = path.Dir(paths[0])
	}

	for _, composeFile := range inputs {
		for _, envFile := range composeEnvFiles(filesystem.JoinPaths(root, composeFile)) {
			if strings.Contains(envFile, "$") || path.IsAbs(envFile) {
				continue
			}

			// Compose resolves them against the project directory; some tools use the
			// directory of the file that declares them. Cover both.
			paths = append(paths, path.Join(projectDir, envFile), path.Join(path.Dir(composeFile), envFile))
		}
	}

	return deploymentFiles(paths)
}

// composeEnvFiles reads the env_file entries of every service in a Compose file.
func composeEnvFiles(composeFile string) []string {
	content, err := os.ReadFile(composeFile)
	if err != nil {
		return nil
	}

	var model struct {
		Services map[string]struct {
			EnvFile any `yaml:"env_file"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(content, &model); err != nil {
		log.Warn().Err(err).Str("file", composeFile).Msg("Failed to read env_file entries")
		return nil
	}

	var files []string
	add := func(entry any) {
		switch value := entry.(type) {
		case string:
			files = append(files, value)
		case map[string]any:
			if file, ok := value["path"].(string); ok {
				files = append(files, file)
			}
		}
	}

	for _, service := range model.Services {
		if entries, ok := service.EnvFile.([]any); ok {
			for _, entry := range entries {
				add(entry)
			}
		} else {
			add(service.EnvFile)
		}
	}

	return files
}

// pinnedInputs returns the Compose files when a commit is pinned, nil otherwise.
func pinnedInputs(commit string, composeRelativeFilePaths []string) []string {
	if commit == "" {
		return nil
	}

	return composeRelativeFilePaths
}
