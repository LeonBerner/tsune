package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/agentrunner"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
	"github.com/LeonBerner/tsune/internal/runnerconfig"
	"github.com/LeonBerner/tsune/internal/strictyaml"
	"github.com/spf13/cobra"
)

const (
	configFile = "config.yaml"
	runnerFile = "runner.yaml"
)

var plainInShell = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

func loadConfig(options *commandOptions) (config.Config, error) {
	path, err := settingsPath(options.configPath, configFile)
	if err != nil {
		return config.Config{}, err
	}
	load := config.LoadConfig
	if options.configPath == "" {
		load = config.LoadOptional
	}
	loaded, err := load(path)
	if err != nil {
		return config.Config{}, wrongUse(err)
	}
	return loaded.WithPlaces(placesBeside(loaded.Path())...), nil
}

// placesBeside knows no path of a runner.yaml that does not load, because a server that runs no steps starts
// beside it.
func placesBeside(configPath string) []factory.Place {
	folder := filepath.Dir(configPath)
	path := filepath.Join(folder, runnerFile)
	places := []factory.Place{{Path: filepath.Join(folder, configFile)}, {Path: path}}
	settings, err := runnerconfig.LoadOptional(path)
	if err != nil {
		return places
	}
	return append(places, placesOfRunner(settings, folder)...)
}

func placesOfRunner(settings agentrunner.Settings, folder string) []factory.Place {
	places := []factory.Place{
		{Setting: "data_directory", Path: settings.DataDirectory, Private: true},
		{Setting: "token_file", Path: settings.TokenFile, Private: true},
	}
	for _, credential := range settings.Credentials {
		places = append(places, factory.Place{Setting: "the file of " + credential.Name + " in credentials", Path: credential.File, Private: true})
	}
	if settings.Kubernetes != nil {
		places = append(places, factory.Place{Setting: "kubernetes.kubeconfig", Path: settings.Kubernetes.Kubeconfig, Private: true})
	}
	for _, path := range slices.Concat(settings.Sandbox.Read, settings.Sandbox.Write, settings.Sandbox.Deny) {
		// The paths are still as written when the sandbox is off.
		if absolute, err := strictyaml.Path(path, folder); err == nil {
			places = append(places, factory.Place{Setting: "sandbox", Path: absolute})
		}
	}
	return places
}

// checkRunnerPlaces reads config.yaml only to find the factory folder, so a file that does not load leaves the
// default folder.
func checkRunnerPlaces(settings agentrunner.Settings, folder string) error {
	inEffect := factory.Folder{Path: folder, Shared: true}
	if server, err := config.LoadOptional(filepath.Join(folder, configFile)); err == nil {
		inEffect = server.Server.FactoryFolder()
	}
	inEffect.Places = placesOfRunner(settings, folder)
	return inEffect.CheckPlaces()
}

func loadRunnerConfig(options *commandOptions) (agentrunner.Settings, error) {
	path, err := settingsPath(options.configPath, runnerFile)
	if err != nil {
		return agentrunner.Settings{}, err
	}
	load := runnerconfig.Load
	if options.configPath == "" {
		load = runnerconfig.LoadOptional
	}
	return readRunnerSettings(options.stderr, path, load)
}

// readRunnerSettings closes both settings files and the state folder beside path to each step.
func readRunnerSettings(stderr io.Writer, path string, load func(path string) (agentrunner.Settings, error)) (agentrunner.Settings, error) {
	settings, err := load(path)
	if err != nil {
		return agentrunner.Settings{}, err
	}
	folder := filepath.Dir(path)
	if err := checkRunnerPlaces(settings, folder); err != nil {
		return agentrunner.Settings{}, wrongUse(err)
	}
	if settings.Sandbox.Enabled {
		warnAboutMissingDeny(stderr, settings.Sandbox.Deny)
	}
	settings.Sandbox.Deny = append(settings.Sandbox.Deny, path, filepath.Join(folder, configFile), filepath.Join(folder, config.StateDir))
	for _, name := range append(factory.TopNames(), factory.OldFolder) {
		settings.Sandbox.Unwritable = append(settings.Sandbox.Unwritable, filepath.Join(folder, name))
	}
	return settings, nil
}

func warnAboutMissingDeny(stderr io.Writer, paths []string) {
	for _, path := range paths {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(stderr, "tsune: warning: sandbox.deny: %s does not exist, so check its name. The runner closes this path if it appears later\n", termtext.OneLine(path))
		}
	}
}

func settingsPath(configPath, name string) (string, error) {
	if configPath != "" {
		return filepath.Abs(configPath)
	}
	folder, err := defaultFolder()
	if err != nil {
		return "", wrongUse(fmt.Errorf("%w, or name a settings file with --config", err))
	}
	return filepath.Join(folder, name), nil
}

func defaultFolder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", fmt.Errorf("HOME is %q, so Tsune cannot find its folder ~/.tsune; set HOME to an absolute path", home)
	}
	folder := filepath.Join(home, ".tsune")
	if link := strictyaml.BrokenLink(folder); link != nil {
		return "", fmt.Errorf("%w; correct the link", link)
	}
	return folder, nil
}

func makeDefaultFolder() (made bool, err error) {
	folder, err := defaultFolder()
	if err != nil {
		return false, err
	}
	err = os.Mkdir(folder, 0o700)
	made = err == nil
	if errors.Is(err, fs.ErrExist) {
		// The folder of a person can be a link, such as one to their dotfiles.
		var info fs.FileInfo
		if info, err = os.Stat(folder); err == nil && !info.IsDir() {
			err = fmt.Errorf("%s is not a folder", folder)
		}
	}
	if err != nil {
		return false, fmt.Errorf("make the folder of Tsune: %w", err)
	}
	return made, nil
}

func checkConfigFlag(command *cobra.Command, path string) error {
	if path == "" {
		return errors.New("--config is empty; name a settings file, or leave out --config to use ~/.tsune")
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return nil
	}
	name := configFile
	_, names, _ := strings.Cut(command.CommandPath(), " ")
	switch first, _, _ := strings.Cut(names, " "); first {
	case "init":
		return initTakesFolder(path)
	case "runner", "kubernetes":
		name = runnerFile
	}
	return fmt.Errorf("--config takes a file, and %s is a folder; use%s", path, configFlag(filepath.Join(path, name)))
}

func configFlag(configPath string) string {
	if configPath == "" {
		return ""
	}
	return " --config " + shellWord(configPath)
}

// configFlagFor is empty for the file that a command reads without --config.
func configFlagFor(settings string) string {
	if usual, err := settingsPath("", configFile); err == nil && settings == usual {
		return ""
	}
	return configFlag(settings)
}

func shellWord(text string) string {
	if plainInShell.MatchString(text) {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}
